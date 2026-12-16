package index

import "context"

type SearchMode string

const (
	SearchModeHybrid SearchMode = "hybrid"
	SearchModeFTS    SearchMode = "fts"
	SearchModeExact  SearchMode = "exact"
	SearchModeVector SearchMode = "vector"
)

type SearchRequest struct {
	Query           string
	Mode            SearchMode
	TopK            int
	PathPrefix      string
	Rerank          *bool
	MinScore        *float64
	Explain         bool
	GroupBy         string
	MaxChunksPerDoc int
	Output          string
	SnippetChars    int
}

type SearchHit struct {
	ChunkID   string  `json:"chunk_id,omitempty"`
	Path      string  `json:"path"`
	DocPath   string  `json:"doc_path"`
	Title     string  `json:"title,omitempty"`
	Heading   string  `json:"heading,omitempty"`
	Content   string  `json:"content,omitempty"`
	StartLine int     `json:"start_line,omitempty"`
	EndLine   int     `json:"end_line,omitempty"`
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
