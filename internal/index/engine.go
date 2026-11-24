package index

import "context"

type SearchMode string

const (
	SearchModeHybrid SearchMode = "hybrid"
	SearchModeFTS    SearchMode = "fts"
	SearchModeVector SearchMode = "vector"
)

type SearchRequest struct {
	Query      string
	Mode       SearchMode
	TopK       int
	PathPrefix string
}

type SearchHit struct {
	ChunkID   string  `json:"chunk_id"`
	DocPath   string  `json:"doc_path"`
	Heading   string  `json:"heading,omitempty"`
	Content   string  `json:"content"`
	StartLine int     `json:"start_line"`
	EndLine   int     `json:"end_line"`
	Score     float32 `json:"score"`
}

type Engine interface {
	ListDocChunks(ctx context.Context, docPath string, includeVector bool) ([]IndexedChunk, error)
	LoadVectorsByTextHashes(ctx context.Context, textHashes []string) (map[string][]float32, error)
	ApplyChunkDiff(ctx context.Context, deletingIDs []string, upserting []IndexedChunk) error
	ListIndexedDocPaths(ctx context.Context) ([]string, error)
	DeleteDocument(ctx context.Context, docPath string) error
	Search(ctx context.Context, req SearchRequest, queryVector []float32) ([]SearchHit, error)
	Close() error
}
