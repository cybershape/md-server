package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
