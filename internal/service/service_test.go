package service

import (
	"context"
	"errors"
	"testing"

	"md-server/internal/embedding"
	"md-server/internal/index"
	"md-server/internal/rerank"
	"md-server/internal/storage"
)

// stubEngine returns a fixed hit list and records the TopK it was asked for.
type stubEngine struct {
	hits     []index.SearchHit
	lastTopK int
}

func (e *stubEngine) ListDocChunks(_ context.Context, _ string, _ bool) ([]index.IndexedChunk, error) {
	return nil, nil
}

func (e *stubEngine) LoadVectorsByTextHashes(_ context.Context, _ []string) (map[string][]float32, error) {
	return nil, nil
}

func (e *stubEngine) ApplyChunkDiff(_ context.Context, _ []string, _ []index.IndexedChunk) error {
	return nil
}

func (e *stubEngine) ListIndexedDocPaths(_ context.Context) ([]string, error) {
	return nil, nil
}

func (e *stubEngine) DeleteDocument(_ context.Context, _ string) error { return nil }

func (e *stubEngine) Search(_ context.Context, req index.SearchRequest, _ []float32) ([]index.SearchHit, error) {
	e.lastTopK = req.TopK
	return e.hits, nil
}

func (e *stubEngine) Close() error { return nil }

// stubReranker returns canned scores and records the documents it received.
type stubReranker struct {
	results   []rerank.Result
	err       error
	enabled   bool
	lastQuery string
	lastDocs  []string
	callCount int
}

func (r *stubReranker) Rerank(_ context.Context, query string, documents []string) ([]rerank.Result, error) {
	r.callCount++
	r.lastQuery = query
	r.lastDocs = documents
	if r.err != nil {
		return nil, r.err
	}
	return r.results, nil
}

func (r *stubReranker) Enabled() bool { return r.enabled }
func (r *stubReranker) Model() string { return "stub" }

func newTestService(t *testing.T, eng index.Engine, reranker rerank.Reranker, topK int, minScore float64) *Service {
	t.Helper()
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	return NewWithRerank(store, eng, embedding.NewNoop(4), nil, reranker, topK, minScore)
}

func recallHits() []index.SearchHit {
	return []index.SearchHit{
		{ChunkID: "c1", DocPath: "a.md", Content: "alpha", Score: 0.03},
		{ChunkID: "c2", DocPath: "b.md", Content: "beta", Score: 0.02},
		{ChunkID: "c3", DocPath: "c.md", Content: "gamma", Score: 0.01},
	}
}

func TestSearchReranksAndReorders(t *testing.T) {
	eng := &stubEngine{hits: recallHits()}
	rr := &stubReranker{
		enabled: true,
		results: []rerank.Result{
			{Index: 2, Score: 0.95},
			{Index: 0, Score: 0.60},
			{Index: 1, Score: 0.10},
		},
	}
	svc := newTestService(t, eng, rr, 30, 0)

	resp, err := svc.Search(context.Background(), index.SearchRequest{Query: "q", Mode: index.SearchModeFTS, TopK: 3})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if !resp.Reranked {
		t.Error("Reranked should be true when the reranker ran")
	}
	if len(resp.Hits) != 3 {
		t.Fatalf("got %d hits, want 3", len(resp.Hits))
	}
	wantOrder := []string{"c3", "c1", "c2"}
	for i, want := range wantOrder {
		if resp.Hits[i].ChunkID != want {
			t.Fatalf("hit %d = %q, want %q (full order %+v)", i, resp.Hits[i].ChunkID, want, resp.Hits)
		}
	}
	// Scores must be replaced by the rerank relevance scores.
	if resp.Hits[0].Score != 0.95 || resp.Hits[1].Score != 0.60 {
		t.Fatalf("scores not replaced by rerank scores: %+v", resp.Hits)
	}
	if rr.lastQuery != "q" {
		t.Errorf("rerank query = %q", rr.lastQuery)
	}
	wantDocs := []string{"alpha", "beta", "gamma"}
	if len(rr.lastDocs) != len(wantDocs) {
		t.Fatalf("rerank received %d documents, want %d", len(rr.lastDocs), len(wantDocs))
	}
	for i, want := range wantDocs {
		if rr.lastDocs[i] != want {
			t.Errorf("document %d = %q, want %q", i, rr.lastDocs[i], want)
		}
	}
}

func TestSearchRecallsMoreCandidatesForRerank(t *testing.T) {
	eng := &stubEngine{hits: recallHits()}
	rr := &stubReranker{
		enabled: true,
		results: []rerank.Result{{Index: 0, Score: 0.9}},
	}
	svc := newTestService(t, eng, rr, 30, 0)

	if _, err := svc.Search(context.Background(), index.SearchRequest{Query: "q", Mode: index.SearchModeFTS, TopK: 3}); err != nil {
		t.Fatalf("Search: %v", err)
	}
	if eng.lastTopK != 30 {
		t.Fatalf("engine recalled TopK=%d, want 30 (rerank candidate pool)", eng.lastTopK)
	}
}

