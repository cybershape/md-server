package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"md-server/internal/embedding"
	"md-server/internal/index"
	"md-server/internal/rerank"
	"md-server/internal/storage"
)

type SearchResponse struct {
	Query         string             `json:"query"`
	RequestedMode index.SearchMode   `json:"requested_mode"`
	EffectiveMode index.SearchMode   `json:"effective_mode"`
	Reranked      bool               `json:"reranked"`
	Notice        string             `json:"notice,omitempty"`
	Hits          []index.SearchHit  `json:"hits"`
	Diagnostics   *SearchDiagnostics `json:"diagnostics,omitempty"`
}

type SearchDiagnostics struct {
	Recalled        int      `json:"recalled"`
	RerankReturned  int      `json:"rerank_returned"`
	FilteredByScore int      `json:"filtered_by_score"`
	BestScore       *float64 `json:"best_score,omitempty"`
	EmptyReason     string   `json:"empty_reason,omitempty"`
	EmbeddingMS     float64  `json:"embedding_ms"`
	RecallMS        float64  `json:"recall_ms"`
	RerankMS        float64  `json:"rerank_ms"`
	TotalMS         float64  `json:"total_ms"`
}

type StatusInfo struct {
	DocsDir          string `json:"docs_dir"`
	DocumentCount    int    `json:"document_count"`
	EmbeddingEnabled bool   `json:"embedding_enabled"`
	EmbeddingDim     int    `json:"embedding_dim"`
}

type Service struct {
	store          *storage.Store
	engine         index.Engine
	embedder       embedding.Embedder
	reranker       rerank.Reranker
	worker         *index.Worker
	rerankTopK     int
	rerankMinScore float64
}

func New(store *storage.Store, engine index.Engine, embedder embedding.Embedder, worker *index.Worker) *Service {
	return &Service{
		store:    store,
		engine:   engine,
		embedder: embedder,
		worker:   worker,
	}
}

// NewWithRerank builds a Service that reranks recall candidates before
// returning search results.
func NewWithRerank(
	store *storage.Store,
	engine index.Engine,
	embedder embedding.Embedder,
	worker *index.Worker,
	reranker rerank.Reranker,
	rerankTopK int,
	rerankMinScore float64,
) *Service {
	svc := New(store, engine, embedder, worker)
	svc.reranker = reranker
	svc.rerankTopK = rerankTopK
	svc.rerankMinScore = rerankMinScore
	return svc
}

func (s *Service) ListDocs(prefix string) ([]storage.DocumentMeta, error) {
	return s.store.List(prefix)
}

func (s *Service) ListFolders(prefix string) ([]string, error) {
	return s.store.ListFolders(prefix)
}

// ListAllFolders returns every folder below the docs root, including folders
// that do not contain any Markdown document yet.
func (s *Service) ListAllFolders() ([]string, error) {
	return s.store.ListAllFolders()
}

// CreateFolder creates a folder below the docs root.
func (s *Service) CreateFolder(path string) (string, error) {
	return s.store.CreateFolder(path)
}

// MoveFolder renames a folder and re-indexes every document it contains.
func (s *Service) MoveFolder(sourcePath, destinationPath string) (string, error) {
	docs, err := s.store.ListFolderDocs(sourcePath)
	if err != nil {
		return "", err
	}

	source, err := s.store.NormalizeFolderPath(sourcePath)
	if err != nil {
		return "", fmt.Errorf("source path: %w", err)
	}
	destination, err := s.store.MoveFolder(sourcePath, destinationPath)
	if err != nil {
		return "", err
	}

	if s.worker != nil {
		for _, docPath := range docs {
			movedPath := strings.TrimPrefix(docPath, source+"/")
			s.worker.EnqueueDelete(docPath)
			s.worker.EnqueueUpsert(destination + "/" + movedPath)
		}
	}
	return destination, nil
}

// DeleteFolder removes a folder. Unless recursive is true the folder must be
// empty. Documents below the folder are removed from the index.
func (s *Service) DeleteFolder(path string, recursive bool) ([]string, error) {
	var docs []string
	if recursive {
		var err error
		docs, err = s.store.ListFolderDocs(path)
		if err != nil {
			return nil, err
		}
	}

	if err := s.store.DeleteFolder(path, recursive); err != nil {
		return nil, err
	}

	if s.worker != nil {
		for _, docPath := range docs {
			s.worker.EnqueueDelete(docPath)
		}
	}
	return docs, nil
}

func (s *Service) ReadDoc(path string) (*storage.Document, error) {
	return s.store.Read(path)
}

func (s *Service) CreateDoc(path, content string) (*storage.Document, error) {
	doc, err := s.store.Create(path, content)
	if err != nil {
		return nil, err
	}
	if s.worker != nil {
		s.worker.EnqueueUpsert(doc.Path)
	}
	return doc, nil
}

func (s *Service) SaveDoc(path, content, expectedHash string) (*storage.Document, error) {
	doc, err := s.store.Save(path, content, expectedHash)
	if err != nil {
		return nil, err
	}
	if s.worker != nil {
		s.worker.EnqueueUpsert(doc.Path)
	}
	return doc, nil
}

func (s *Service) EditDoc(path, oldStr, newStr string, replaceAll bool) (*storage.Document, error) {
	doc, err := s.store.Edit(path, oldStr, newStr, replaceAll)
	if err != nil {
		return nil, err
	}
	if s.worker != nil {
		s.worker.EnqueueUpsert(doc.Path)
	}
	return doc, nil
}

func (s *Service) MoveDoc(sourcePath, destinationPath string) (*storage.Document, error) {
	source, err := s.store.NormalizePath(sourcePath)
	if err != nil {
		return nil, fmt.Errorf("source path: %w", err)
	}
	doc, err := s.store.Move(source, destinationPath)
	if err != nil {
		return nil, err
	}
	if s.worker != nil {
		s.worker.EnqueueUpsert(source)
		s.worker.EnqueueUpsert(doc.Path)
	}
	return doc, nil
}

