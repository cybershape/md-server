package mcpserver

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"md-server/internal/index"
	"md-server/internal/service"
	"md-server/internal/storage"
)

type Server struct {
	svc *service.Service
	mcp *mcp.Server
}

func New(svc *service.Service) *Server {
	s := mcp.NewServer(&mcp.Implementation{
		Name:    "md-server",
		Version: "0.1.0",
	}, &mcp.ServerOptions{
		Instructions: "Markdown document server with full-text (BM25) and vector/hybrid search powered by Zvec.",
	})

	wrapper := &Server{
		svc: svc,
		mcp: s,
	}
	wrapper.registerTools()
	return wrapper
}

func (s *Server) StreamableHTTPHandler(logger *slog.Logger) http.Handler {
	return mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return s.mcp
	}, &mcp.StreamableHTTPOptions{
		Stateless: true,
		Logger:    logger,
	})
}

func (s *Server) RunStdio(ctx context.Context) error {
	return s.mcp.Run(ctx, &mcp.StdioTransport{})
}

type prefixInput struct {
	Prefix     string `json:"prefix,omitempty" jsonschema:"Relative path prefix such as projects/app/"`
	PathPrefix string `json:"path_prefix,omitempty" jsonschema:"Alias of prefix"`
}

func (in prefixInput) value() (string, error) {
	if in.Prefix != "" && in.PathPrefix != "" && in.Prefix != in.PathPrefix {
		return "", errors.New("conflicting prefix and path_prefix")
	}
	return cmp.Or(in.PathPrefix, in.Prefix), nil
}

type listDocsOutput struct {
	Documents []storage.DocumentMeta `json:"documents"`
}

type listFoldersOutput struct {
	Folders []string `json:"folders"`
}

type pathInput struct {
	Path string `json:"path" jsonschema:"Relative markdown path ending with .md (e.g. 'notes/design.md')"`
}

type readDocInput struct {
	Path           string `json:"path,omitempty" jsonschema:"Relative .md path from search or list, required unless using path_or_id"`
	PathOrID       string `json:"path_or_id,omitempty" jsonschema:"Alias for path, only accepts a relative .md path"`
	Offset         int    `json:"offset,omitempty" jsonschema:"First line to read (1-based)"`
	Limit          int    `json:"limit,omitempty" jsonschema:"Maximum lines to return starting at offset or line 1"`
	Tail           int    `json:"tail,omitempty" jsonschema:"Last N lines, exclusive with other ranges"`
	Heading        string `json:"heading,omitempty" jsonschema:"Unique Markdown heading text without #, includes subsections, exclusive with line ranges"`
	IncludeOutline bool   `json:"include_outline,omitempty" jsonschema:"Include full outline with level, title, start_line and end_line"`
}

type appendDocInput struct {
	Path          string `json:"path" jsonschema:"Relative markdown path ending with .md"`
	Content       string `json:"content" jsonschema:"Markdown to insert"`
	Heading       string `json:"heading,omitempty" jsonschema:"Unique heading text without #, omit to insert at the document boundary"`
	Position      string `json:"position,omitempty" jsonschema:"end (default, after subsections) or start (immediately below heading)"`
	ExpectedHash  string `json:"expected_hash,omitempty" jsonschema:"Reject if the full document hash has changed"`
	ReturnContent *bool  `json:"return_content,omitempty" jsonschema:"Set false to return metadata and hash only"`
}

type writeResult struct {
	storage.DocumentMeta
	Hash    string  `json:"hash"`
	Content *string `json:"content,omitempty"`
}

func writeResponse(doc *storage.Document, err error, returnContent *bool) (*mcp.CallToolResult, *writeResult, error) {
	if err != nil {
		return nil, nil, err
	}
	out := &writeResult{DocumentMeta: doc.DocumentMeta, Hash: doc.Hash}
	if returnContent == nil || *returnContent {
		out.Content = &doc.Content
	}
	return nil, out, nil
}

type createDocInput struct {
	Path          string `json:"path" jsonschema:"Relative markdown path ending with .md"`
	Content       string `json:"content" jsonschema:"Full markdown content"`
	ReturnContent *bool  `json:"return_content,omitempty" jsonschema:"Set false to return metadata and hash only"`
}

