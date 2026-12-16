package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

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

type moveIndexEngine struct {
	noopEngine
	paths map[string]bool
}

func (e *moveIndexEngine) ApplyChunkDiff(_ context.Context, _ []string, upserting []index.IndexedChunk) error {
	for _, chunk := range upserting {
		e.paths[chunk.DocPath] = true
	}
	return nil
}

func (e *moveIndexEngine) DeleteDocument(_ context.Context, docPath string) error {
	delete(e.paths, docPath)
	return nil
}

func TestMoveDocumentRefreshesIndex(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const source = "notes/move.md"
	const destination = "archive/move.md"
	if _, err := store.Create(source, "# Move\n\nDocument to archive."); err != nil {
		t.Fatal(err)
	}

	synctest.Test(t, func(t *testing.T) {
		engine := &moveIndexEngine{paths: make(map[string]bool)}
		embedder := embedding.NewNoop(4)
		const debounce = time.Second
		worker := index.NewWorker(store, engine, embedder, 1000, 1, debounce, 1, nil)
		if _, err := worker.IndexNow(t.Context(), source); err != nil {
			t.Fatal(err)
		}
		if !engine.paths[source] {
			t.Fatalf("source was not indexed: %v", engine.paths)
		}
		worker.Start(t.Context())
		defer worker.Close()

		svc := service.New(store, engine, embedder, worker)
		if _, err := svc.MoveDoc(" notes\\move.md ", destination); err != nil {
			t.Fatal(err)
		}
		time.Sleep(debounce)
		synctest.Wait()
		if len(engine.paths) != 1 || !engine.paths[destination] {
			t.Fatalf("indexed paths after move = %v, want only %q", engine.paths, destination)
		}
	})
}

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
	if len(tools.Tools) != 10 {
		t.Fatalf("expected 10 MCP tools, got %d", len(tools.Tools))
	}
	foundMove := false
	for _, tool := range tools.Tools {
		if tool.Name == "move_document" {
			foundMove = true
			break
		}
	}
	if !foundMove {
		t.Fatal("move_document not listed")
	}

	const sourcePath = "notes/sub/mcp.md"
	callRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "create_document",
		Arguments: map[string]any{
			"path":    sourcePath,
			"content": "# MCP\n\nCreated over Streamable HTTP.\n",
		},
	})
	if err != nil {
		t.Fatalf("CallTool create_document: %v", err)
	}
	if callRes.IsError {
		t.Fatalf("create_document returned tool error: %+v", callRes.Content)
	}

	doc, err := store.Read(sourcePath)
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

	const destinationPath = "archive/2026/mcp.md"
	move := func(t *testing.T, source, destination string) *mcp.CallToolResult {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name: "move_document",
			Arguments: map[string]any{
				"source_path":      source,
				"destination_path": destination,
			},
		})
		if err != nil {
			t.Fatalf("CallTool move_document: %v", err)
		}
		return result
	}

	moved := move(t, sourcePath, destinationPath)
	if moved.IsError {
		t.Fatalf("move_document returned tool error: %+v", moved.Content)
	}
	movedJSON, err := json.Marshal(moved.StructuredContent)
	if err != nil {
		t.Fatalf("marshal move_document output: %v", err)
	}
	var movedDoc storage.Document
	if err := json.Unmarshal(movedJSON, &movedDoc); err != nil {
		t.Fatalf("unmarshal move_document output: %v", err)
	}
	if movedDoc.Path != destinationPath || movedDoc.Content != doc.Content || movedDoc.Hash != doc.Hash {
		t.Fatalf("move_document output = %+v, want destination path %q and unchanged content/hash", movedDoc, destinationPath)
	}
	if _, err := store.Read(sourcePath); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("reading source after move: got %v, want %v", err, storage.ErrNotFound)
	}
	if destination, err := store.Read(destinationPath); err != nil || destination.Content != doc.Content {
		t.Fatalf("reading destination after move: got %+v, %v", destination, err)
	}

	const occupiedPath = "backup/mcp.md"
	const occupiedContent = "# Existing document\n"
	if _, err := store.Create(occupiedPath, occupiedContent); err != nil {
		t.Fatalf("create occupied destination: %v", err)
	}
	for _, tc := range []struct {
		name        string
		source      string
		destination string
		wantErr     error
	}{
		{"occupied destination", destinationPath, occupiedPath, storage.ErrAlreadyExists},
		{"missing source", sourcePath, "archive/missing.md", storage.ErrNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := move(t, tc.source, tc.destination)
			if !result.IsError || len(result.Content) == 0 {
				t.Fatalf("move_document result = %+v, want tool error %v", result, tc.wantErr)
			}
			text, ok := result.Content[0].(*mcp.TextContent)
			if !ok || !strings.Contains(text.Text, tc.wantErr.Error()) {
				t.Fatalf("move_document error content = %v, want %v", result.Content, tc.wantErr)
			}
		})
	}
	if destination, err := store.Read(occupiedPath); err != nil || destination.Content != occupiedContent {
		t.Fatalf("occupied destination changed: got %+v, %v", destination, err)
	}
	if source, err := store.Read(destinationPath); err != nil || source.Content != doc.Content {
		t.Fatalf("source changed after rejected move: got %+v, %v", source, err)
	}
}

