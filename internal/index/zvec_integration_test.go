//go:build integration

package index

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"md-server/internal/storage"
)

type deterministicEmbedder struct {
	calls atomic.Int64
}

func (e *deterministicEmbedder) Enabled() bool  { return true }
func (e *deterministicEmbedder) Dimension() int { return 4 }

func (e *deterministicEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	e.calls.Add(int64(len(texts)))
	out := make([][]float32, len(texts))
	for i, text := range texts {
		if strings.Contains(text, "知识库") || strings.Contains(text, "向量") {
			out[i] = []float32{0.9, 0.1, 0.0, 0.0}
		} else {
			out[i] = []float32{0.0, 0.1, 0.9, 0.0}
		}
	}
	return out, nil
}

func openTestZvec(t *testing.T) *ZvecEngine {
	t.Helper()
	libName := "libzvec_c_api.so"
	if runtime.GOOS == "darwin" {
		libName = "libzvec_c_api.dylib"
	}
	eng, err := OpenZvec(ZvecOptions{
		IndexDir:    filepath.Join(t.TempDir(), "zvec"),
		LibraryPath: filepath.Join("..", "..", "lib", runtime.GOOS+"_"+runtime.GOARCH, libName),
		Tokenizer:   "jieba",
		VectorDim:   4,
	})
	if err != nil {
		t.Fatalf("OpenZvec: %v", err)
	}
	t.Cleanup(func() { eng.Close() })
	return eng
}

func TestZvecEngineIntegration(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := storage.New(filepath.Join(tmpDir, "docs"))
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}

	eng := openTestZvec(t)
	ctx := context.Background()
	emb := &deterministicEmbedder{}
	worker := NewWorker(store, eng, emb, 260, 1, 10*time.Millisecond, 2, nil)

	doc1 := strings.Join([]string{
		"# 系统架构",
		"",
		"基于 zvec 构建本地 Markdown 知识库，支持全文检索和向量搜索。",
		"",
		"## 性能指标",
		"",
		"| 指标 | 数值 |",
		"| --- | --- |",
		"| 延迟 | 2ms |",
		"| 吞吐 | 5000 QPS |",
	}, "\n")

	if _, err := store.Create("notes/arch.md", doc1); err != nil {
		t.Fatalf("Create doc1: %v", err)
	}

	// 1. Initial index via Worker
	st1, err := worker.IndexNow(ctx, "notes/arch.md")
	if err != nil {
		t.Fatalf("IndexNow initial: %v", err)
	}
	if st1.ChunksCreated == 0 || st1.VectorsComputed == 0 {
		t.Fatalf("unexpected initial index stats: %+v", st1)
	}

	// 2. Verify scalar-only ListDocChunks with vectors & valid linked chain
	chunks, err := eng.ListDocChunks(ctx, "notes/arch.md", true)
	if err != nil {
		t.Fatalf("ListDocChunks: %v", err)
	}
	sorted, ok := SortChunkChain(chunks)
	if !ok || len(sorted) != st1.ChunksTotal {
		t.Fatalf("expected valid sorted chain of %d chunks, ok=%v len=%d", st1.ChunksTotal, ok, len(sorted))
	}
	if len(sorted[0].Vector) != 4 {
		t.Fatalf("expected stored 4D vector, got len=%d", len(sorted[0].Vector))
	}

	// 3. Re-index unchanged doc -> 0 DB writes, 0 new embeddings
	callsBefore := emb.calls.Load()
	st2, err := worker.IndexNow(ctx, "notes/arch.md")
	if err != nil {
		t.Fatalf("IndexNow unchanged: %v", err)
	}
	if st2.Changed() || st2.VectorsComputed != 0 || emb.calls.Load() != callsBefore {
		t.Fatalf("expected no-op reindex, got stats=%+v", st2)
	}

	// 4. Append new section -> old chunks reuse vectors in real Zvec, only new chunk embedded
	doc1Updated := doc1 + "\n\n## 部署手册\n\n" + strings.Repeat("本机运行服务并定期备份数据目录。", 8) + "\n"
	if _, err := store.Save("notes/arch.md", doc1Updated, ""); err != nil {
		t.Fatalf("Save updated doc1: %v", err)
	}
	st3, err := worker.IndexNow(ctx, "notes/arch.md")
	if err != nil {
		t.Fatalf("IndexNow updated: %v", err)
	}
	if st3.VectorsReused != st1.ChunksTotal || st3.ChunksCreated == 0 {
		t.Fatalf("expected incremental update reusing %d vectors, got %+v", st1.ChunksTotal, st3)
	}

	// 5. Cross-document vector reuse via LoadVectorsByTextHashes in real Zvec
	if _, err := store.Create("notes/arch_copy.md", doc1); err != nil {
		t.Fatalf("Create copy: %v", err)
	}
	stCopy, err := worker.IndexNow(ctx, "notes/arch_copy.md")
	if err != nil {
		t.Fatalf("IndexNow copy: %v", err)
	}
	if stCopy.VectorsComputed != 0 || stCopy.VectorsReused != stCopy.ChunksTotal {
		t.Fatalf("expected cross-doc vector reuse in Zvec, got %+v", stCopy)
	}

	// 6. Verify FTS (jieba), Vector, and Hybrid (RRF) search on real Zvec
	ftsHits, err := eng.Search(ctx, SearchRequest{Query: "知识库", Mode: SearchModeFTS, TopK: 5}, nil)
	if err != nil || len(ftsHits) == 0 {
		t.Fatalf("FTS Search failed: err=%v hits=%+v", err, ftsHits)
	}
	vecHits, err := eng.Search(ctx, SearchRequest{Query: "semantic", Mode: SearchModeVector, TopK: 5}, []float32{0.85, 0.15, 0.0, 0.0})
	if err != nil || len(vecHits) == 0 {
		t.Fatalf("Vector Search failed: err=%v hits=%+v", err, vecHits)
	}
	hybridHits, err := eng.Search(ctx, SearchRequest{Query: "向量搜索", Mode: SearchModeHybrid, TopK: 5}, []float32{0.9, 0.1, 0.0, 0.0})
	if err != nil || len(hybridHits) == 0 {
		t.Fatalf("Hybrid Search failed: err=%v hits=%+v", err, hybridHits)
	}

	// 7. Delete copy on disk and run SyncAll -> verifies DocIterator orphan cleanup in real Zvec
	if err := store.Delete("notes/arch_copy.md"); err != nil {
		t.Fatalf("Delete copy: %v", err)
	}
	syncStats, err := worker.SyncAll(ctx)
	if err != nil {
		t.Fatalf("SyncAll: %v", err)
	}
	if syncStats.TotalDocs != 1 || syncStats.UnchangedDocs != 1 || syncStats.DeletedDocs != 1 {
		t.Fatalf("unexpected SyncAll stats: %+v", syncStats)
	}
	paths, err := eng.ListIndexedDocPaths(ctx)
	if err != nil {
		t.Fatalf("ListIndexedDocPaths: %v", err)
	}
	if len(paths) != 1 || paths[0] != "notes/arch.md" {
		t.Fatalf("expected only notes/arch.md indexed after orphan cleanup, got %v", paths)
	}
}

