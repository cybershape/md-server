package chunker

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"strings"
	"unicode/utf8"
)

type Chunk struct {
	DocPath   string
	Heading   string
	StartLine int
	EndLine   int
	Content   string
	TextHash  string
}

type headingEntry struct {
	level int
	title string
}

type chunkPiece struct {
	text      string
	startLine int
	endLine   int
	heading   string
}

type splitState struct {
	docPath       string
	docTitle      string
	maxChars      int
	overlapBlocks int

	headingStack []headingEntry
	chunks       []Chunk

	current         []chunkPiece
	snapshot        []chunkPiece
	overlaps        []chunkPiece
	hasHeadingSnap  bool
	currentBodyLen  int
	snapshotBodyLen int
}

func Split(docPath, docTitle, content string, maxChars, overlapBlocks int) []Chunk {
	if strings.TrimSpace(content) == "" {
		return nil
	}
	if maxChars <= 0 {
		maxChars = 1000
	}
	if overlapBlocks < 0 {
		overlapBlocks = 0
	}
	docTitle = strings.TrimSpace(docTitle)
	if docTitle == "" {
		base := path.Base(docPath)
		docTitle = strings.TrimSuffix(base, path.Ext(base))
	}

	blocks := parseBlocks(content)
	if len(blocks) == 0 {
		return nil
	}

	st := &splitState{
		docPath:       docPath,
		docTitle:      docTitle,
		maxChars:      maxChars,
		overlapBlocks: overlapBlocks,
	}

	for _, blk := range blocks {
		st.processBlock(blk)
	}
	st.flushCurrent()

	return st.chunks
}

func (s *splitState) activeHeading() string {
	if len(s.headingStack) == 0 {
		return ""
	}
	parts := make([]string, len(s.headingStack))
	for i, h := range s.headingStack {
		parts[i] = h.title
	}
	return strings.Join(parts, " > ")
}

func (s *splitState) bodyBudget(heading string) int {
	prefixLen := utf8.RuneCountInString(buildContextPrefix(s.docTitle, heading))
	budget := s.maxChars - prefixLen
	minBudget := max(s.maxChars/2, 64)
	if budget < minBudget {
		budget = minBudget
	}
	return budget
}

func (s *splitState) processBlock(blk mdBlock) {
	switch blk.kind {
	case blockHeading:
		// Capture snapshot before updating heading stack so backtrack emits clean prior section.
		if len(s.current) > 0 {
			s.snapshot = append([]chunkPiece(nil), s.current...)
			s.snapshotBodyLen = s.currentBodyLen
			s.hasHeadingSnap = true
		}
		for len(s.headingStack) > 0 && s.headingStack[len(s.headingStack)-1].level >= blk.level {
			s.headingStack = s.headingStack[:len(s.headingStack)-1]
		}
		s.headingStack = append(s.headingStack, headingEntry{level: blk.level, title: blk.headingText})

		piece := chunkPiece{
			text:      blk.text,
			startLine: blk.startLine,
			endLine:   blk.endLine,
			heading:   s.activeHeading(),
		}
		s.addPiece(piece, false)

	case blockThematicBreak:
		// Horizontal rule weakens topical continuity; clear overlap buffer.
		s.overlaps = nil
		piece := chunkPiece{
			text:      blk.text,
			startLine: blk.startLine,
			endLine:   blk.endLine,
			heading:   s.activeHeading(),
		}
		s.addPiece(piece, true)

	case blockTable:
		heading := s.activeHeading()
		budget := s.bodyBudget(heading)
		if utf8.RuneCountInString(blk.text) <= budget {
			s.addPiece(chunkPiece{
				text:      blk.text,
				startLine: blk.startLine,
				endLine:   blk.endLine,
				heading:   heading,
			}, true)
			return
		}
		for _, sub := range splitTableBlock(blk, budget) {
			sub.heading = heading
			s.addPiece(sub, true)
		}

	case blockCode:
		heading := s.activeHeading()
		budget := s.bodyBudget(heading)
		if utf8.RuneCountInString(blk.text) <= budget {
			s.addPiece(chunkPiece{
				text:      blk.text,
				startLine: blk.startLine,
				endLine:   blk.endLine,
				heading:   heading,
			}, true)
			return
		}
		for _, sub := range splitCodeBlock(blk, budget) {
			sub.heading = heading
			s.addPiece(sub, true)
		}

	case blockList:
		heading := s.activeHeading()
		budget := s.bodyBudget(heading)
		if len(blk.listItems) <= 1 {
			if utf8.RuneCountInString(blk.text) <= budget {
				s.addPiece(chunkPiece{
					text:      blk.text,
					startLine: blk.startLine,
					endLine:   blk.endLine,
					heading:   heading,
				}, false)
				return
			}
			for _, sub := range splitParagraphText(blk.text, blk.startLine, budget) {
				sub.heading = heading
				s.addPiece(sub, false)
			}
			return
		}
		if utf8.RuneCountInString(blk.text) <= budget {
			s.addPiece(chunkPiece{
				text:      blk.text,
				startLine: blk.startLine,
				endLine:   blk.endLine,
				heading:   heading,
			}, true)
			return
		}
		for _, sub := range splitListBlock(blk, budget) {
			sub.heading = heading
			s.addPiece(sub, true)
		}

	case blockParagraph:
		heading := s.activeHeading()
		budget := s.bodyBudget(heading)
		if utf8.RuneCountInString(blk.text) <= budget {
			s.addPiece(chunkPiece{
				text:      blk.text,
				startLine: blk.startLine,
				endLine:   blk.endLine,
				heading:   heading,
			}, false)
			return
		}
		for _, sub := range splitParagraphText(blk.text, blk.startLine, budget) {
			sub.heading = heading
			s.addPiece(sub, false)
		}
	}
}

