package chunker

import (
	"regexp"
	"strings"
)

type blockKind int

const (
	blockHeading blockKind = iota + 1
	blockParagraph
	blockList
	blockTable
	blockCode
	blockThematicBreak
)

type lineSpan struct {
	text      string
	startLine int
	endLine   int
}

type mdBlock struct {
	kind        blockKind
	startLine   int
	endLine     int
	text        string
	level       int        // blockHeading: 1..6
	headingText string     // blockHeading: text without leading #
	language    string     // blockCode: fence language info
	codeLines   []lineSpan // blockCode: body lines without fence markers
	headerLines []string   // blockTable: header row + delimiter row
	tableRows   []lineSpan // blockTable: data rows
	listItems   []lineSpan // blockList: individual items
}

var (
	orderedListRe   = regexp.MustCompile(`^\s*\d+[.)]\s+`)
	unorderedListRe = regexp.MustCompile(`^\s*[-*+]\s+`)
	tableSepCellRe  = regexp.MustCompile(`^:?-{1,}:?$`)
)

func parseBlocks(content string) []mdBlock {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	rawLines := strings.Split(normalized, "\n")

	var blocks []mdBlock
	n := len(rawLines)
	i := 0

	for i < n {
		line := rawLines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			i++
			continue
		}

		// 1. Fenced code block (``` or ~~~)
		if fenceChar, fenceLen, lang, ok := parseFenceOpen(line); ok {
			startLine := i + 1
			i++
			var body []lineSpan
			for i < n {
				if isFenceClose(rawLines[i], fenceChar, fenceLen) {
					i++
					break
				}
				body = append(body, lineSpan{
					text:      rawLines[i],
					startLine: i + 1,
					endLine:   i + 1,
				})
				i++
			}
			endLine := i
			if endLine < startLine {
				endLine = startLine
			}
			blocks = append(blocks, mdBlock{
				kind:      blockCode,
				startLine: startLine,
				endLine:   endLine,
				text:      formatCodeBlock(lang, body),
				language:  lang,
				codeLines: body,
			})
			continue
		}

		// 2. ATX Heading (# .. ######)
		if level, title, ok := parseATXHeading(trimmed); ok {
			blocks = append(blocks, mdBlock{
				kind:        blockHeading,
				startLine:   i + 1,
				endLine:     i + 1,
				text:        strings.TrimRight(line, " \t"),
				level:       level,
				headingText: title,
			})
			i++
			continue
		}

		// 3. Thematic break (---, ***, ___)
		if isThematicBreak(trimmed) {
			blocks = append(blocks, mdBlock{
				kind:      blockThematicBreak,
				startLine: i + 1,
				endLine:   i + 1,
				text:      trimmed,
			})
			i++
			continue
		}

		// 4. GFM Table (header + separator row + contiguous data rows)
		if i+1 < n && isTableHeaderAndSeparator(rawLines[i], rawLines[i+1]) {
			startLine := i + 1
			headerLines := []string{
				strings.TrimRight(rawLines[i], " \t"),
				strings.TrimRight(rawLines[i+1], " \t"),
			}
			allLines := []string{headerLines[0], headerLines[1]}
			i += 2
			var rows []lineSpan
			for i < n {
				rowTrimmed := strings.TrimSpace(rawLines[i])
				if rowTrimmed == "" || !strings.Contains(rowTrimmed, "|") {
					break
				}
				if _, _, _, isFence := parseFenceOpen(rawLines[i]); isFence {
					break
				}
				if _, _, isHeading := parseATXHeading(rowTrimmed); isHeading {
					break
				}
				rowText := strings.TrimRight(rawLines[i], " \t")
				rows = append(rows, lineSpan{
					text:      rowText,
					startLine: i + 1,
					endLine:   i + 1,
				})
				allLines = append(allLines, rowText)
				i++
			}
			blocks = append(blocks, mdBlock{
				kind:        blockTable,
				startLine:   startLine,
				endLine:     i,
				text:        strings.Join(allLines, "\n"),
				headerLines: headerLines,
				tableRows:   rows,
			})
			continue
		}

		// 5. Contiguous List (unordered / ordered / task list + indented continuations)
		if isListItemStart(line) {
			startLine := i + 1
			var items []lineSpan
			var allLines []string
			for i < n {
				cur := rawLines[i]
				curTrim := strings.TrimSpace(cur)
				if curTrim == "" {
					break
				}
				if isListItemStart(cur) {
					trimmedRight := strings.TrimRight(cur, " \t")
					items = append(items, lineSpan{
						text:      trimmedRight,
						startLine: i + 1,
						endLine:   i + 1,
					})
					allLines = append(allLines, trimmedRight)
					i++
					continue
				}
				// Indented continuation line belongs to the previous list item.
				if len(items) > 0 && isIndentedContinuation(cur) && !startsStandaloneBlock(rawLines, i) {
					trimmedRight := strings.TrimRight(cur, " \t")
					last := &items[len(items)-1]
					last.text += "\n" + trimmedRight
					last.endLine = i + 1
					allLines = append(allLines, trimmedRight)
					i++
					continue
				}
				break
			}
			blocks = append(blocks, mdBlock{
				kind:      blockList,
				startLine: startLine,
				endLine:   i,
				text:      strings.Join(allLines, "\n"),
				listItems: items,
			})
			continue
		}

		// 6. Paragraph / blockquote lines
		startLine := i + 1
		var paraLines []string
		for i < n {
			cur := rawLines[i]
			curTrim := strings.TrimSpace(cur)
			if curTrim == "" {
				break
			}
			if len(paraLines) > 0 && startsStandaloneBlock(rawLines, i) {
				break
			}
			paraLines = append(paraLines, strings.TrimRight(cur, " \t"))
			i++
		}
		blocks = append(blocks, mdBlock{
			kind:      blockParagraph,
			startLine: startLine,
			endLine:   i,
			text:      strings.Join(paraLines, "\n"),
		})
	}

	return blocks
}

