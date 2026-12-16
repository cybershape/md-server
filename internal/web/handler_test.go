package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"md-server/internal/embedding"
	"md-server/internal/index"
	"md-server/internal/mcpserver"
	"md-server/internal/service"
	"md-server/internal/storage"
)

type memoryEngine struct {
	mu     sync.RWMutex
	chunks map[string]index.IndexedChunk
}

func newMemoryEngine() *memoryEngine {
	return &memoryEngine{chunks: make(map[string]index.IndexedChunk)}
}

func (m *memoryEngine) ListDocChunks(_ context.Context, docPath string, _ bool) ([]index.IndexedChunk, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []index.IndexedChunk
	for _, ch := range m.chunks {
		if ch.DocPath == docPath {
			out = append(out, ch)
		}
	}
	return out, nil
}

func (m *memoryEngine) LoadVectorsByTextHashes(_ context.Context, textHashes []string) (map[string][]float32, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	wanted := make(map[string]struct{}, len(textHashes))
	for _, h := range textHashes {
		wanted[h] = struct{}{}
	}
	out := make(map[string][]float32)
	for _, ch := range m.chunks {
		if _, ok := wanted[ch.TextHash]; ok && len(ch.Vector) > 0 {
			out[ch.TextHash] = ch.Vector
		}
	}
	return out, nil
}

func (m *memoryEngine) ApplyChunkDiff(_ context.Context, deletingIDs []string, upserting []index.IndexedChunk) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, ch := range upserting {
		m.chunks[ch.ChunkID] = ch
	}
	for _, id := range deletingIDs {
		delete(m.chunks, id)
	}
	return nil
}

func (m *memoryEngine) ListIndexedDocPaths(_ context.Context) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	seen := make(map[string]struct{})
	var paths []string
	for _, ch := range m.chunks {
		if _, ok := seen[ch.DocPath]; !ok {
			seen[ch.DocPath] = struct{}{}
			paths = append(paths, ch.DocPath)
		}
	}
	return paths, nil
}

func (m *memoryEngine) DeleteDocument(_ context.Context, docPath string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, ch := range m.chunks {
		if ch.DocPath == docPath {
			delete(m.chunks, id)
		}
	}
	return nil
}

func (m *memoryEngine) Search(_ context.Context, req index.SearchRequest, _ []float32) ([]index.SearchHit, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var hits []index.SearchHit
	q := strings.ToLower(req.Query)
	for _, ch := range m.chunks {
		if req.PathPrefix != "" && !strings.HasPrefix(ch.DocPath, req.PathPrefix) {
			continue
		}
		if strings.Contains(strings.ToLower(ch.Content), q) {
			hits = append(hits, index.SearchHit{
				ChunkID:   ch.ChunkID,
				DocPath:   ch.DocPath,
				Heading:   ch.Heading,
				Content:   ch.Content,
				StartLine: ch.StartLine,
				EndLine:   ch.EndLine,
				Score:     1.0,
			})
		}
	}
	return hits, nil
}

func (m *memoryEngine) Close() error { return nil }

func TestWebAPIAndAuthAndMCPMount(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	eng := newMemoryEngine()
	emb := embedding.NewNoop(4)
	worker := index.NewWorker(store, eng, emb, 500, 1, 10*time.Millisecond, 2, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	worker.Start(ctx)
	defer worker.Close()

	svc := service.New(store, eng, emb, worker)
	mcpSrv := mcpserver.New(svc)
	handler := NewHandler(svc, mcpSrv.StreamableHTTPHandler(nil), "secret-token", "")

	// Health endpoint does not require auth.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d", rec.Code)
	}

	// Protected API rejects missing token.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/docs", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// Create document via API.
	createBody, _ := json.Marshal(map[string]string{
		"path":    "guides/zvec.md",
		"content": "# Zvec Guide\n\nEmbedded vector and FTS search.\n",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/doc", bytes.NewReader(createBody))
	req.Header.Set("Authorization", "Bearer secret-token")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Wait briefly for debounced async worker to index.
	time.Sleep(60 * time.Millisecond)

	// Search via API (hybrid gracefully degrades to fts when embedding is disabled).
	req = httptest.NewRequest(http.MethodGet, "/api/search?q=vector&mode=hybrid", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("search status = %d body=%s", rec.Code, rec.Body.String())
	}
	var searchResp service.SearchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &searchResp); err != nil {
		t.Fatalf("decode search response: %v", err)
	}
	if searchResp.EffectiveMode != index.SearchModeFTS || len(searchResp.Hits) != 1 {
		t.Fatalf("unexpected search response: %+v", searchResp)
	}

	// Embedded Web UI loads at root.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "md-server") {
		t.Fatalf("unexpected root UI status=%d", rec.Code)
	}
}

