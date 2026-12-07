package rerank

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// maxDocuments caps how many candidates are sent to the rerank API. DashScope
// accepts far more, but reranking is latency sensitive and candidates beyond
// this point are unlikely to reach the final top-k.
const maxDocuments = 100

// Result is a single reranked document: its index in the submitted document
// list and the relevance score assigned by the model.
type Result struct {
	Index int
	Score float64
}

// Reranker scores candidate documents against a query and returns them ordered
// by descending relevance.
type Reranker interface {
	Rerank(ctx context.Context, query string, documents []string) ([]Result, error)
	Enabled() bool
	Model() string
}

// Noop is used when reranking is not configured. It reports itself as disabled
// so callers can skip the rerank step entirely.
type Noop struct{}

func NewNoop() *Noop { return &Noop{} }

func (n *Noop) Rerank(_ context.Context, _ string, _ []string) ([]Result, error) {
	return nil, fmt.Errorf("rerank is disabled: configure RERANK_API_KEY to enable reranking")
}

func (n *Noop) Enabled() bool { return false }
func (n *Noop) Model() string { return "" }

// OpenAIClient talks to the OpenAI-compatible rerank endpoint exposed by
// DashScope at POST {baseURL}/reranks. Note that only qwen3-rerank and
// qwen3.7-text-rerank support this endpoint; gte-rerank-v2 does not.
type OpenAIClient struct {
	baseURL    string
	apiKey     string
	model      string
	httpClient *http.Client
}

func NewOpenAIClient(baseURL, apiKey, model string) *OpenAIClient {
	return NewOpenAIClientWithTimeout(baseURL, apiKey, model, 15*time.Second)
}

func NewOpenAIClientWithTimeout(baseURL, apiKey, model string, timeout time.Duration) *OpenAIClient {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &OpenAIClient{
		baseURL: normalizeBaseURL(baseURL),
		apiKey:  strings.TrimSpace(apiKey),
		model:   strings.TrimSpace(model),
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

// normalizeBaseURL trims the base URL and rewrites DashScope's embedding
// prefix to its rerank prefix.
//
// DashScope exposes two different OpenAI-compatible prefixes: embeddings live
// under /compatible-mode/v1, while reranking lives under /compatible-api/v1.
// Because RERANK_BASE_URL falls back to EMBEDDING_BASE_URL, a DashScope
// embedding URL has to be translated before the rerank request is sent,
// otherwise the API answers 404.
func normalizeBaseURL(baseURL string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" {
		return trimmed
	}
	if strings.HasSuffix(trimmed, "/compatible-mode/v1") {
		return strings.TrimSuffix(trimmed, "/compatible-mode/v1") + "/compatible-api/v1"
	}
	return trimmed
}

func (c *OpenAIClient) Enabled() bool { return c.apiKey != "" }
func (c *OpenAIClient) Model() string { return c.model }

type rerankRequest struct {
	Model     string   `json:"model"`
	Query     string   `json:"query"`
	Documents []string `json:"documents"`
	TopN      int      `json:"top_n,omitempty"`
}

type rerankResponse struct {
	Results []struct {
		Index          int     `json:"index"`
		RelevanceScore float64 `json:"relevance_score"`
	} `json:"results"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error,omitempty"`
}

func (c *OpenAIClient) Rerank(ctx context.Context, query string, documents []string) ([]Result, error) {
	if len(documents) == 0 {
		return nil, nil
	}
	if len(documents) > maxDocuments {
		documents = documents[:maxDocuments]
	}

	payload, err := json.Marshal(rerankRequest{
		Model:     c.model,
		Query:     query,
		Documents: documents,
		TopN:      len(documents),
	})
	if err != nil {
		return nil, fmt.Errorf("marshal rerank request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/reranks", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build rerank request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request rerank: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("read rerank response: %w", err)
	}

	var parsed rerankResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("rerank API error (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		return nil, fmt.Errorf("decode rerank response: %w", err)
	}
	if resp.StatusCode >= 400 {
		if parsed.Error != nil && parsed.Error.Message != "" {
			return nil, fmt.Errorf("rerank API error (%d): %s", resp.StatusCode, parsed.Error.Message)
		}
		return nil, fmt.Errorf("rerank API error (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	results := make([]Result, 0, len(parsed.Results))
	for _, item := range parsed.Results {
		if item.Index < 0 || item.Index >= len(documents) {
			return nil, fmt.Errorf("rerank API returned out-of-range index %d", item.Index)
		}
		results = append(results, Result{Index: item.Index, Score: item.RelevanceScore})
	}

	// The API documents results as already sorted by descending relevance, but
	// sort defensively so callers can rely on the ordering.
	sort.SliceStable(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})
	return results, nil
}