type updateDocInput struct {
	Path          string `json:"path" jsonschema:"Relative markdown path ending with .md"`
	Content       string `json:"content" jsonschema:"Full replacement markdown content"`
	ExpectedHash  string `json:"expected_hash,omitempty" jsonschema:"Optional SHA-256 hash from read_document for optimistic concurrency check"`
	ReturnContent *bool  `json:"return_content,omitempty" jsonschema:"Set false to return metadata and hash only"`
}

type editDocInput struct {
	Path          string `json:"path" jsonschema:"Relative markdown path ending with .md"`
	OldString     string `json:"old_string" jsonschema:"Exact substring to find and replace"`
	NewString     string `json:"new_string" jsonschema:"Replacement substring"`
	ReplaceAll    bool   `json:"replace_all,omitempty" jsonschema:"Replace all occurrences instead of requiring a unique match"`
	ReturnContent *bool  `json:"return_content,omitempty" jsonschema:"Set false to return metadata and hash only"`
}

type moveDocInput struct {
	SourcePath      string `json:"source_path" jsonschema:"Full relative path of the source Markdown file ending with .md (e.g. 'notes/design.md')"`
	DestinationPath string `json:"destination_path" jsonschema:"Full relative path of the destination Markdown file ending with .md (e.g. 'archive/design.md')"`
	ReturnContent   *bool  `json:"return_content,omitempty" jsonschema:"Set false to return metadata and hash only"`
}

type deleteDocOutput struct {
	Deleted string `json:"deleted"`
}

type searchDocsInput struct {
	Query           string           `json:"query" jsonschema:"Search query text"`
	Mode            index.SearchMode `json:"mode,omitempty" jsonschema:"hybrid (default), fts, vector, or exact for case-sensitive literal matches in Markdown without embedding or reranking"`
	TopK            int              `json:"top_k,omitempty" jsonschema:"Maximum results (default 10, max 50)"`
	Limit           int              `json:"limit,omitempty" jsonschema:"Alias of top_k"`
	PathPrefix      string           `json:"path_prefix,omitempty" jsonschema:"Relative directory or exact .md path"`
	Prefix          string           `json:"prefix,omitempty" jsonschema:"Alias of path_prefix"`
	Rerank          *bool            `json:"rerank,omitempty" jsonschema:"Set false to bypass configured reranking"`
	MinScore        *float64         `json:"min_score,omitempty" jsonschema:"Override threshold (0 to 1) only for successful reranking"`
	Explain         bool             `json:"explain,omitempty" jsonschema:"Include candidate counts, rerank scores, empty reason and stage timings in diagnostics"`
	GroupBy         string           `json:"group_by,omitempty" jsonschema:"chunk (default) or document to keep the highest ranked match per document"`
	MaxChunksPerDoc int              `json:"max_chunks_per_doc,omitempty" jsonschema:"Cap hits per document in chunk mode"`
	Output          string           `json:"output,omitempty" jsonschema:"full (default), snippet for shorter content, or paths for unique path objects"`
	SnippetChars    int              `json:"snippet_chars,omitempty" jsonschema:"Maximum characters per snippet (default 200)"`
}

