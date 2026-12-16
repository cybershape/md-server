package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"md-server/internal/index"
	"md-server/internal/rerank"
)

func TestSearchDiagnosticsAndOverrides(t *testing.T) {
	eng := &stubEngine{hits: recallHits()}
	rr := &stubReranker{enabled: true, results: []rerank.Result{{Index: 1, Score: 0.4}, {Index: 0, Score: 0.2}}}
	svc := newTestService(t, eng, rr, 30, 0.5)
	req := index.SearchRequest{Query: "q", Mode: index.SearchModeFTS, Explain: true}
	search := func() *SearchResponse {
		t.Helper()
		resp, err := svc.Search(t.Context(), req)
		if err != nil || resp.Hits == nil {
			t.Fatalf("search = %+v, %v", resp, err)
		}
		return resp
	}
	resp := search()
	d := resp.Diagnostics
	if d == nil || d.EmptyReason != "below_min_score" || d.Recalled != 3 || d.RerankReturned != 2 || d.FilteredByScore != 2 || d.BestScore == nil || *d.BestScore != 0.4 || d.TotalMS < d.RecallMS {
		t.Fatalf("diagnostics = %+v", d)
	}
	req.MinScore = new(0.0)
	if got := search(); len(got.Hits) != 2 || got.Hits[0].Path != "b.md" || got.Diagnostics.EmptyReason != "" {
		t.Fatalf("zero threshold: %+v", got)
	}
	rr.results = nil
	if got := search(); got.Diagnostics.EmptyReason != "reranker_empty" {
		t.Fatalf("empty reranker: %+v", got.Diagnostics)
	}
	req.MinScore = new(1.0)
	rr.err = errors.New("unavailable")
	if got := search(); got.Reranked || len(got.Hits) != 3 || got.Diagnostics.FilteredByScore != 0 || got.Notice == "" {
		t.Fatalf("fallback: %+v", got)
	}
	req.Rerank = new(false)
	req.Explain = false
	if got := search(); got.Reranked || rr.callCount != 4 || got.Diagnostics != nil || len(got.Hits) != 3 {
		t.Fatalf("disabled: %+v", got)
	}
	eng.hits = nil
	req.Explain = true
	if got := search(); got.Diagnostics.EmptyReason != "no_candidates" {
		t.Fatalf("no candidates: %+v", got.Diagnostics)
	}
}

func TestSearchGroupAfterRanking(t *testing.T) {
	eng := &stubEngine{hits: []index.SearchHit{
		{DocPath: "a.md", Content: "alpha"},
		{DocPath: "a.md", Content: "Document: 中文\nSection: 第一章\n\n这是需要保留关键词的句子"},
		{DocPath: "b.md", Content: "beta"},
	}}
	rr := &stubReranker{enabled: true, results: []rerank.Result{{Index: 1, Score: 0.9}, {Index: 0, Score: 0.8}, {Index: 2, Score: 0.7}}}
	svc := newTestService(t, eng, rr, 30, 0)
	req := index.SearchRequest{Query: "关键词", TopK: 2, GroupBy: "document", Output: "snippet", SnippetChars: 5}
	resp, err := svc.Search(t.Context(), req)
	if err != nil || len(resp.Hits) != 2 || resp.Hits[1].Path != "b.md" {
		t.Fatalf("grouped: %+v, %v", resp, err)
	}
	h := resp.Hits[0]
	if h.Path != h.DocPath || h.Title != "中文" || !strings.Contains(h.Content, req.Query) || utf8.RuneCountInString(h.Content) != 5 {
		t.Fatalf("snippet: %+v", h)
	}
	req.GroupBy, req.Output = "", "paths"
	resp, err = svc.Search(t.Context(), req)
	if err != nil || len(resp.Hits) != 2 || resp.Hits[0].Content != "" || resp.Hits[1].Path != "b.md" {
		t.Fatalf("paths: %+v, %v", resp, err)
	}
}

func TestExactSearchUsesSourceLines(t *testing.T) {
	rr := &stubReranker{enabled: true}
	svc := newTestService(t, nil, rr, 30, 0.9)
	for _, p := range []string{"foo/a.md", "foo/b.md", "foobar/c.md"} {
		if _, err := svc.CreateDoc(p, "# 标题\r\nTIB-7.2\r\ntib-7.2\r\nTIB-702\r\n末行 TIB-7.2"); err != nil {
			t.Fatal(err)
		}
	}
	req := index.SearchRequest{Query: "TIB-7.2", PathPrefix: "foo", Mode: index.SearchModeExact}
	resp, err := svc.Search(t.Context(), req)
	if err != nil || len(resp.Hits) != 4 || rr.callCount != 0 || resp.Hits[0].Title != "标题" || resp.Hits[0].Content != req.Query || resp.Hits[0].StartLine != 2 || resp.Hits[1].EndLine != 5 {
		t.Fatalf("exact: %+v, %v", resp, err)
	}
	req.MaxChunksPerDoc, req.TopK = 1, 2
	resp, err = svc.Search(t.Context(), req)
	if err != nil || len(resp.Hits) != 2 || resp.Hits[1].Path != "foo/b.md" {
		t.Fatalf("per document: %+v, %v", resp, err)
	}
	req.PathPrefix = "foo/a.md"
	resp, err = svc.Search(t.Context(), req)
	if err != nil || len(resp.Hits) != 1 || resp.Hits[0].Path != req.PathPrefix {
		t.Fatalf("single file: %+v, %v", resp, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = svc.Search(ctx, req); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}
}

func TestInvalidSearchOptions(t *testing.T) {
	svc := newTestService(t, nil, nil, 0, 0)
	for _, req := range []index.SearchRequest{
		{PathPrefix: "../escape"}, {MinScore: new(1.1)}, {Mode: "invalid"},
		{Mode: index.SearchModeExact, Rerank: new(true)}, {GroupBy: "invalid"},
		{Output: "invalid"}, {MaxChunksPerDoc: -1}, {SnippetChars: -1},
	} {
		req.Query = "q"
		if _, err := svc.Search(t.Context(), req); !errors.Is(err, ErrInvalidSearch) {
			t.Fatalf("request %+v: %v", req, err)
		}
	}
}
