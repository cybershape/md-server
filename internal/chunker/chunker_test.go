package chunker

import (
	"strings"
	"testing"
)

func TestSplitHeadingBacktrackAndSmallSectionMerge(t *testing.T) {
	md := strings.Join([]string{
		"# Architecture",
		"Overview paragraph describing the system.",
		"## Storage",
		"Short storage note.",
		"## Indexing",
		strings.Repeat("Detailed indexing explanation sentence. ", 12),
	}, "\n\n")

	chunks := Split("docs/arch.md", "Architecture", md, 260, 1)
	if len(chunks) < 2 {
		t.Fatalf("expected at least 2 chunks, got %d: %+v", len(chunks), chunks)
	}

	// First chunk should merge # Architecture + ## Storage cleanly without breaking before ## Storage,
	// and backtrack cleanly right before ## Indexing.
	if !strings.Contains(chunks[0].Content, "## Storage") {
		t.Fatalf("expected small ## Storage section merged into chunk 0, got:\n%s", chunks[0].Content)
	}
	if strings.Contains(chunks[0].Content, "## Indexing") {
		t.Fatalf("expected backtrack cut before ## Indexing, got:\n%s", chunks[0].Content)
	}
	if !strings.Contains(chunks[1].Content, "## Indexing") {
		t.Fatalf("expected chunk 1 to start at ## Indexing, got:\n%s", chunks[1].Content)
	}
	if chunks[1].Heading != "Architecture > Indexing" {
		t.Fatalf("unexpected chunk 1 heading: %q", chunks[1].Heading)
	}
	if !strings.Contains(chunks[1].Content, "Document: Architecture\nSection: Architecture > Indexing") {
		t.Fatalf("missing context prefix in chunk 1:\n%s", chunks[1].Content)
	}
	if chunks[0].TextHash == "" || chunks[1].TextHash == "" || chunks[0].TextHash == chunks[1].TextHash {
		t.Fatalf("expected distinct non-empty text hashes")
	}
}

func TestSplitTableKeptWholeAndHeaderRepeatedWhenOversized(t *testing.T) {
	smallTable := strings.Join([]string{
		"# Metrics",
		"",
		"| Name | Value |",
		"| --- | --- |",
		"| QPS | 5000 |",
		"| P99 | 4ms |",
	}, "\n")

	chunks := Split("docs/metrics.md", "Metrics", smallTable, 500, 1)
	if len(chunks) != 1 {
		t.Fatalf("expected small table kept in 1 chunk, got %d", len(chunks))
	}
	if !strings.Contains(chunks[0].Content, "| QPS | 5000 |") || !strings.Contains(chunks[0].Content, "| P99 | 4ms |") {
		t.Fatalf("table content missing:\n%s", chunks[0].Content)
	}

	// Oversized table: every split chunk must repeat header + separator rows.
	var rows []string
	rows = append(rows, "# Big Table", "", "| Key | Description |", "| --- | --- |")
	for i := 0; i < 12; i++ {
		rows = append(rows, "| item_"+strings.Repeat("x", 10)+" | "+strings.Repeat("detail ", 8)+"|")
	}
	bigChunks := Split("docs/table.md", "Big Table", strings.Join(rows, "\n"), 320, 1)
	if len(bigChunks) < 2 {
		t.Fatalf("expected oversized table to split into multiple chunks, got %d", len(bigChunks))
	}
	for i, ch := range bigChunks {
		if strings.Contains(ch.Content, "| item_") {
			if !strings.Contains(ch.Content, "| Key | Description |\n| --- | --- |") {
				t.Errorf("table chunk %d missing repeated header:\n%s", i, ch.Content)
			}
		}
	}
}

func TestSplitCodeBlockPreservesFences(t *testing.T) {
	var codeLines []string
	codeLines = append(codeLines, "# Code", "", "```go")
	codeLines = append(codeLines, "// # not a heading inside code")
	for i := 0; i < 20; i++ {
		codeLines = append(codeLines, `fmt.Println("line of go code number `+strings.Repeat("a", 25)+`")`)
	}
	codeLines = append(codeLines, "```")

	chunks := Split("docs/code.md", "Code", strings.Join(codeLines, "\n"), 300, 1)
	if len(chunks) < 2 {
		t.Fatalf("expected oversized code block to split into multiple chunks, got %d", len(chunks))
	}
	for i, ch := range chunks {
		if strings.Contains(ch.Content, "fmt.Println") {
			if !strings.Contains(ch.Content, "```go\n") || !strings.HasSuffix(strings.TrimSpace(ch.Content), "```") {
				t.Errorf("code chunk %d missing complete fences:\n%s", i, ch.Content)
			}
		}
	}
}

func TestSplitListAndThematicBreakOverlapReset(t *testing.T) {
	md := strings.Join([]string{
		"# Notes",
		"",
		"Intro line one.",
		"",
		"- item one " + strings.Repeat("a", 60),
		"- item two " + strings.Repeat("b", 60),
		"- item three " + strings.Repeat("c", 60),
		"",
		"---",
		"",
		strings.Repeat("Post-divider paragraph content. ", 8),
	}, "\n")

	chunks := Split("docs/notes.md", "Notes", md, 240, 1)
	if len(chunks) < 2 {
		t.Fatalf("expected multiple chunks, got %d", len(chunks))
	}
	last := chunks[len(chunks)-1]
	if strings.Contains(last.Content, "Intro line one") {
		t.Errorf("expected thematic break to clear overlap, but found pre-divider text in last chunk:\n%s", last.Content)
	}
}
