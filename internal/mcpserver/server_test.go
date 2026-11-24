package mcpserver

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"md-server/internal/embedding"
	"md-server/internal/index"
	"md-server/internal/service"
	"md-server/internal/storage"
)

type noopEngine struct{}

func (noopEngine) ListDocChunks(context.Context, string, bool) ([]index.IndexedChunk, error) {
	return nil, nil
}
func (noopEngine) LoadVectorsByTextHashes(context.Context, []string) (map[string][]float32, error) {
	return nil, nil
}
func (noopEngine) ApplyChunkDiff(context.Context, []string, []index.IndexedChunk) error {
	return nil
}
func (noopEngine) ListIndexedDocPaths(context.Context) ([]string, error) { return nil, nil }
func (noopEngine) DeleteDocument(context.Context, string) error          { return nil }
func (noopEngine) Search(context.Context, index.SearchRequest, []float32) ([]index.SearchHit, error) {
	return nil, nil
}
func (noopEngine) Close() error { return nil }

func TestMCPStreamableHTTPTools(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	svc := service.New(store, noopEngine{}, embedding.NewNoop(4), nil)
	srv := New(svc)

	httpSrv := httptest.NewServer(srv.StreamableHTTPHandler(nil))
	defer httpSrv.Close()

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.1.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: httpSrv.URL}, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	defer session.Close()

	tools, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(tools.Tools) != 8 {
		t.Fatalf("expected 8 MCP tools, got %d", len(tools.Tools))
	}

	callRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "create_document",
		Arguments: map[string]any{
			"path":    "notes/sub/mcp.md",
			"content": "# MCP\n\nCreated over Streamable HTTP.\n",
		},
	})
	if err != nil {
		t.Fatalf("CallTool create_document: %v", err)
	}
	if callRes.IsError {
		t.Fatalf("create_document returned tool error: %+v", callRes.Content)
	}

	doc, err := store.Read("notes/sub/mcp.md")
	if err != nil {
		t.Fatalf("store.Read: %v", err)
	}
	if doc.Title != "MCP" {
		t.Fatalf("unexpected doc title: %q", doc.Title)
	}

	foldersRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "list_folders",
		Arguments: map[string]any{},
	})
	if err != nil {
		t.Fatalf("CallTool list_folders: %v", err)
	}
	if foldersRes.IsError {
		t.Fatalf("list_folders returned tool error: %+v", foldersRes.Content)
	}
	raw, err := json.Marshal(foldersRes.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out listFoldersOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal list_folders output: %v (raw=%s)", err, string(raw))
	}
	wantFolders := []string{"notes", "notes/sub"}
	if !reflect.DeepEqual(out.Folders, wantFolders) {
		t.Fatalf("list_folders = %v, want %v", out.Folders, wantFolders)
	}
}