func startsStandaloneBlock(lines []string, idx int) bool {
	line := lines[idx]
	trimmed := strings.TrimSpace(line)
	if _, _, _, ok := parseFenceOpen(line); ok {
		return true
	}
	if _, _, ok := parseATXHeading(trimmed); ok {
		return true
	}
	if isThematicBreak(trimmed) {
		return true
	}
	if isListItemStart(line) {
		return true
	}
	if idx+1 < len(lines) && isTableHeaderAndSeparator(line, lines[idx+1]) {
		return true
	}
	return false
}

func parseFenceOpen(line string) (fenceChar byte, fenceLen int, language string, ok bool) {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 {
		return 0, 0, "", false
	}
	if len(trimmed) < 3 {
		return 0, 0, "", false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, "", false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, "", false
	}
	info := strings.TrimSpace(trimmed[n:])
	if ch == '`' && strings.ContainsRune(info, '`') {
		return 0, 0, "", false
	}
	return ch, n, info, true
}

func isFenceClose(line string, fenceChar byte, minLen int) bool {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 {
		return false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == fenceChar {
		n++
	}
	if n < minLen {
		return false
	}
	return strings.TrimSpace(trimmed[n:]) == ""
}

func formatCodeBlock(language string, lines []lineSpan) string {
	var b strings.Builder
	b.WriteString("```")
	b.WriteString(language)
	b.WriteByte('\n')
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(l.text)
	}
	b.WriteString("\n```")
	return b.String()
}

func parseATXHeading(trimmed string) (int, string, bool) {
	if !strings.HasPrefix(trimmed, "#") {
		return 0, "", false
	}
	level := 0
	for level < len(trimmed) && trimmed[level] == '#' {
		level++
	}
	if level == 0 || level > 6 || level >= len(trimmed) || trimmed[level] != ' ' {
		return 0, "", false
	}
	title := strings.TrimSpace(strings.TrimRight(trimmed[level+1:], "# "))
	if title == "" {
		return 0, "", false
	}
	return level, title, true
}

func isThematicBreak(trimmed string) bool {
	if len(trimmed) < 3 {
		return false
	}
	var ch rune
	count := 0
	for _, r := range trimmed {
		if r == ' ' || r == '\t' {
			continue
		}
		if r != '-' && r != '*' && r != '_' {
			return false
		}
		if ch == 0 {
			ch = r
		} else if r != ch {
			return false
		}
		count++
	}
	return count >= 3
}

func isTableHeaderAndSeparator(headerLine, sepLine string) bool {
	if !strings.Contains(headerLine, "|") {
		return false
	}
	sep := strings.TrimSpace(sepLine)
	if !strings.Contains(sep, "|") || !strings.Contains(sep, "-") {
		return false
	}
	sep = strings.TrimPrefix(sep, "|")
	sep = strings.TrimSuffix(sep, "|")
	cells := strings.Split(sep, "|")
	if len(cells) == 0 {
		return false
	}
	for _, cell := range cells {
		c := strings.TrimSpace(cell)
		if !tableSepCellRe.MatchString(c) {
			return false
		}
	}
	return true
}

func isListItemStart(line string) bool {
	return unorderedListRe.MatchString(line) || orderedListRe.MatchString(line)
}

func isIndentedContinuation(line string) bool {
	return strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t")
}