func TestMCPDocumentWorkflow(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(store, noopEngine{}, embedding.NewNoop(4), nil)
	httpSrv := httptest.NewServer(New(svc).StreamableHTTPHandler(nil))
	defer httpSrv.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.1.0"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: httpSrv.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	call := func(name string, args map[string]any, wantErr bool) map[string]any {
		t.Helper()
		res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError != wantErr {
			t.Fatalf("%s: %+v", name, res.Content)
		}
		if wantErr {
			return nil
		}
		return res.StructuredContent.(map[string]any)
	}
	const path = "projects/foo/test.md"
	created := call("create_document", map[string]any{"path": path, "content": "# 笔记\n## 本周\n记录 TASK-123\n", "return_content": false}, false)
	if _, ok := created["content"]; ok || created["hash"] == nil || created["title"] != "笔记" {
		t.Fatalf("create: %+v", created)
	}
	list := call("list_documents", map[string]any{"path_prefix": "projects/foo/"}, false)
	if len(list["documents"].([]any)) != 1 {
		t.Fatalf("list: %+v", list)
	}
	result := call("search_documents", map[string]any{"query": "TASK-123", "mode": "exact", "prefix": "projects/foo", "limit": 1, "explain": true}, false)
	hit := result["hits"].([]any)[0].(map[string]any)
	if hit["path"] != path || hit["doc_path"] != path || hit["title"] != "笔记" || result["diagnostics"] == nil {
		t.Fatalf("search: %+v", result)
	}
	doc := call("read_document", map[string]any{"path": hit["path"], "offset": hit["start_line"], "limit": 1, "include_outline": true}, false)
	if doc["content"] != "记录 TASK-123\n" || doc["hash"] != created["hash"] || len(doc["outline"].([]any)) != 2 {
		t.Fatalf("read: %+v", doc)
	}
	args := map[string]any{"path": path, "heading": "本周", "position": "start", "expected_hash": doc["hash"], "content": "新增", "return_content": false}
	appended := call("append_document", args, false)
	if _, ok := appended["content"]; ok || appended["hash"] == created["hash"] {
		t.Fatalf("append: %+v", appended)
	}
	call("append_document", args, true)
	section := call("read_document", map[string]any{"path_or_id": path, "heading": "本周"}, false)
	if section["content"] != "## 本周\n新增\n记录 TASK-123\n" || section["hash"] != appended["hash"] {
		t.Fatalf("section: %+v", section)
	}
	result = call("search_documents", map[string]any{"query": "missing", "mode": "fts", "rerank": false, "min_score": 0}, false)
	if hits, ok := result["hits"].([]any); !ok || len(hits) != 0 || result["diagnostics"] != nil {
		t.Fatalf("empty: %+v", result)
	}
	call("search_documents", map[string]any{"query": "x", "limit": 1, "top_k": 2}, true)
	call("list_documents", map[string]any{"prefix": "a", "path_prefix": "b"}, true)
	call("read_document", map[string]any{"path": path, "tail": 1, "offset": 1}, true)
}