func TestParseSearchRequest(t *testing.T) {
	for _, tc := range []struct {
		query string
		want  index.SearchRequest
	}{
		{"q=vector", index.SearchRequest{Query: "vector", TopK: 10}},
		{"q=vector&prefix=guides%2F&top_k=3&mode=fts", index.SearchRequest{
			Query: "vector", PathPrefix: "guides/", TopK: 3, Mode: "fts",
		}},
		{"q=vector&prefix=guides&path_prefix=guides&top_k=3&limit=03&rerank=true&min_score=0.75", index.SearchRequest{
			Query: "vector", PathPrefix: "guides", TopK: 3, Rerank: new(true), MinScore: new(0.75),
		}},
		{"q=two+words&mode=hybrid&path_prefix=guides%2F&limit=2&rerank=false&min_score=0&explain=1&group_by=document&max_chunks_per_doc=3&output=snippet&snippet_chars=120", index.SearchRequest{
			Query: "two words", Mode: "hybrid", PathPrefix: "guides/", TopK: 2,
			Rerank: new(false), MinScore: new(0.0), Explain: true, GroupBy: "document",
			MaxChunksPerDoc: 3, Output: "snippet", SnippetChars: 120,
		}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			got, err := parseSearchRequest(tc.query)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("request = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestWebSearch(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(store, newMemoryEngine(), embedding.NewNoop(4), nil)
	for _, path := range []string{"another.md", "guides/a.md", "guides/b.md"} {
		if _, err := svc.CreateDoc(path, "A vector search example."); err != nil {
			t.Fatal(err)
		}
	}
	handler := NewHandler(svc, nil, "", "")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/search?q=vector&mode=exact&path_prefix=guides%2F&limit=1&explain=true", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("search status = %d body=%s", rec.Code, rec.Body.String())
	}
	var resp service.SearchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Query != "vector" || resp.EffectiveMode != index.SearchModeExact || resp.Diagnostics == nil ||
		len(resp.Hits) != 1 || !strings.HasPrefix(resp.Hits[0].DocPath, "guides/") {
		t.Fatalf("unexpected search response: %+v", resp)
	}

	for _, query := range []string{
		"prefix=a&path_prefix=b", "top_k=2&limit=3", "q=other", "limit=2&limit=bad",
		"top_k=bad", "limit=", "top_k=2&limit=bad", "max_chunks_per_doc=1.2", "snippet_chars=bad",
		"rerank=bad", "explain=", "min_score=bad", "min_score=NaN", "min_score=Inf",
		"prefix=%ZZ", "mode=unknown", "mode=exact&min_score=0", "mode=exact&rerank=true",
		"group_by=unknown", "output=unknown", "max_chunks_per_doc=-1", "snippet_chars=-1",
	} {
		t.Run(query, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/search?q=vector&"+query, nil))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("search status = %d body=%s", rec.Code, rec.Body.String())
			}
			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["error"] == "" {
				t.Fatalf("invalid error response: %s", rec.Body.String())
			}
		})
	}
}

func TestWebStaticDirAndSPAFallback(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	eng := newMemoryEngine()
	emb := embedding.NewNoop(4)
	worker := index.NewWorker(store, eng, emb, 500, 1, 10*time.Millisecond, 2, nil)
	svc := service.New(store, eng, emb, worker)

	distDir := t.TempDir()
	assetsDir := filepath.Join(distDir, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatalf("mkdir assets: %v", err)
	}
	if err := os.WriteFile(filepath.Join(distDir, "index.html"), []byte("<html><body>custom-react-app</body></html>"), 0o644); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "app.js"), []byte("console.log('ok');"), 0o644); err != nil {
		t.Fatalf("write app.js: %v", err)
	}

	handler := NewHandler(svc, nil, "", distDir)
	if handler.ServingDir() != distDir {
		t.Fatalf("ServingDir = %q, want %q", handler.ServingDir(), distDir)
	}

	// Root serves compiled index.html with no-cache.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "custom-react-app") {
		t.Fatalf("root status=%d body=%s", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("root Cache-Control = %q, want no-cache", cc)
	}

	// Hashed assets get immutable cache header.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "console.log") {
		t.Fatalf("asset status=%d body=%s", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("asset Cache-Control = %q, want immutable", cc)
	}

	// Client route falls back to index.html.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/docs/notes", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "custom-react-app") {
		t.Fatalf("spa fallback status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Missing file with extension returns 404.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing asset status=%d, want 404", rec.Code)
	}
}

