package index

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"md-server/internal/storage"
)

type fakeEngine struct {
	mu           sync.RWMutex
	chunks       map[string]IndexedChunk
	applyCalls   atomic.Int64
	upsertedCnt  atomic.Int64
	deletedCnt   atomic.Int64
	deleteDocCnt atomic.Int64
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{chunks: make(map[string]IndexedChunk)}
}

func (f *fakeEngine) ListDocChunks(_ context.Context, docPath string, includeVector bool) ([]IndexedChunk, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	var out []IndexedChunk
	for _, ch := range f.chunks {
		if ch.DocPath == docPath {
			if !includeVector {
				ch.Vector = nil
			}
			out = append(out, ch)
		}
	}
	return out, nil
}

func (f *fakeEngine) LoadVectorsByTextHashes(_ context.Context, textHashes []string) (map[string][]float32, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	wanted := make(map[string]struct{}, len(textHashes))
	for _, h := range textHashes {
		wanted[h] = struct{}{}
	}
	out := make(map[string][]float32)
	for _, ch := range f.chunks {
		if _, ok := wanted[ch.TextHash]; ok && len(ch.Vector) > 0 {
			out[ch.TextHash] = ch.Vector
		}
	}
	return out, nil
}

func (f *fakeEngine) ApplyChunkDiff(_ context.Context, deletingIDs []string, upserting []IndexedChunk) error {
	f.applyCalls.Add(1)
	f.upsertedCnt.Add(int64(len(upserting)))
	f.deletedCnt.Add(int64(len(deletingIDs)))

	f.mu.Lock()
	defer f.mu.Unlock()
	for _, ch := range upserting {
		f.chunks[ch.ChunkID] = ch
	}
	for _, id := range deletingIDs {
		delete(f.chunks, id)
	}
	return nil
}

func (f *fakeEngine) ListIndexedDocPaths(_ context.Context) ([]string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	seen := make(map[string]struct{})
	var paths []string
	for _, ch := range f.chunks {
		if _, ok := seen[ch.DocPath]; !ok {
			seen[ch.DocPath] = struct{}{}
			paths = append(paths, ch.DocPath)
		}
	}
	return paths, nil
}

func (f *fakeEngine) DeleteDocument(_ context.Context, docPath string) error {
	f.deleteDocCnt.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, ch := range f.chunks {
		if ch.DocPath == docPath {
			delete(f.chunks, id)
		}
	}
	return nil
}

func (f *fakeEngine) Search(_ context.Context, _ SearchRequest, _ []float32) ([]SearchHit, error) {
	return nil, nil
}

func (f *fakeEngine) Close() error { return nil }

type countingEmbedder struct {
	calls atomic.Int64
	texts atomic.Int64
}

func (e *countingEmbedder) Enabled() bool  { return true }
func (e *countingEmbedder) Dimension() int { return 4 }

func (e *countingEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	e.calls.Add(1)
	e.texts.Add(int64(len(texts)))
	out := make([][]float32, len(texts))
	for i, t := range texts {
		out[i] = []float32{float32(len(t) % 10) / 10.0, 0.2, 0.3, 0.4}
	}
	return out, nil
}

func TestWorkerIncrementalDiffVectorReuseAndOrphanCleanup(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	eng := newFakeEngine()
	emb := &countingEmbedder{}
	worker := NewWorker(store, eng, emb, 260, 1, 10*time.Millisecond, 2, nil)

	ctx := context.Background()

	section1 := "# Guide\n\n" + strings.Repeat("First section stable text. ", 8)
	section2 := "## Part Two\n\n" + strings.Repeat("Second section stable text. ", 8)
	docContent := section1 + "\n\n" + section2 + "\n"

	if _, err := store.Create("notes/guide.md", docContent); err != nil {
		t.Fatalf("Create: %v", err)
	}

	// 1. First index: computes vectors for all chunks.
	st1, err := worker.IndexNow(ctx, "notes/guide.md")
	if err != nil {
		t.Fatalf("IndexNow 1: %v", err)
	}
	if st1.ChunksCreated < 2 || st1.VectorsComputed < 2 || st1.VectorsReused != 0 {
		t.Fatalf("unexpected initial stats: %+v", st1)
	}
	applyAfter1 := eng.applyCalls.Load()
	embedTextsAfter1 := emb.texts.Load()

	// 2. Re-index unchanged document: 0 embedding calls, 0 DB writes!
	st2, err := worker.IndexNow(ctx, "notes/guide.md")
	if err != nil {
		t.Fatalf("IndexNow 2: %v", err)
	}
	if st2.Changed() || st2.VectorsComputed != 0 || st2.VectorsReused != st1.ChunksTotal {
		t.Fatalf("expected unchanged re-index with full vector reuse, got %+v", st2)
	}
	if eng.applyCalls.Load() != applyAfter1 {
		t.Fatalf("expected 0 DB writes for unchanged doc, got %d new calls", eng.applyCalls.Load()-applyAfter1)
	}
	if emb.texts.Load() != embedTextsAfter1 {
		t.Fatalf("expected 0 embedding calls for unchanged doc")
	}

	// 3. Append a new section at the end: earlier chunks reuse vectors & untouched chunk 0 isn't rewritten!
	section3 := "## Part Three\n\n" + strings.Repeat("Brand new third section text. ", 8)
	if _, err := store.Save("notes/guide.md", docContent+"\n"+section3+"\n", ""); err != nil {
		t.Fatalf("Save: %v", err)
	}
	st3, err := worker.IndexNow(ctx, "notes/guide.md")
	if err != nil {
		t.Fatalf("IndexNow 3: %v", err)
	}
	if st3.ChunksCreated == 0 || st3.ChunksDeleted != 0 {
		t.Fatalf("expected appended chunks only, got %+v", st3)
	}
	if st3.VectorsReused != st1.ChunksTotal {
		t.Fatalf("expected all %d previous chunks to reuse vectors, got %d", st1.ChunksTotal, st3.VectorsReused)
	}
	if st3.VectorsComputed != st3.ChunksCreated {
		t.Fatalf("expected embeddings computed only for %d new chunks, got %d", st3.ChunksCreated, st3.VectorsComputed)
	}

	// 4. Cross-document vector reuse: identical doc content under another path with same title reuses vectors from DB!
	if _, err := store.Create("notes/guide_copy.md", docContent); err != nil {
		t.Fatalf("Create copy: %v", err)
	}
	stCopy, err := worker.IndexNow(ctx, "notes/guide_copy.md")
	if err != nil {
		t.Fatalf("IndexNow copy: %v", err)
	}
	if stCopy.VectorsComputed != 0 || stCopy.VectorsReused != stCopy.ChunksTotal {
		t.Fatalf("expected full cross-document vector reuse (0 computed), got %+v", stCopy)
	}

	// 5. SyncAll cleans up orphan documents deleted directly on disk.
	if err := store.Delete("notes/guide_copy.md"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	syncStats, err := worker.SyncAll(ctx)
	if err != nil {
		t.Fatalf("SyncAll: %v", err)
	}
	if syncStats.TotalDocs != 1 || syncStats.UnchangedDocs != 1 || syncStats.DeletedDocs != 1 || syncStats.VectorsComputed != 0 {
		t.Fatalf("unexpected SyncAll stats: %+v", syncStats)
	}
}
