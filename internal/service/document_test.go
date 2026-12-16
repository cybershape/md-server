package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"md-server/internal/index"
	"md-server/internal/storage"
)

func TestReadDocument(t *testing.T) {
	svc := newTestService(t, nil, nil, 0, 0)
	const section = "## 章节\r\n\r\n### 子节\r\n正文  \r\n"
	const full = "# 文档\r\n" + section + "## 尾声\r\n"
	doc, err := svc.CreateDoc("a.md", full)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		opts       ReadOptions
		start, end int
		content    string
	}{
		{ReadOptions{}, 1, 6, full},
		{ReadOptions{Limit: 1}, 1, 1, "# 文档\r\n"},
		{ReadOptions{Offset: 3, Limit: 2}, 3, 4, "\r\n### 子节\r\n"},
		{ReadOptions{Offset: 6}, 6, 6, "## 尾声\r\n"},
		{ReadOptions{Offset: 5, Limit: math.MaxInt}, 5, 6, "正文  \r\n## 尾声\r\n"},
		{ReadOptions{Tail: 1}, 6, 6, "## 尾声\r\n"},
		{ReadOptions{Tail: math.MaxInt}, 1, 6, full},
		{ReadOptions{Heading: "章节"}, 2, 5, section},
		{ReadOptions{Heading: "子节", IncludeOutline: true}, 4, 5, "### 子节\r\n正文  \r\n"},
	} {
		got, err := svc.ReadDocument(doc.Path, tc.opts)
		if err != nil {
			t.Fatal(err)
		}
		want := *doc
		want.Content = tc.content
		if got.Document != want || got.TotalLines != 6 || got.StartLine != tc.start || got.EndLine != tc.end {
			t.Errorf("ReadDocument(%+v) = %+v", tc.opts, got)
		}
		if tc.opts.IncludeOutline {
			if len(got.Outline) != 4 || got.Outline[3].Title != "尾声" {
				t.Errorf("expected full outline, got %+v", got.Outline)
			}
		} else if got.Outline != nil {
			t.Errorf("unexpected outline: %+v", got.Outline)
		}
	}
}

func TestReadDocumentEmptyJSON(t *testing.T) {
	svc := newTestService(t, nil, nil, 0, 0)
	doc, err := svc.CreateDoc("empty.md", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, include := range []bool{false, true} {
		got, err := svc.ReadDocument(doc.Path, ReadOptions{IncludeOutline: include})
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"path", "title", "size", "updated_at", "content", "hash"} {
			if _, ok := fields[key]; !ok {
				t.Errorf("missing %s in %s", key, data)
			}
		}
		for _, key := range []string{"total_lines", "start_line", "end_line"} {
			if string(fields[key]) != "0" {
				t.Errorf("expected %s to be 0 in %s", key, data)
			}
		}
		if outline, ok := fields["outline"]; ok != include || (include && string(outline) != "[]") {
			t.Errorf("unexpected outline for include=%v: %s", include, data)
		}
	}
}

func TestReadDocumentInvalidRanges(t *testing.T) {
	svc := newTestService(t, nil, nil, 0, 0)
	doc, err := svc.CreateDoc("a.md", "# A\n## A\n~~~\n# B\n~~~\n# C")
	if err != nil {
		t.Fatal(err)
	}
	for _, opts := range []ReadOptions{
		{Offset: -1}, {Limit: -1}, {Tail: -1}, {Offset: 7},
		{Tail: 1, Offset: 1}, {Tail: 1, Limit: 2},
		{Heading: "C", Tail: 1}, {Heading: "C", Offset: 2}, {Heading: "C", Limit: 1},
		{Heading: "A"}, {Heading: "B"},
	} {
		if _, err := svc.ReadDocument(doc.Path, opts); err == nil {
			t.Errorf("expected error for %+v", opts)
		}
	}
}

func TestAppendDocument(t *testing.T) {
	const section = "# A\nbody\n## 子节\n```md\n# A\n```\n"
	for _, tc := range []struct {
		original, content, heading, position, want string
	}{
		{"", "first", "", "", "first"},
		{"a", "b", "", "", "a\nb"},
		{"a", "\r\nb", "", "end", "a\r\nb"},
		{"a\n", "b\n", "", "end", "a\nb\n"},
		{"a", "b", "", "start", "b\na"},
		{"# A", "first", "A", "start", "# A\nfirst"},
		{"# A\r\nbody\r\n# B", "first", "A", "start", "# A\r\nfirst\r\nbody\r\n# B"},
		{"# A\n# B", "first\n", "A", "end", "# A\nfirst\n# B"},
		{section + "# B", "last", "A", "", section + "last\n# B"},
		{section, "last", "子节", "end", section + "last"},
	} {
		svc := newTestService(t, nil, nil, 0, 0)
		doc, err := svc.CreateDoc("a.md", tc.original)
		if err != nil {
			t.Fatal(err)
		}
		got, err := svc.AppendDocument(doc.Path, tc.content, tc.heading, tc.position, doc.Hash)
		if err != nil || got.Content != tc.want || got.Hash == doc.Hash {
			t.Fatalf("AppendDocument(%+v) = %+v, %v", tc, got, err)
		}
		if stored, err := svc.ReadDoc(doc.Path); err != nil || *got != *stored {
			t.Fatalf("on disk: %+v, %v", stored, err)
		}
	}
}

func TestAppendDocumentFailure(t *testing.T) {
	svc := newTestService(t, nil, nil, 0, 0)
	doc, err := svc.CreateDoc("a.md", "# A\n# A\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ content, heading, position string }{
		{"", "", ""}, {"x", "", "middle"}, {"x", "A", ""}, {"x", "B", ""},
	} {
		if _, err := svc.AppendDocument(doc.Path, tc.content, tc.heading, tc.position, ""); err == nil {
			t.Errorf("expected error for %+v", tc)
		}
	}
	if _, err := svc.AppendDocument(doc.Path, "x", "A", "", "stale"); !errors.Is(err, storage.ErrConflict) {
		t.Errorf("expected conflict, got %v", err)
	}
	if got, err := svc.ReadDoc(doc.Path); err != nil || *got != *doc {
		t.Fatalf("document changed: %+v, %v", got, err)
	}
}

type appendEngine struct {
	stubEngine
	applied chan []index.IndexedChunk
}

func (e *appendEngine) ApplyChunkDiff(_ context.Context, _ []string, chunks []index.IndexedChunk) error {
	e.applied <- chunks
	return nil
}

func TestAppendDocumentEnqueuesIndex(t *testing.T) {
	eng := &appendEngine{applied: make(chan []index.IndexedChunk, 1)}
	svc := newTestService(t, eng, nil, 0, 0)
	doc, err := svc.CreateDoc("a.md", "# A")
	if err != nil {
		t.Fatal(err)
	}
	svc.worker = index.NewWorker(svc.store, eng, svc.embedder, 1000, 0, 0, 1, nil)
	svc.worker.Start(t.Context())
	defer svc.worker.Close()
	if _, err := svc.AppendDocument(doc.Path, "added", "A", "", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case chunks := <-eng.applied:
		if len(chunks) != 1 || chunks[0].DocPath != doc.Path || !strings.Contains(chunks[0].Content, "added") {
			t.Fatalf("unexpected indexed chunks: %+v", chunks)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no index update")
	}
}