func (s *splitState) addPiece(piece chunkPiece, skipOverlap bool) {
	text := strings.TrimSpace(piece.text)
	if text == "" {
		return
	}
	piece.text = text

	oldOverlaps := s.pushOverlap(piece, skipOverlap)
	pieceLen := utf8.RuneCountInString(piece.text)

	chunkHeading := piece.heading
	if len(s.current) > 0 {
		chunkHeading = s.current[0].heading
	}
	budget := s.bodyBudget(chunkHeading)

	sepLen := 0
	if len(s.current) > 0 {
		sepLen = 2 // "\n\n"
	}

	// Case 1: Fits within current chunk budget.
	if s.currentBodyLen+sepLen+pieceLen <= budget {
		s.current = append(s.current, piece)
		s.currentBodyLen += sepLen + pieceLen
		return
	}

	// Case 2: Exceeds budget and we have a saved heading boundary — cut right before that heading.
	if s.hasHeadingSnap && len(s.snapshot) > 0 {
		s.emitPieces(s.snapshot)

		remainder := append([]chunkPiece(nil), s.current[len(s.snapshot):]...)
		s.snapshot = nil
		s.snapshotBodyLen = 0
		s.hasHeadingSnap = false

		remLen := joinedRuneLen(remainder)
		nextBudget := budget
		if len(remainder) > 0 {
			nextBudget = s.bodyBudget(remainder[0].heading)
		}
		remSep := 0
		if len(remainder) > 0 {
			remSep = 2
		}

		if remLen+remSep+pieceLen <= nextBudget {
			s.current = append(remainder, piece)
			s.currentBodyLen = remLen + remSep + pieceLen
			return
		}

		// Even starting from the heading, appending this piece still overflows:
		// emit remainder first, then start fresh with the new piece.
		if len(remainder) > 0 {
			s.emitPieces(remainder)
		}
		s.current = []chunkPiece{piece}
		s.currentBodyLen = pieceLen
		return
	}

	// Case 3: No prior heading boundary — emit current chunk and start fresh with block overlaps.
	if len(s.current) > 0 {
		s.emitPieces(s.current)
	}
	s.snapshot = nil
	s.snapshotBodyLen = 0
	s.hasHeadingSnap = false

	// Attach overlaps only if they fit alongside the new piece.
	if len(oldOverlaps) > 0 {
		candidate := append(append([]chunkPiece(nil), oldOverlaps...), piece)
		candLen := joinedRuneLen(candidate)
		if candLen <= s.bodyBudget(candidate[0].heading) {
			s.current = candidate
			s.currentBodyLen = candLen
			return
		}
	}

	s.current = []chunkPiece{piece}
	s.currentBodyLen = pieceLen
}