func TestSearchTruncatesToRequestedTopK(t *testing.T) {
	eng := &stubEngine{hits: recallHits()}
	rr := &stubReranker{
		enabled: true,
		results: []rerank.Result{
			{Index: 2, Score: 0.9},
			{Index: 1, Score: 0.8},
			{Index: 0, Score: 0.7},
		},
	}
	svc := newTestService(t, eng, rr, 30, 0)

	resp, err := svc.Search(context.Background(), index.SearchRequest{Query: "q", Mode: index.SearchModeFTS, TopK: 2})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(resp.Hits) != 2 {
		t.Fatalf("got %d hits, want 2 (caller TopK)", len(resp.Hits))
	}
	if resp.Hits[0].ChunkID != "c3" || resp.Hits[1].ChunkID != "c2" {
		t.Fatalf("unexpected truncation order: %+v", resp.Hits)
	}
}

func TestSearchFiltersBelowThreshold(t *testing.T) {
	eng := &stubEngine{hits: recallHits()}
	rr := &stubReranker{
		enabled: true,
		results: []rerank.Result{
			{Index: 0, Score: 0.90},
			{Index: 1, Score: 0.50},
			{Index: 2, Score: 0.20},
		},
	}
	svc := newTestService(t, eng, rr, 30, 0.6)

	resp, err := svc.Search(context.Background(), index.SearchRequest{Query: "q", Mode: index.SearchModeFTS, TopK: 10})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(resp.Hits) != 1 {
		t.Fatalf("got %d hits, want 1 after threshold filtering: %+v", len(resp.Hits), resp.Hits)
	}
	if resp.Hits[0].ChunkID != "c1" {
		t.Fatalf("surviving hit = %q, want c1", resp.Hits[0].ChunkID)
	}
}

func TestSearchThresholdZeroKeepsAll(t *testing.T) {
	eng := &stubEngine{hits: recallHits()}
	rr := &stubReranker{
		enabled: true,
		results: []rerank.Result{
			{Index: 0, Score: 0.9},
			{Index: 1, Score: 0.0},
			{Index: 2, Score: 0.0},
		},
	}
	svc := newTestService(t, eng, rr, 30, 0)

	resp, err := svc.Search(context.Background(), index.SearchRequest{Query: "q", Mode: index.SearchModeFTS, TopK: 10})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(resp.Hits) != 3 {
		t.Fatalf("threshold 0 must keep all hits, got %d", len(resp.Hits))
	}
}

func TestSearchAllFilteredOutReturnsEmpty(t *testing.T) {
	eng := &stubEngine{hits: recallHits()}
	rr := &stubReranker{
		enabled: true,
		results: []rerank.Result{
			{Index: 0, Score: 0.10},
			{Index: 1, Score: 0.05},
		},
	}
	svc := newTestService(t, eng, rr, 30, 0.9)

	resp, err := svc.Search(context.Background(), index.SearchRequest{Query: "q", Mode: index.SearchModeFTS, TopK: 10})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(resp.Hits) != 0 {
		t.Fatalf("expected all hits filtered out, got %+v", resp.Hits)
	}
	if !resp.Reranked {
		t.Error("Reranked should stay true even when everything is filtered")
	}
}

func TestSearchFallsBackWhenRerankFails(t *testing.T) {
	eng := &stubEngine{hits: recallHits()}
	rr := &stubReranker{enabled: true, err: errors.New("rerank timeout")}
	svc := newTestService(t, eng, rr, 30, 0.6)

	resp, err := svc.Search(context.Background(), index.SearchRequest{Query: "q", Mode: index.SearchModeFTS, TopK: 3})
	if err != nil {
		t.Fatalf("Search must not fail when rerank fails: %v", err)
	}
	if resp.Reranked {
		t.Error("Reranked must be false when the reranker failed")
	}
	if len(resp.Hits) != 3 {
		t.Fatalf("fallback should return the raw recall hits, got %d", len(resp.Hits))
	}
	// Original recall order and scores must be preserved.
	if resp.Hits[0].ChunkID != "c1" || resp.Hits[0].Score != 0.03 {
		t.Fatalf("fallback did not preserve recall order/scores: %+v", resp.Hits)
	}
	if resp.Notice == "" {
		t.Error("a notice should explain the rerank failure")
	}
}

func TestSearchFallbackTruncatesToTopK(t *testing.T) {
	eng := &stubEngine{hits: recallHits()}
	rr := &stubReranker{enabled: true, err: errors.New("boom")}
	svc := newTestService(t, eng, rr, 30, 0)

	resp, err := svc.Search(context.Background(), index.SearchRequest{Query: "q", Mode: index.SearchModeFTS, TopK: 2})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(resp.Hits) != 2 {
		t.Fatalf("fallback should still respect TopK, got %d hits", len(resp.Hits))
	}
}

