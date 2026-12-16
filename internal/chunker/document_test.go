package chunker

import (
	"slices"
	"testing"
)

func TestOutline(t *testing.T) {
	content := "intro\r\n# 第一章 ###\r\n\r\n### 子节\n````go\n```\n# hidden\n````\n" +
		"## 第二节\n  ~~~md\n## hidden\n  ~~~\n## 同级\n# 末章\n~~~\n# hidden\n"
	want := []Heading{
		{1, "第一章", 2, 13},
		{3, "子节", 4, 8},
		{2, "第二节", 9, 12},
		{2, "同级", 13, 13},
		{1, "末章", 14, 16},
	}
	if got := Outline(content); !slices.Equal(got, want) {
		t.Fatalf("Outline = %+v, want %+v", got, want)
	}
}

func TestLineCount(t *testing.T) {
	for content, want := range map[string]int{"": 0, "\n": 1, "a": 1, "a\r\n": 1, "a\n\n": 2, "a\n\nb": 3} {
		if got := LineCount(content); got != want {
			t.Errorf("LineCount(%q) = %d, want %d", content, got, want)
		}
	}
}
