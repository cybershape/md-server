package service

import (
	"context"
	"errors"
	"io/fs"
	"math"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"md-server/internal/index"
	"md-server/internal/storage"
)

var ErrInvalidSearch = errors.New("invalid search")

func elapsedMS(start time.Time) float64 {
	return float64(time.Since(start).Microseconds()) / 1000
}

func (s *Service) prepareSearch(req *index.SearchRequest) error {
	if req.Mode == "" {
		req.Mode = index.SearchModeHybrid
	}
	switch req.Mode {
	case index.SearchModeFTS, index.SearchModeVector, index.SearchModeHybrid:
		req.Query = strings.TrimSpace(req.Query)
	case index.SearchModeExact:
		if (req.Rerank != nil && *req.Rerank) || req.MinScore != nil {
			return errors.New("exact search does not use reranking or min_score")
		}
	default:
		return errors.New("mode must be hybrid, fts, vector or exact")
	}
	if strings.TrimSpace(req.Query) == "" {
		return errors.New("search query must not be empty")
	}
	if req.MinScore != nil && (math.IsNaN(*req.MinScore) || *req.MinScore < 0 || *req.MinScore > 1) {
		return errors.New("min_score must be between 0 and 1")
	}
	if req.TopK <= 0 {
		req.TopK = 10
	}
	req.TopK = min(req.TopK, 50)
	if req.MaxChunksPerDoc < 0 {
		return errors.New("max_chunks_per_doc cannot be negative")
	}
	switch req.GroupBy {
	case "", "chunk":
	case "document":
		req.MaxChunksPerDoc = 1
	default:
		return errors.New("group_by must be chunk or document")
	}
	if req.SnippetChars < 0 {
		return errors.New("snippet_chars cannot be negative")
	}
	switch req.Output {
	case "", "full":
	case "paths":
		req.MaxChunksPerDoc = 1
	case "snippet":
		if req.SnippetChars == 0 {
			req.SnippetChars = 200
		}
	default:
		return errors.New("output must be full, snippet or paths")
	}
	prefix := strings.Trim(strings.ReplaceAll(strings.TrimSpace(req.PathPrefix), "\\", "/"), "/")
	if prefix != "" {
		var err error
		prefix, err = s.store.NormalizeFolderPath(prefix)
		if err != nil {
			return err
		}
		if !strings.HasSuffix(strings.ToLower(prefix), ".md") {
			prefix += "/"
		}
	}
	req.PathPrefix = prefix
	return nil
}

func (s *Service) searchExact(ctx context.Context, req index.SearchRequest) ([]index.SearchHit, error) {
	var hits []index.SearchHit
	err := s.store.WalkDocuments(req.PathPrefix, func(doc storage.DocumentMeta, text string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if req.PathPrefix != "" && !strings.HasSuffix(req.PathPrefix, "/") && doc.Path != req.PathPrefix {
			return nil
		}
		line, count := 1, 0
		for len(text) > 0 {
			pos := strings.Index(text, req.Query)
			if pos < 0 {
				break
			}
			start := strings.LastIndexByte(text[:pos], '\n') + 1
			end := pos + len(req.Query)
			if next := strings.IndexByte(text[end:], '\n'); next >= 0 {
				end += next
			} else {
				end = len(text)
			}
			line += strings.Count(text[:start], "\n")
			last := line + strings.Count(text[start:end], "\n")
			hits = append(hits, index.SearchHit{
				DocPath: doc.Path, Title: doc.Title, Content: strings.TrimSuffix(text[start:end], "\r"),
				StartLine: line, EndLine: last, Score: 1,
			})
			if len(hits) == req.TopK {
				return fs.SkipAll
			}
			count++
			if end == len(text) || count == req.MaxChunksPerDoc {
				break
			}
			line = last + 1
			text = text[end+1:]
		}
		return nil
	})
	return hits, err
}

func selectHits(hits []index.SearchHit, req index.SearchRequest) []index.SearchHit {
	out := make([]index.SearchHit, 0, min(len(hits), req.TopK))
	counts := make(map[string]int)
	for _, hit := range hits {
		if req.MaxChunksPerDoc > 0 {
			if counts[hit.DocPath] >= req.MaxChunksPerDoc {
				continue
			}
			counts[hit.DocPath]++
		}
		hit.Path = hit.DocPath
		if hit.Title == "" {
			first, _, _ := strings.Cut(hit.Content, "\n")
			if title, ok := strings.CutPrefix(first, "Document: "); ok {
				hit.Title = title
			} else {
				hit.Title = strings.TrimSuffix(path.Base(hit.DocPath), path.Ext(hit.DocPath))
			}
		}
		switch req.Output {
		case "paths":
			hit = index.SearchHit{Path: hit.Path, DocPath: hit.DocPath, Score: hit.Score}
		case "snippet":
			body := hit.Content
			if req.Mode != index.SearchModeExact && strings.HasPrefix(body, "Document: ") {
				if _, rest, ok := strings.Cut(body, "\n\n"); ok {
					body = rest
				}
			}
			hit.Content = snippet(body, req.Query, req.SnippetChars)
		}
		out = append(out, hit)
		if len(out) == req.TopK {
			break
		}
	}
	return out
}

func snippet(body, query string, limit int) string {
	runes := []rune(body)
	if len(runes) <= limit {
		return body
	}
	start := 0
	if pos := strings.Index(body, query); pos >= 0 {
		padding := max(0, limit-utf8.RuneCountInString(query)) / 2
		start = max(0, utf8.RuneCountInString(body[:pos])-padding)
		start = min(start, len(runes)-limit)
	}
	return string(runes[start : start+limit])
}