func TestWebFolderAndMoveAPI(t *testing.T) {
	root := t.TempDir()
	store, err := storage.New(root)
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	eng := newMemoryEngine()
	emb := embedding.NewNoop(4)
	worker := index.NewWorker(store, eng, emb, 500, 1, 10*time.Millisecond, 2, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	worker.Start(ctx)
	defer worker.Close()

	svc := service.New(store, eng, emb, worker)
	handler := NewHandler(svc, nil, "", "")

	call := func(method, target string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var reader io.Reader
		if body != nil {
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("marshal body: %v", err)
			}
			reader = bytes.NewReader(raw)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(method, target, reader))
		return rec
	}

	if rec := call(http.MethodPost, "/api/doc", map[string]string{
		"path":    "notes/guide.md",
		"content": "# Guide\n\nVector search notes.\n",
	}); rec.Code != http.StatusCreated {
		t.Fatalf("create doc status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Create a folder and list folders (the new folder has no document yet).
	if rec := call(http.MethodPost, "/api/folder", map[string]string{"path": "archive/2026"}); rec.Code != http.StatusCreated {
		t.Fatalf("create folder status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec := call(http.MethodPost, "/api/folder", map[string]string{"path": "archive/2026"}); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate folder status = %d, want 409", rec.Code)
	}
	if rec := call(http.MethodPost, "/api/folder", map[string]string{"path": "../escape"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid folder status = %d, want 400", rec.Code)
	}

	rec := call(http.MethodGet, "/api/folders", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list folders status = %d body=%s", rec.Code, rec.Body.String())
	}
	var folderResp struct {
		Folders []string `json:"folders"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &folderResp); err != nil {
		t.Fatalf("decode folders: %v", err)
	}
	if !reflect.DeepEqual(folderResp.Folders, []string{"archive", "archive/2026", "notes"}) {
		t.Fatalf("folders = %v", folderResp.Folders)
	}

	// Move a document into another folder.
	rec = call(http.MethodPost, "/api/doc/move", map[string]string{
		"source_path":      "notes/guide.md",
		"destination_path": "archive/2026/guide.md",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("move doc status = %d body=%s", rec.Code, rec.Body.String())
	}
	var moved storage.Document
	if err := json.Unmarshal(rec.Body.Bytes(), &moved); err != nil {
		t.Fatalf("decode moved doc: %v", err)
	}
	if moved.Path != "archive/2026/guide.md" || moved.Title != "Guide" {
		t.Fatalf("unexpected moved doc: %+v", moved)
	}

	// The index follows the moved document: old path gone, new path searchable.
	time.Sleep(80 * time.Millisecond)
	rec = call(http.MethodGet, "/api/search?q=vector&mode=fts", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("search status = %d body=%s", rec.Code, rec.Body.String())
	}
	var searchResp service.SearchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &searchResp); err != nil {
		t.Fatalf("decode search response: %v", err)
	}
	if len(searchResp.Hits) != 1 || searchResp.Hits[0].DocPath != "archive/2026/guide.md" {
		t.Fatalf("unexpected hits after move: %+v", searchResp.Hits)
	}

	// Move an existing document onto an existing path.
	if rec := call(http.MethodPost, "/api/doc/move", map[string]string{
		"source_path":      "archive/2026/guide.md",
		"destination_path": "archive/2026/guide.md",
	}); rec.Code != http.StatusConflict {
		t.Fatalf("move onto itself status = %d, want 409", rec.Code)
	}

	// Rename a folder; documents below it follow.
	rec = call(http.MethodPost, "/api/folder/move", map[string]string{
		"source_path":      "archive/2026",
		"destination_path": "archive/2027",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("move folder status = %d body=%s", rec.Code, rec.Body.String())
	}
	if _, err := store.Read("archive/2027/guide.md"); err != nil {
		t.Fatalf("document did not follow folder move: %v", err)
	}

	// Moving a folder into itself is rejected.
	if rec := call(http.MethodPost, "/api/folder/move", map[string]string{
		"source_path":      "archive",
		"destination_path": "archive/2027/nested",
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("move folder into itself status = %d, want 400", rec.Code)
	}

	// A non-empty folder cannot be deleted unless recursive is requested.
	if rec := call(http.MethodDelete, "/api/folder?path=archive", nil); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("delete non-empty folder status = %d, want 428 body=%s", rec.Code, rec.Body.String())
	}
	rec = call(http.MethodDelete, "/api/folder?path=archive&recursive=true", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("recursive delete status = %d body=%s", rec.Code, rec.Body.String())
	}
	var deleteResp struct {
		Deleted          string   `json:"deleted"`
		DeletedDocuments []string `json:"deleted_documents"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &deleteResp); err != nil {
		t.Fatalf("decode delete response: %v", err)
	}
	if deleteResp.Deleted != "archive" || !reflect.DeepEqual(deleteResp.DeletedDocuments, []string{"archive/2027/guide.md"}) {
		t.Fatalf("unexpected delete response: %+v", deleteResp)
	}

	time.Sleep(80 * time.Millisecond)
	rec = call(http.MethodGet, "/api/search?q=vector&mode=fts", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("search after delete status = %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &searchResp); err != nil {
		t.Fatalf("decode search response: %v", err)
	}
	if len(searchResp.Hits) != 0 {
		t.Fatalf("expected index to drop deleted folder docs, got %+v", searchResp.Hits)
	}

	if rec := call(http.MethodDelete, "/api/folder?path=archive", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing folder status = %d, want 404", rec.Code)
	}
}