func TestSearchSkipsRerankWhenDisabled(t *testing.T) {
	eng := &stubEngine{hits: recallHits()}
	rr := &stubReranker{enabled: false, results: []rerank.Result{{Index: 2, Score: 0.9}}}
	svc := newTestService(t, eng, rr, 30, 0.5)

	resp, err := svc.Search(context.Background(), index.SearchRequest{Query: "q", Mode: index.SearchModeFTS, TopK: 3})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if rr.callCount != 0 {
		t.Errorf("disabled reranker must not be called, got %d calls", rr.callCount)
	}
	if resp.Reranked {
		t.Error("Reranked must be false when reranking is disabled")
	}
	if len(resp.Hits) != 3 {
		t.Fatalf("got %d hits, want 3", len(resp.Hits))
	}
	// Without reranking the original recall scores must survive untouched.
	if resp.Hits[0].Score != 0.03 {
		t.Fatalf("recall score changed without rerank: %+v", resp.Hits[0])
	}
	if eng.lastTopK != 3 {
		t.Fatalf("engine recalled TopK=%d, want 3 (no rerank expansion)", eng.lastTopK)
	}
}

func TestSearchSkipsRerankWithNoopReranker(t *testing.T) {
	eng := &stubEngine{hits: recallHits()}
	svc := newTestService(t, eng, rerank.NewNoop(), 30, 0.5)

	resp, err := svc.Search(context.Background(), index.SearchRequest{Query: "q", Mode: index.SearchModeFTS, TopK: 3})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if resp.Reranked {
		t.Error("Reranked must be false with a Noop reranker")
	}
	if len(resp.Hits) != 3 {
		t.Fatalf("got %d hits, want 3", len(resp.Hits))
	}
}

func TestSearchSkipsRerankWhenNoHits(t *testing.T) {
	eng := &stubEngine{hits: nil}
	rr := &stubReranker{enabled: true, results: []rerank.Result{{Index: 0, Score: 0.9}}}
	svc := newTestService(t, eng, rr, 30, 0)

	resp, err := svc.Search(context.Background(), index.SearchRequest{Query: "q", Mode: index.SearchModeFTS, TopK: 5})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if rr.callCount != 0 {
		t.Errorf("reranker must not be called with zero candidates, got %d calls", rr.callCount)
	}
	if resp.Hits == nil {
		t.Error("Hits should be an empty slice, not nil")
	}
}

func TestSearchRerankOutOfRangeIndexFallsBack(t *testing.T) {
	eng := &stubEngine{hits: recallHits()}
	rr := &stubReranker{enabled: true, results: []rerank.Result{{Index: 99, Score: 0.9}}}
	svc := newTestService(t, eng, rr, 30, 0)

	resp, err := svc.Search(context.Background(), index.SearchRequest{Query: "q", Mode: index.SearchModeFTS, TopK: 3})
	if err != nil {
		t.Fatalf("Search must degrade rather than fail on a bad rerank index: %v", err)
	}
	if resp.Reranked {
		t.Error("Reranked must be false when the rerank result was unusable")
	}
	if len(resp.Hits) != 3 {
		t.Fatalf("expected raw recall hits, got %d", len(resp.Hits))
	}
	if resp.Notice == "" {
		t.Error("a notice should explain the rerank failure")
	}
}

func TestSearchRerankPreservesChunkMetadata(t *testing.T) {
	eng := &stubEngine{hits: []index.SearchHit{
		{ChunkID: "c1", DocPath: "notes/a.md", Heading: "Sec > Sub", Content: "alpha", StartLine: 10, EndLine: 20, Score: 0.03},
	}}
	rr := &stubReranker{enabled: true, results: []rerank.Result{{Index: 0, Score: 0.77}}}
	svc := newTestService(t, eng, rr, 30, 0)

	resp, err := svc.Search(context.Background(), index.SearchRequest{Query: "q", Mode: index.SearchModeFTS, TopK: 1})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(resp.Hits) != 1 {
		t.Fatalf("got %d hits, want 1", len(resp.Hits))
	}
	got := resp.Hits[0]
	if got.DocPath != "notes/a.md" || got.Heading != "Sec > Sub" || got.StartLine != 10 || got.EndLine != 20 || got.Content != "alpha" {
		t.Fatalf("rerank must only replace Score, got %+v", got)
	}
	if got.Score != 0.77 {
		t.Fatalf("Score = %v, want 0.77", got.Score)
	}
}

func TestAppendNotice(t *testing.T) {
	cases := []struct{ existing, addition, want string }{
		{"", "rerank failed", "rerank failed"},
		{"embedding disabled", "rerank failed", "embedding disabled; rerank failed"},
	}
	for _, tc := range cases {
		if got := appendNotice(tc.existing, tc.addition); got != tc.want {
			t.Errorf("appendNotice(%q, %q) = %q, want %q", tc.existing, tc.addition, got, tc.want)
		}
	}
}
