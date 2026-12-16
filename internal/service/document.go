package service

import (
	"errors"
	"fmt"
	"strings"

	"md-server/internal/chunker"
	"md-server/internal/storage"
)

type ReadOptions struct {
	Offset         int
	Limit          int
	Tail           int
	Heading        string
	IncludeOutline bool
}

type ReadResult struct {
	storage.Document
	TotalLines int               `json:"total_lines"`
	StartLine  int               `json:"start_line"`
	EndLine    int               `json:"end_line"`
	Outline    []chunker.Heading `json:"outline,omitzero"`
}

func (s *Service) ReadDocument(path string, opts ReadOptions) (*ReadResult, error) {
	if opts.Offset < 0 || opts.Limit < 0 || opts.Tail < 0 {
		return nil, errors.New("offset, limit and tail must be non-negative")
	}
	if opts.Heading != "" && (opts.Offset != 0 || opts.Limit != 0 || opts.Tail != 0) {
		return nil, errors.New("heading cannot be combined with offset, limit or tail")
	}
	if opts.Tail != 0 && (opts.Offset != 0 || opts.Limit != 0) {
		return nil, errors.New("tail cannot be combined with offset or limit")
	}
	doc, err := s.ReadDoc(path)
	if err != nil {
		return nil, err
	}
	total := chunker.LineCount(doc.Content)
	result := &ReadResult{Document: *doc, TotalLines: total}
	var outline []chunker.Heading
	if opts.IncludeOutline || opts.Heading != "" {
		outline = chunker.Outline(doc.Content)
	}
	if opts.IncludeOutline {
		result.Outline = outline
	}

	start, end := max(opts.Offset, 1), total
	switch {
	case opts.Heading != "":
		section, err := findHeading(outline, opts.Heading)
		if err != nil {
			return nil, err
		}
		start, end = section.StartLine, section.EndLine
	case opts.Offset > total:
		return nil, fmt.Errorf("offset %d exceeds total lines %d", opts.Offset, total)
	case total == 0:
		return result, nil
	case opts.Tail > 0:
		start = max(1, total-opts.Tail+1)
	case opts.Limit > 0:
		end = start - 1 + min(opts.Limit, total-start+1)
	}
	result.StartLine, result.EndLine = start, end
	if start > 1 {
		result.Content = result.Content[afterLines(result.Content, start-1):]
	}
	if end < total {
		result.Content = result.Content[:afterLines(result.Content, end-start+1)]
	}
	return result, nil
}

func findHeading(outline []chunker.Heading, title string) (chunker.Heading, error) {
	title = strings.TrimSpace(title)
	var found chunker.Heading
	for _, section := range outline {
		if section.Title != title {
			continue
		}
		if found.StartLine != 0 {
			return chunker.Heading{}, fmt.Errorf("heading %q is ambiguous (lines %d and %d)", title, found.StartLine, section.StartLine)
		}
		found = section
	}
	if found.StartLine == 0 {
		return chunker.Heading{}, fmt.Errorf("heading %q not found", title)
	}
	return found, nil
}

func afterLines(content string, count int) int {
	offset := 0
	for line := range strings.Lines(content) {
		offset += len(line)
		count--
		if count == 0 {
			break
		}
	}
	return offset
}

func (s *Service) AppendDocument(path, content, heading, position, expectedHash string) (*storage.Document, error) {
	if content == "" {
		return nil, errors.New("content must not be empty")
	}
	if position == "" {
		position = "end"
	}
	if position != "start" && position != "end" {
		return nil, errors.New("position must be start or end")
	}
	doc, err := s.store.Update(path, expectedHash, func(original string) (string, error) {
		at := len(original)
		if heading != "" {
			section, err := findHeading(chunker.Outline(original), heading)
			if err != nil {
				return "", err
			}
			line := section.EndLine
			if position == "start" {
				line = section.StartLine
			}
			at = afterLines(original, line)
		} else if position == "start" {
			at = 0
		}
		return insertContent(original, at, content), nil
	})
	if err != nil {
		return nil, err
	}
	if s.worker != nil {
		s.worker.EnqueueUpsert(doc.Path)
	}
	return doc, nil
}

func insertContent(original string, at int, content string) string {
	newline := "\n"
	if i := strings.IndexByte(original, '\n'); i > 0 && original[i-1] == '\r' {
		newline = "\r\n"
	}
	before, after := original[:at], original[at:]
	if before != "" && !strings.HasSuffix(before, "\n") && !strings.HasPrefix(content, "\r\n") && !strings.HasPrefix(content, "\n") {
		content = newline + content
	}
	if after != "" && !strings.HasSuffix(content, "\n") {
		content += newline
	}
	return before + content + after
}