func (s *Server) registerTools() {
	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "list_folders",
		Description: "List folders containing Markdown documents directly or in subfolders, optionally filtered by path prefix. Empty folders are omitted.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in prefixInput) (*mcp.CallToolResult, listFoldersOutput, error) {
		prefix, err := in.value()
		if err != nil {
			return nil, listFoldersOutput{}, err
		}
		folders, err := s.svc.ListFolders(prefix)
		if err != nil {
			return nil, listFoldersOutput{}, err
		}
		if folders == nil {
			folders = []string{}
		}
		return nil, listFoldersOutput{Folders: folders}, nil
	})

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "list_documents",
		Description: "List Markdown documents stored on the server, optionally filtered by path prefix.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in prefixInput) (*mcp.CallToolResult, listDocsOutput, error) {
		prefix, err := in.value()
		if err != nil {
			return nil, listDocsOutput{}, err
		}
		docs, err := s.svc.ListDocs(prefix)
		if err != nil {
			return nil, listDocsOutput{}, err
		}
		if docs == nil {
			docs = []storage.DocumentMeta{}
		}
		return nil, listDocsOutput{Documents: docs}, nil
	})

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "read_document",
		Description: "Read full Markdown or select offset/limit, tail or heading. Returns content, total_lines, start_line, end_line and the full document hash. Use limit=1 with include_outline for a compact outline.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in readDocInput) (*mcp.CallToolResult, *service.ReadResult, error) {
		if in.Path != "" && in.PathOrID != "" && in.Path != in.PathOrID {
			return nil, nil, errors.New("conflicting path and path_or_id")
		}
		path := cmp.Or(in.Path, in.PathOrID)
		if path == "" {
			return nil, nil, errors.New("path is required, use the relative .md path from search_documents")
		}
		doc, err := s.svc.ReadDocument(path, service.ReadOptions{
			Offset: in.Offset, Limit: in.Limit, Tail: in.Tail, Heading: in.Heading, IncludeOutline: in.IncludeOutline,
		})
		return nil, doc, err
	})

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "append_document",
		Description: "Insert Markdown at the start or end of an existing document or a unique section. Use expected_hash for conflict protection.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in appendDocInput) (*mcp.CallToolResult, *writeResult, error) {
		doc, err := s.svc.AppendDocument(in.Path, in.Content, in.Heading, in.Position, in.ExpectedHash)
		return writeResponse(doc, err, in.ReturnContent)
	})

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "create_document",
		Description: "Create with path and content. Put the title in content as a # heading. Fails if the file already exists.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in createDocInput) (*mcp.CallToolResult, *writeResult, error) {
		doc, err := s.svc.CreateDoc(in.Path, in.Content)
		return writeResponse(doc, err, in.ReturnContent)
	})

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "update_document",
		Description: "Create or overwrite a Markdown document, with optional expected_hash conflict protection.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in updateDocInput) (*mcp.CallToolResult, *writeResult, error) {
		doc, err := s.svc.SaveDoc(in.Path, in.Content, in.ExpectedHash)
		return writeResponse(doc, err, in.ReturnContent)
	})

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "edit_document",
		Description: "Replace old_string with new_string. Use append_document for insertions or update_document for full content.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in editDocInput) (*mcp.CallToolResult, *writeResult, error) {
		doc, err := s.svc.EditDoc(in.Path, in.OldString, in.NewString, in.ReplaceAll)
		return writeResponse(doc, err, in.ReturnContent)
	})

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "move_document",
		Description: "Move a Markdown document to another directory, creating missing destination parent directories. Fails if the source does not exist or the destination already exists.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in moveDocInput) (*mcp.CallToolResult, *writeResult, error) {
		doc, err := s.svc.MoveDoc(in.SourcePath, in.DestinationPath)
		return writeResponse(doc, err, in.ReturnContent)
	})

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "delete_document",
		Description: "Delete a Markdown document from disk and remove it from the search index.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in pathInput) (*mcp.CallToolResult, deleteDocOutput, error) {
		if err := s.svc.DeleteDoc(in.Path); err != nil {
			return nil, deleteDocOutput{}, err
		}
		return nil, deleteDocOutput{Deleted: in.Path}, nil
	})

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "search_documents",
		Description: "Search Markdown. Returns hits[] with path (also doc_path), title, optional heading, content, start_line, end_line and score. Use hits.map(h => h.path) for paths. Use read_document with offset=start_line for context.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in searchDocsInput) (*mcp.CallToolResult, *service.SearchResponse, error) {
		prefix, err := (prefixInput{Prefix: in.Prefix, PathPrefix: in.PathPrefix}).value()
		if err != nil {
			return nil, nil, err
		}
		if in.Limit != 0 && in.TopK != 0 && in.Limit != in.TopK {
			return nil, nil, errors.New("conflicting top_k and limit")
		}
		resp, err := s.svc.Search(ctx, index.SearchRequest{
			Query: in.Query, Mode: in.Mode, TopK: cmp.Or(in.TopK, in.Limit), PathPrefix: prefix,
			Rerank: in.Rerank, MinScore: in.MinScore, Explain: in.Explain,
			GroupBy: in.GroupBy, MaxChunksPerDoc: in.MaxChunksPerDoc,
			Output: in.Output, SnippetChars: in.SnippetChars,
		})
		return nil, resp, err
	})
}
