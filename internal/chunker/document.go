package chunker

import "strings"

type Heading struct {
	Level     int    `json:"level"`
	Title     string `json:"title"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

func LineCount(content string) int {
	if content == "" {
		return 0
	}
	return strings.Count(strings.TrimSuffix(content, "\n"), "\n") + 1
}

func Outline(content string) []Heading {
	total := LineCount(content)
	headings := make([]Heading, 0)
	var stack []int
	for _, block := range parseBlocks(content) {
		if block.kind != blockHeading {
			continue
		}
		for len(stack) > 0 {
			i := stack[len(stack)-1]
			if headings[i].Level < block.level {
				break
			}
			headings[i].EndLine = block.startLine - 1
			stack = stack[:len(stack)-1]
		}
		stack = append(stack, len(headings))
		headings = append(headings, Heading{
			Level: block.level, Title: block.headingText,
			StartLine: block.startLine, EndLine: total,
		})
	}
	return headings
}
