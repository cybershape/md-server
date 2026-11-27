package mcpserver

import (
	"context"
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

type listDocsInput struct {
	Prefix string `json:"prefix,omitempty" jsonschema:"Optional relative directory prefix filter (e.g. 'notes/')"`
}

type listDocsOutput struct {
	Documents []storage.DocumentMeta `json:"documents"`
}

type listFoldersInput struct {
	Prefix string `json:"prefix,omitempty" jsonschema:"Optional relative folder prefix filter (e.g. 'projects' or 'projects/')"`
}

type listFoldersOutput struct {
	Folders []string `json:"folders"`
}

type pathInput struct {
	Path string `json:"path" jsonschema:"Relative markdown path ending with .md (e.g. 'notes/design.md')"`
}

type createDocInput struct {
	Path    string `json:"path" jsonschema:"Relative markdown path ending with .md"`
	Content string `json:"content" jsonschema:"Full markdown content"`
}

type updateDocInput struct {
	Path         string `json:"path" jsonschema:"Relative markdown path ending with .md"`
	Content      string `json:"content" jsonschema:"Full replacement markdown content"`
	ExpectedHash string `json:"expected_hash,omitempty" jsonschema:"Optional SHA-256 hash from read_document for optimistic concurrency check"`
}

type editDocInput struct {
	Path       string `json:"path" jsonschema:"Relative markdown path ending with .md"`
	OldString  string `json:"old_string" jsonschema:"Exact substring to find and replace"`
	NewString  string `json:"new_string" jsonschema:"Replacement substring"`
	ReplaceAll bool   `json:"replace_all,omitempty" jsonschema:"Replace all occurrences instead of requiring a unique match"`
}

type moveDocInput struct {
	SourcePath      string `json:"source_path" jsonschema:"Full relative path of the source Markdown file ending with .md (e.g. 'notes/design.md')"`
	DestinationPath string `json:"destination_path" jsonschema:"Full relative path of the destination Markdown file ending with .md (e.g. 'archive/design.md')"`
}

type deleteDocOutput struct {
	Deleted string `json:"deleted"`
}

type searchDocsInput struct {
	Query      string `json:"query" jsonschema:"Search query text"`
	Mode       string `json:"mode,omitempty" jsonschema:"Search mode: hybrid (default), fts, or vector"`
	TopK       int    `json:"top_k,omitempty" jsonschema:"Max number of matching chunks to return (default 10, max 50)"`
	PathPrefix string `json:"path_prefix,omitempty" jsonschema:"Optional relative path prefix filter"`
}

func (s *Server) registerTools() {
	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "list_folders",
		Description: "List folders containing Markdown documents directly or in subfolders, optionally filtered by path prefix. Empty folders are omitted.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in listFoldersInput) (*mcp.CallToolResult, listFoldersOutput, error) {
		folders, err := s.svc.ListFolders(in.Prefix)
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
	}, func(_ context.Context, _ *mcp.CallToolRequest, in listDocsInput) (*mcp.CallToolResult, listDocsOutput, error) {
		docs, err := s.svc.ListDocs(in.Prefix)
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
		Description: "Read a Markdown document's full content, metadata, and SHA-256 hash.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in pathInput) (*mcp.CallToolResult, *storage.Document, error) {
		doc, err := s.svc.ReadDoc(in.Path)
		return nil, doc, err
	})

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "create_document",
		Description: "Create a new Markdown document. Fails if the file already exists.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in createDocInput) (*mcp.CallToolResult, *storage.Document, error) {
		doc, err := s.svc.CreateDoc(in.Path, in.Content)
		return nil, doc, err
	})

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "update_document",
		Description: "Create or overwrite a Markdown document, with optional expected_hash conflict protection.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in updateDocInput) (*mcp.CallToolResult, *storage.Document, error) {
		doc, err := s.svc.SaveDoc(in.Path, in.Content, in.ExpectedHash)
		return nil, doc, err
	})

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "edit_document",
		Description: "Apply a targeted exact-string replacement inside an existing Markdown document.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in editDocInput) (*mcp.CallToolResult, *storage.Document, error) {
		doc, err := s.svc.EditDoc(in.Path, in.OldString, in.NewString, in.ReplaceAll)
		return nil, doc, err
	})

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "move_document",
		Description: "Move a Markdown document to another directory, creating missing destination parent directories. Fails if the source does not exist or the destination already exists.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in moveDocInput) (*mcp.CallToolResult, *storage.Document, error) {
		doc, err := s.svc.MoveDoc(in.SourcePath, in.DestinationPath)
		return nil, doc, err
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
		Description: "Search Markdown documents using full-text (BM25), vector similarity, or hybrid (RRF) search.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in searchDocsInput) (*mcp.CallToolResult, *service.SearchResponse, error) {
		resp, err := s.svc.Search(ctx, index.SearchRequest{
			Query:      in.Query,
			Mode:       index.SearchMode(in.Mode),
			TopK:       in.TopK,
			PathPrefix: in.PathPrefix,
		})
		return nil, resp, err
	})
}