func (s *Service) DeleteDoc(path string) error {
	norm, err := s.store.NormalizePath(path)
	if err != nil {
		return err
	}
	if err := s.store.Delete(norm); err != nil {
		return err
	}
	if s.worker != nil {
		s.worker.EnqueueDelete(norm)
	}
	return nil
}

func (s *Service) Search(ctx context.Context, req index.SearchRequest) (*SearchResponse, error) {
	started := time.Now()
	if err := s.prepareSearch(&req); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidSearch, err)
	}
	resp := &SearchResponse{Query: req.Query, RequestedMode: req.Mode, EffectiveMode: req.Mode}
	var stats SearchDiagnostics
	var queryVec []float32
	if req.Mode == index.SearchModeVector || req.Mode == index.SearchModeHybrid {
		start := time.Now()
		if s.embedder == nil || !s.embedder.Enabled() {
			if req.Mode == index.SearchModeVector {
				return nil, errors.New("vector search is unavailable: EMBEDDING_API_KEY is not configured")
			}
			resp.Notice = "embedding disabled; fell back to full-text search"
		} else {
			vecs, err := s.embedder.Embed(ctx, []string{req.Query})
			if err == nil && (len(vecs) == 0 || len(vecs[0]) == 0) {
				err = errors.New("empty query embedding")
			}
			if err != nil {
				if req.Mode == index.SearchModeVector {
					return nil, fmt.Errorf("embed query: %w", err)
				}
				resp.Notice = fmt.Sprintf("embedding request failed (%v); fell back to full-text search", err)
			} else {
				queryVec = vecs[0]
			}
		}
		if len(queryVec) == 0 {
			resp.EffectiveMode = index.SearchModeFTS
		}
		stats.EmbeddingMS = elapsedMS(start)
	}

	rerankActive := req.Mode != index.SearchModeExact && (req.Rerank == nil || *req.Rerank) && s.reranker != nil && s.reranker.Enabled()
	recall := req
	recall.Mode = resp.EffectiveMode
	if rerankActive {
		recall.TopK = max(req.TopK, s.rerankTopK)
	} else if req.MaxChunksPerDoc > 0 && req.Mode != index.SearchModeExact {
		recall.TopK = max(req.TopK*4, 40)
	}
	start := time.Now()
	var hits []index.SearchHit
	var err error
	if req.Mode == index.SearchModeExact {
		hits, err = s.searchExact(ctx, req)
	} else {
		hits, err = s.engine.Search(ctx, recall, queryVec)
	}
	if err != nil {
		return nil, err
	}
	stats.RecallMS = elapsedMS(start)
	stats.Recalled = len(hits)
	if len(hits) == 0 {
		stats.EmptyReason = "no_candidates"
	} else if rerankActive {
		minScore := s.rerankMinScore
		if req.MinScore != nil {
			minScore = *req.MinScore
		}
		start = time.Now()
		ranked, err := s.rerankHits(ctx, req.Query, hits, minScore, &stats)
		stats.RerankMS = elapsedMS(start)
		if err != nil {
			resp.Notice = appendNotice(resp.Notice, fmt.Sprintf("rerank failed (%v); returned unreranked results", err))
		} else {
			hits = ranked
			resp.Reranked = true
		}
	}
	resp.Hits = selectHits(hits, req)
	if req.Explain {
		stats.TotalMS = elapsedMS(started)
		resp.Diagnostics = &stats
	}
	return resp, nil
}

func (s *Service) rerankHits(ctx context.Context, query string, hits []index.SearchHit, minScore float64, stats *SearchDiagnostics) ([]index.SearchHit, error) {
	documents := make([]string, len(hits))
	for i, hit := range hits {
		documents[i] = hit.Content
	}
	results, err := s.reranker.Rerank(ctx, query, documents)
	if err != nil {
		return nil, err
	}
	stats.RerankReturned = len(results)
	for _, result := range results {
		if result.Index < 0 || result.Index >= len(hits) {
			return nil, fmt.Errorf("rerank returned out-of-range index %d", result.Index)
		}
	}
	ranked := make([]index.SearchHit, 0, len(results))
	for _, result := range results {
		if stats.BestScore == nil || result.Score > *stats.BestScore {
			stats.BestScore = &result.Score
		}
		if result.Score < minScore {
			stats.FilteredByScore++
			continue
		}
		hit := hits[result.Index]
		hit.Score = float32(result.Score)
		ranked = append(ranked, hit)
	}
	if len(results) == 0 {
		stats.EmptyReason = "reranker_empty"
	} else if len(ranked) == 0 {
		stats.EmptyReason = "below_min_score"
	}
	return ranked, nil
}

func appendNotice(existing, addition string) string {
	if existing == "" {
		return addition
	}
	return existing + "; " + addition
}

func (s *Service) ReindexAll(ctx context.Context) (index.SyncStats, error) {
	if s.worker == nil {
		return index.SyncStats{}, errors.New("index worker is not configured")
	}
	return s.worker.SyncAll(ctx)
}

func (s *Service) Status() (StatusInfo, error) {
	docs, err := s.store.List("")
	if err != nil {
		return StatusInfo{}, err
	}
	enabled := s.embedder != nil && s.embedder.Enabled()
	dim := 0
	if s.embedder != nil {
		dim = s.embedder.Dimension()
	}
	return StatusInfo{
		DocsDir:          s.store.RootDir(),
		DocumentCount:    len(docs),
		EmbeddingEnabled: enabled,
		EmbeddingDim:     dim,
	}, nil
}