func (s *splitState) pushOverlap(piece chunkPiece, skip bool) []chunkPiece {
	prev := append([]chunkPiece(nil), s.overlaps...)
	if skip || s.overlapBlocks <= 0 {
		return prev
	}
	s.overlaps = append(s.overlaps, piece)
	if len(s.overlaps) > s.overlapBlocks {
		s.overlaps = s.overlaps[len(s.overlaps)-s.overlapBlocks:]
	}
	return prev
}

func (s *splitState) flushCurrent() {
	if len(s.current) == 0 {
		return
	}
	s.emitPieces(s.current)
	s.current = nil
	s.currentBodyLen = 0
	s.snapshot = nil
	s.snapshotBodyLen = 0
	s.hasHeadingSnap = false
}

func (s *splitState) emitPieces(pieces []chunkPiece) {
	if len(pieces) == 0 {
		return
	}
	parts := make([]string, len(pieces))
	startLine := pieces[0].startLine
	endLine := pieces[0].endLine
	heading := pieces[0].heading

	for i, p := range pieces {
		parts[i] = p.text
		if p.startLine < startLine {
			startLine = p.startLine
		}
		if p.endLine > endLine {
			endLine = p.endLine
		}
		if heading == "" && p.heading != "" {
			heading = p.heading
		}
	}

	body := strings.TrimSpace(strings.Join(parts, "\n\n"))
	if body == "" {
		return
	}

	prefix := buildContextPrefix(s.docTitle, heading)
	fullContent := prefix + body
	sum := sha256.Sum256([]byte(fullContent))

	s.chunks = append(s.chunks, Chunk{
		DocPath:   s.docPath,
		Heading:   heading,
		StartLine: startLine,
		EndLine:   endLine,
		Content:   fullContent,
		TextHash:  hex.EncodeToString(sum[:]),
	})
}

func buildContextPrefix(docTitle, heading string) string {
	var b strings.Builder
	if docTitle != "" {
		b.WriteString("Document: ")
		b.WriteString(docTitle)
		b.WriteByte('\n')
	}
	if heading != "" && heading != docTitle {
		b.WriteString("Section: ")
		b.WriteString(heading)
		b.WriteByte('\n')
	}
	if b.Len() > 0 {
		b.WriteByte('\n')
	}
	return b.String()
}

func joinedRuneLen(pieces []chunkPiece) int {
	total := 0
	for i, p := range pieces {
		if i > 0 {
			total += 2
		}
		total += utf8.RuneCountInString(p.text)
	}
	return total
}

func splitTableBlock(blk mdBlock, budget int) []chunkPiece {
	header := strings.Join(blk.headerLines, "\n")
	headerLen := utf8.RuneCountInString(header)

	if len(blk.tableRows) == 0 {
		return []chunkPiece{{
			text:      header,
			startLine: blk.startLine,
			endLine:   blk.endLine,
		}}
	}

	var out []chunkPiece
	var curLines []string
	curLen := 0
	curStart := 0
	curEnd := 0

	flush := func(isFirst bool) {
		if len(curLines) == 0 {
			return
		}
		startLine := curStart
		if isFirst {
			startLine = blk.startLine
		}
		out = append(out, chunkPiece{
			text:      header + "\n" + strings.Join(curLines, "\n"),
			startLine: startLine,
			endLine:   curEnd,
		})
		curLines = nil
		curLen = 0
	}

	for _, row := range blk.tableRows {
		rowLen := utf8.RuneCountInString(row.text) + 1
		if len(curLines) > 0 && headerLen+curLen+rowLen > budget {
			flush(len(out) == 0)
		}
		if len(curLines) == 0 {
			curStart = row.startLine
		}
		curLines = append(curLines, row.text)
		curLen += rowLen
		curEnd = row.endLine
	}
	flush(len(out) == 0)
	return out
}

