package rerank

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestOpenAIClientRerank(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/reranks" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("missing auth header: %q", r.Header.Get("Authorization"))
		}

		var reqBody rerankRequest
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		if reqBody.Model != "qwen3-rerank" {
			t.Errorf("unexpected model: %q", reqBody.Model)
		}
		if reqBody.Query != "what is rerank" {
			t.Errorf("unexpected query: %q", reqBody.Query)
		}
		if !reflect.DeepEqual(reqBody.Documents, []string{"doc a", "doc b", "doc c"}) {
			t.Errorf("unexpected documents: %v", reqBody.Documents)
		}
		if reqBody.TopN != 3 {
			t.Errorf("unexpected top_n: got %d, want 3", reqBody.TopN)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{
				{"index": 1, "relevance_score": 0.9},
				{"index": 2, "relevance_score": 0.4},
				{"index": 0, "relevance_score": 0.1},
			},
		})
	}))
	defer srv.Close()

	client := NewOpenAIClient(srv.URL+"/v1", "test-key", "qwen3-rerank")
	results, err := client.Rerank(context.Background(), "what is rerank", []string{"doc a", "doc b", "doc c"})
	if err != nil {
		t.Fatalf("Rerank: %v", err)
	}

	want := []Result{{Index: 1, Score: 0.9}, {Index: 2, Score: 0.4}, {Index: 0, Score: 0.1}}
	if !reflect.DeepEqual(results, want) {
		t.Fatalf("results = %+v, want %+v", results, want)
	}
	if !client.Enabled() {
		t.Error("client should report itself as enabled when an API key is set")
	}
	if client.Model() != "qwen3-rerank" {
		t.Errorf("Model() = %q", client.Model())
	}
}

func TestOpenAIClientRerankSortsDescending(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// Deliberately unsorted, to verify the client enforces the documented
		// descending-relevance ordering.
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{
				{"index": 0, "relevance_score": 0.2},
				{"index": 1, "relevance_score": 0.8},
			},
		})
	}))
	defer srv.Close()

	client := NewOpenAIClient(srv.URL, "k", "m")
	results, err := client.Rerank(context.Background(), "q", []string{"a", "b"})
	if err != nil {
		t.Fatalf("Rerank: %v", err)
	}
	if len(results) != 2 || results[0].Index != 1 || results[1].Index != 0 {
		t.Fatalf("results not sorted descending: %+v", results)
	}
}

func TestOpenAIClientRerankEmptyDocuments(t *testing.T) {
	client := NewOpenAIClient("http://127.0.0.1:1", "k", "m")
	results, err := client.Rerank(context.Background(), "q", nil)
	if err != nil {
		t.Fatalf("Rerank with no documents should not call the API: %v", err)
	}
	if results != nil {
		t.Fatalf("expected nil results, got %+v", results)
	}
}

func TestOpenAIClientRerankCapsDocuments(t *testing.T) {
	var received int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reqBody rerankRequest
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		received = len(reqBody.Documents)

		results := make([]map[string]any, 0, received)
		for i := 0; i < received; i++ {
			results = append(results, map[string]any{"index": i, "relevance_score": 0.5})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	}))
	defer srv.Close()

	documents := make([]string, maxDocuments+50)
	for i := range documents {
		documents[i] = "doc"
	}

	client := NewOpenAIClient(srv.URL, "k", "m")
	if _, err := client.Rerank(context.Background(), "q", documents); err != nil {
		t.Fatalf("Rerank: %v", err)
	}
	if received != maxDocuments {
		t.Fatalf("sent %d documents, want cap of %d", received, maxDocuments)
	}
}

func TestOpenAIClientRerankAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"message": "model_not_supported", "type": "invalid_request_error"},
		})
	}))
	defer srv.Close()

	client := NewOpenAIClient(srv.URL, "k", "gte-rerank-v2")
	_, err := client.Rerank(context.Background(), "q", []string{"a"})
	if err == nil {
		t.Fatal("expected an error for a 400 response")
	}
	if !strings.Contains(err.Error(), "model_not_supported") {
		t.Fatalf("error should surface the API message, got %v", err)
	}
}

func TestOpenAIClientRerankOutOfRangeIndex(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{{"index": 7, "relevance_score": 0.9}},
		})
	}))
	defer srv.Close()

	client := NewOpenAIClient(srv.URL, "k", "m")
	if _, err := client.Rerank(context.Background(), "q", []string{"a", "b"}); err == nil {
		t.Fatal("expected an error for an out-of-range index")
	}
}

func TestNoopReranker(t *testing.T) {
	n := NewNoop()
	if n.Enabled() {
		t.Error("Noop must report itself as disabled")
	}
	if n.Model() != "" {
		t.Errorf("Noop.Model() = %q, want empty", n.Model())
	}
	if _, err := n.Rerank(context.Background(), "q", []string{"a"}); err == nil {
		t.Error("Noop.Rerank should return an error")
	}
}

func TestOpenAIClientDisabledWithoutKey(t *testing.T) {
	client := NewOpenAIClient("http://example.invalid", "", "m")
	if client.Enabled() {
		t.Error("client without an API key must report itself as disabled")
	}
}

func TestNormalizeBaseURL(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{
			name: "dashscope embedding prefix becomes rerank prefix",
			in:   "https://dashscope.aliyuncs.com/compatible-mode/v1",
			want: "https://dashscope.aliyuncs.com/compatible-api/v1",
		},
		{
			name: "dashscope prefix with trailing slash",
			in:   "https://dashscope.aliyuncs.com/compatible-mode/v1/",
			want: "https://dashscope.aliyuncs.com/compatible-api/v1",
		},
		{
			name: "already rerank prefix is untouched",
			in:   "https://dashscope.aliyuncs.com/compatible-api/v1",
			want: "https://dashscope.aliyuncs.com/compatible-api/v1",
		},
		{
			name: "generic openai compatible url is untouched",
			in:   "https://api.openai.com/v1",
			want: "https://api.openai.com/v1",
		},
		{
			name: "trailing slash is trimmed",
			in:   "https://api.openai.com/v1/",
			want: "https://api.openai.com/v1",
		},
		{
			name: "surrounding whitespace is trimmed",
			in:   "  https://api.openai.com/v1  ",
			want: "https://api.openai.com/v1",
		},
		{
			name: "empty stays empty",
			in:   "",
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeBaseURL(tc.in); got != tc.want {
				t.Errorf("normalizeBaseURL(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestOpenAIClientUsesRewrittenDashScopePath(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{{"index": 0, "relevance_score": 0.5}},
		})
	}))
	defer srv.Close()

	// Simulate RERANK_BASE_URL falling back to a DashScope embedding URL.
	client := NewOpenAIClient(srv.URL+"/compatible-mode/v1", "k", "qwen3.7-text-rerank")
	if _, err := client.Rerank(context.Background(), "q", []string{"a"}); err != nil {
		t.Fatalf("Rerank: %v", err)
	}
	if gotPath != "/compatible-api/v1/reranks" {
		t.Fatalf("request path = %q, want /compatible-api/v1/reranks", gotPath)
	}
}
