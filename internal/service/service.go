package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"md-server/internal/embedding"
	"md-server/internal/index"
	"md-server/internal/rerank"
	"md-server/internal/storage"
)

type SearchResponse struct {
	Query         string            `json:"query"`
	RequestedMode index.SearchMode  `json:"requested_mode"`
	EffectiveMode index.SearchMode  `json:"effective_mode"`
	Reranked      bool              `json:"reranked"`
	Notice        string            `json:"notice,omitempty"`
	Hits          []index.SearchHit `json:"hits"`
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
	req.Query = strings.TrimSpace(req.Query)
	if req.Query == "" {
		return nil, errors.New("search query must not be empty")
	}
	if req.TopK <= 0 {
		req.TopK = 10
	}
	if req.TopK > 50 {
		req.TopK = 50
	}
	if req.Mode == "" {
		req.Mode = index.SearchModeHybrid
	}

	requestedMode := req.Mode
	effectiveMode := req.Mode
	var (
		queryVec []float32
		notice   string
	)

	needsVector := req.Mode == index.SearchModeVector || req.Mode == index.SearchModeHybrid
	if needsVector {
		if s.embedder == nil || !s.embedder.Enabled() {
			if req.Mode == index.SearchModeVector {
				return nil, errors.New("vector search is unavailable: EMBEDDING_API_KEY is not configured")
			}
			effectiveMode = index.SearchModeFTS
			notice = "embedding disabled; fell back to full-text search"
		} else {
			vecs, err := s.embedder.Embed(ctx, []string{req.Query})
			if err != nil {
				if req.Mode == index.SearchModeVector {
					return nil, fmt.Errorf("embed query: %w", err)
				}
				effectiveMode = index.SearchModeFTS
				notice = fmt.Sprintf("embedding request failed (%v); fell back to full-text search", err)
			} else if len(vecs) > 0 {
				queryVec = vecs[0]
			}
		}
	}

	rerankActive := s.reranker != nil && s.reranker.Enabled()

	// Recall more candidates than the caller asked for, so the reranker has
	// room to promote relevant chunks that ranked low in the first pass.
	recallTopK := req.TopK
	if rerankActive && s.rerankTopK > recallTopK {
		recallTopK = s.rerankTopK
	}
	recallReq := req
	recallReq.TopK = recallTopK

	hits, err := s.engine.Search(ctx, recallReq, queryVec)
	if err != nil {
		return nil, err
	}
	if hits == nil {
		hits = []index.SearchHit{}
	}

	reranked := false
	if rerankActive && len(hits) > 0 {
		rerankedHits, rerankErr := s.rerankHits(ctx, req.Query, hits, req.TopK)
		if rerankErr != nil {
			// Reranking is an optional refinement: fall back to the raw recall
			// order so a rerank outage never breaks search. The recall pool was
			// widened for the reranker, so trim it back to the caller's TopK.
			notice = appendNotice(notice, fmt.Sprintf("rerank failed (%v); returned unreranked results", rerankErr))
			hits = hits[:min(len(hits), req.TopK)]
		} else {
			hits = rerankedHits
			reranked = true
		}
	} else if len(hits) > req.TopK {
		hits = hits[:req.TopK]
	}

	return &SearchResponse{
		Query:         req.Query,
		RequestedMode: requestedMode,
		EffectiveMode: effectiveMode,
		Reranked:      reranked,
		Notice:        notice,
		Hits:          hits,
	}, nil
}

// rerankHits scores the recall candidates with the rerank model, drops any
// chunk below the configured relevance threshold, and returns at most topK
// hits ordered by descending rerank score.
func (s *Service) rerankHits(
	ctx context.Context,
	query string,
	hits []index.SearchHit,
	topK int,
) ([]index.SearchHit, error) {
	documents := make([]string, len(hits))
	for i, hit := range hits {
		documents[i] = hit.Content
	}

	results, err := s.reranker.Rerank(ctx, query, documents)
	if err != nil {
		return nil, err
	}

	reranked := make([]index.SearchHit, 0, len(results))
	for _, result := range results {
		if result.Index < 0 || result.Index >= len(hits) {
			return nil, fmt.Errorf("rerank returned out-of-range index %d", result.Index)
		}
		if result.Score < s.rerankMinScore {
			continue
		}
		hit := hits[result.Index]
		hit.Score = float32(result.Score)
		reranked = append(reranked, hit)
		if len(reranked) >= topK {
			break
		}
	}
	return reranked, nil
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