func splitCodeBlock(blk mdBlock, budget int) []chunkPiece {
	wrapperOverhead := utf8.RuneCountInString("```"+blk.language+"\n") + utf8.RuneCountInString("\n```")
	innerBudget := max(budget-wrapperOverhead, 32)

	if len(blk.codeLines) == 0 {
		return []chunkPiece{{
			text:      blk.text,
			startLine: blk.startLine,
			endLine:   blk.endLine,
		}}
	}

	var out []chunkPiece
	var cur []lineSpan
	curLen := 0

	flush := func(isFirst, isLast bool) {
		if len(cur) == 0 {
			return
		}
		startLine := cur[0].startLine
		endLine := cur[len(cur)-1].endLine
		if isFirst {
			startLine = blk.startLine
		}
		if isLast {
			endLine = blk.endLine
		}
		out = append(out, chunkPiece{
			text:      formatCodeBlock(blk.language, cur),
			startLine: startLine,
			endLine:   endLine,
		})
		cur = nil
		curLen = 0
	}

	for _, l := range blk.codeLines {
		lLen := utf8.RuneCountInString(l.text)
		if lLen > innerBudget {
			flush(len(out) == 0, false)
			for _, seg := range splitRunes(l.text, innerBudget) {
				out = append(out, chunkPiece{
					text:      formatCodeBlock(blk.language, []lineSpan{{text: seg, startLine: l.startLine, endLine: l.endLine}}),
					startLine: l.startLine,
					endLine:   l.endLine,
				})
			}
			continue
		}

		sep := 0
		if len(cur) > 0 {
			sep = 1
		}
		if len(cur) > 0 && curLen+sep+lLen > innerBudget {
			flush(len(out) == 0, false)
			sep = 0
		}
		cur = append(cur, l)
		curLen += sep + lLen
	}
	flush(len(out) == 0, true)
	return out
}

func splitListBlock(blk mdBlock, budget int) []chunkPiece {
	var out []chunkPiece
	var cur []lineSpan
	curLen := 0

	flush := func() {
		if len(cur) == 0 {
			return
		}
		lines := make([]string, len(cur))
		for i, item := range cur {
			lines[i] = item.text
		}
		out = append(out, chunkPiece{
			text:      strings.Join(lines, "\n"),
			startLine: cur[0].startLine,
			endLine:   cur[len(cur)-1].endLine,
		})
		cur = nil
		curLen = 0
	}

	for _, item := range blk.listItems {
		itemLen := utf8.RuneCountInString(item.text)
		if itemLen > budget {
			flush()
			out = append(out, splitParagraphText(item.text, item.startLine, budget)...)
			continue
		}
		sep := 0
		if len(cur) > 0 {
			sep = 1
		}
		if len(cur) > 0 && curLen+sep+itemLen > budget {
			flush()
			sep = 0
		}
		cur = append(cur, item)
		curLen += sep + itemLen
	}
	flush()
	return out
}

func splitParagraphText(text string, startLine, budget int) []chunkPiece {
	lines := strings.Split(text, "\n")
	var out []chunkPiece
	var curLines []string
	curLen := 0
	curStart := startLine

	flush := func(endLine int) {
		if len(curLines) == 0 {
			return
		}
		out = append(out, chunkPiece{
			text:      strings.Join(curLines, "\n"),
			startLine: curStart,
			endLine:   endLine,
		})
		curLines = nil
		curLen = 0
	}

	for idx, line := range lines {
		lineNum := startLine + idx
		lLen := utf8.RuneCountInString(line)
		if lLen > budget {
			if len(curLines) > 0 {
				flush(lineNum - 1)
			}
			for _, seg := range splitRunes(line, budget) {
				out = append(out, chunkPiece{
					text:      seg,
					startLine: lineNum,
					endLine:   lineNum,
				})
			}
			continue
		}

		sep := 0
		if len(curLines) > 0 {
			sep = 1
		}
		if len(curLines) > 0 && curLen+sep+lLen > budget {
			flush(lineNum - 1)
			sep = 0
		}
		if len(curLines) == 0 {
			curStart = lineNum
		}
		curLines = append(curLines, line)
		curLen += sep + lLen
	}
	if len(curLines) > 0 {
		flush(startLine + len(lines) - 1)
	}
	return out
}

func splitRunes(s string, maxLen int) []string {
	if maxLen <= 0 {
		return []string{s}
	}
	runes := []rune(s)
	var out []string
	for start := 0; start < len(runes); start += maxLen {
		end := min(start+maxLen, len(runes))
		out = append(out, string(runes[start:end]))
	}
	return out
}