func TestZvecSearchPathPrefix(t *testing.T) {
	eng := openTestZvec(t)
	ctx := context.Background()
	queryVector := []float32{1, 0, 0, 0}
	const target = "projects/foo/notes/target.md"
	const special = `projects/it's_100%/owner's.md`
	var chunks []IndexedChunk
	add := func(path, content string, vector []float32) {
		id := fmt.Sprint(len(chunks))
		chunks = append(chunks, IndexedChunk{ChunkID: id, TextHash: id, DocPath: path, Content: content, Vector: vector})
	}
	for i := range 96 {
		add(fmt.Sprintf("projects/foobar/%d.md", i), "needle needle needle", queryVector)
	}
	add(target+".copy.md", "needle needle", []float32{1, 0.5, 0, 0})
	add(target, "needle with extra words", []float32{1, 1, 0, 0})
	add("projects/it's_100more/other.md", "needle needle", queryVector)
	add(special, "needle with extra words", []float32{1, 1, 0, 0})
	if err := eng.ApplyChunkDiff(ctx, nil, chunks); err != nil {
		t.Fatal(err)
	}
	if err := eng.collection.Optimize(); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Search(ctx, SearchRequest{Mode: SearchModeFTS, Query: "needle", PathPrefix: "projects/foo\x00"}, nil); err == nil {
		t.Fatal("expected error for NUL in path prefix")
	}

	for _, mode := range []SearchMode{SearchModeFTS, SearchModeVector, SearchModeHybrid} {
		t.Run(string(mode), func(t *testing.T) {
			for _, tc := range []struct {
				prefix string
				want   string
			}{
				{"projects/foo", target + ".copy.md"},
				{`\projects\foo\`, target + ".copy.md"},
				{target, target},
				{"projects/it's_100%", special},
				{special, special},
				{"projects/missing", ""},
				{"missing' OR doc_path = 'projects/foobar/1.md", ""},
			} {
				req := SearchRequest{Query: "needle", Mode: mode, TopK: 1, PathPrefix: tc.prefix}
				hits, err := eng.Search(ctx, req, queryVector)
				if err != nil {
					t.Errorf("prefix %q: %v", tc.prefix, err)
					continue
				}
				if tc.want == "" && len(hits) == 0 {
					continue
				}
				if len(hits) != 1 || hits[0].DocPath != tc.want {
					t.Errorf("prefix %q: want %q, got %+v", tc.prefix, tc.want, hits)
				}
			}
		})
	}
}
