package index

import (
	"crypto/rand"
	"fmt"

	"md-server/internal/chunker"
)

type IndexedChunk struct {
	ChunkID     string
	DocPath     string
	TextHash    string
	PrevChunkID string
	NextChunkID string
	Heading     string
	Content     string
	StartLine   int
	EndLine     int
	CreatedAt   int64
	UpdatedAt   int64
	Vector      []float32
}

type ChunkDiff struct {
	Deleting []IndexedChunk
	Creating []IndexedChunk
	Changed  []IndexedChunk
}

func (d ChunkDiff) IsEmpty() bool {
	return len(d.Deleting) == 0 && len(d.Creating) == 0 && len(d.Changed) == 0
}

func BuildLinkedChunks(docPath string, chunks []chunker.Chunk, now int64) []IndexedChunk {
	if len(chunks) == 0 {
		return nil
	}
	out := make([]IndexedChunk, len(chunks))
	for i, ch := range chunks {
		id := newUUIDv4()
		out[i] = IndexedChunk{
			ChunkID:   id,
			DocPath:   docPath,
			TextHash:  ch.TextHash,
			Heading:   ch.Heading,
			Content:   ch.Content,
			StartLine: ch.StartLine,
			EndLine:   ch.EndLine,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if i > 0 {
			out[i].PrevChunkID = out[i-1].ChunkID
			out[i-1].NextChunkID = id
		}
	}
	return out
}

func SortChunkChain(chunks []IndexedChunk) ([]IndexedChunk, bool) {
	if len(chunks) == 0 {
		return nil, true
	}

	byID := make(map[string]IndexedChunk, len(chunks))
	var heads []IndexedChunk
	for _, c := range chunks {
		byID[c.ChunkID] = c
		if c.PrevChunkID == "" {
			heads = append(heads, c)
		}
	}
	if len(heads) != 1 {
		return nil, false
	}

	sorted := make([]IndexedChunk, 0, len(chunks))
	visited := make(map[string]struct{}, len(chunks))
	cur := heads[0]
	for {
		if _, seen := visited[cur.ChunkID]; seen {
			return nil, false
		}
		visited[cur.ChunkID] = struct{}{}
		sorted = append(sorted, cur)
		if cur.NextChunkID == "" {
			break
		}
		next, ok := byID[cur.NextChunkID]
		if !ok {
			return nil, false
		}
		cur = next
	}
	if len(sorted) != len(chunks) {
		return nil, false
	}
	return sorted, true
}

func CalculateChunkDiffs(existing []IndexedChunk, incoming []IndexedChunk) ChunkDiff {
	if len(existing) == 0 {
		return ChunkDiff{Creating: append([]IndexedChunk(nil), incoming...)}
	}
	if len(incoming) == 0 {
		return ChunkDiff{Deleting: append([]IndexedChunk(nil), existing...)}
	}

	sortedExisting, ok := SortChunkChain(existing)
	if !ok {
		return ChunkDiff{
			Deleting: append([]IndexedChunk(nil), existing...),
			Creating: append([]IndexedChunk(nil), incoming...),
		}
	}

	// Copy incoming slice so caller's slice is not mutated unexpectedly.
	work := append([]IndexedChunk(nil), incoming...)
	baseCreatedAt := sortedExisting[0].CreatedAt
	if baseCreatedAt > 0 {
		for i := range work {
			work[i].CreatedAt = baseCreatedAt
		}
	}

	// Build (text_hash, occurrence_index) -> existing chunk map.
	remainingExisting := make(map[string]IndexedChunk, len(sortedExisting))
	existingSnapshot := make(map[string]IndexedChunk, len(sortedExisting))
	existingCounts := make(map[string]int, len(sortedExisting))
	for _, ex := range sortedExisting {
		cnt := existingCounts[ex.TextHash]
		key := hashOccurrenceKey(ex.TextHash, cnt)
		remainingExisting[key] = ex
		existingSnapshot[key] = ex
		existingCounts[ex.TextHash] = cnt + 1
	}

	incomingKeys := make([]string, len(work))
	incomingCounts := make(map[string]int, len(work))
	for i, inc := range work {
		cnt := incomingCounts[inc.TextHash]
		incomingKeys[i] = hashOccurrenceKey(inc.TextHash, cnt)
		incomingCounts[inc.TextHash] = cnt + 1
	}

	// Phase 1: Match chunks by (text_hash, occurrence), reuse existing UUIDs, collect new chunks.
	uuidMapping := make(map[string]string, len(work))
	matchedIndices := make([]int, 0, len(work))
	newIndices := make([]int, 0)

	for i, key := range incomingKeys {
		ex, found := remainingExisting[key]
		if !found {
			newIndices = append(newIndices, i)
			continue
		}
		uuidMapping[work[i].ChunkID] = ex.ChunkID
		work[i].ChunkID = ex.ChunkID
		matchedIndices = append(matchedIndices, i)
		delete(remainingExisting, key)
	}

	// Phase 2: Rewrite prev/next pointers across all incoming chunks using uuidMapping.
	for i := range work {
		if work[i].PrevChunkID != "" {
			if mapped, ok := uuidMapping[work[i].PrevChunkID]; ok {
				work[i].PrevChunkID = mapped
			}
		}
		if work[i].NextChunkID != "" {
			if mapped, ok := uuidMapping[work[i].NextChunkID]; ok {
				work[i].NextChunkID = mapped
			}
		}
	}

	// Phase 3: Check matched chunks for real changes (links, metadata, or vector presence).
	var changed []IndexedChunk
	for _, idx := range matchedIndices {
		ex := existingSnapshot[incomingKeys[idx]]
		if chunkHasChanges(work[idx], ex) {
			changed = append(changed, work[idx])
		}
	}

	creating := make([]IndexedChunk, 0, len(newIndices))
	for _, idx := range newIndices {
		creating = append(creating, work[idx])
	}

	// Preserve deterministic order of deletions matching sortedExisting.
	var deleting []IndexedChunk
	for _, ex := range sortedExisting {
		for k, rem := range remainingExisting {
			if rem.ChunkID == ex.ChunkID {
				deleting = append(deleting, rem)
				delete(remainingExisting, k)
				break
			}
		}
	}

	return ChunkDiff{
		Deleting: deleting,
		Creating: creating,
		Changed:  changed,
	}
}

func chunkHasChanges(incoming, existing IndexedChunk) bool {
	if incoming.PrevChunkID != existing.PrevChunkID {
		return true
	}
	if incoming.NextChunkID != existing.NextChunkID {
		return true
	}
	if incoming.Heading != existing.Heading {
		return true
	}
	if incoming.StartLine != existing.StartLine || incoming.EndLine != existing.EndLine {
		return true
	}
	// If vector transitioned from absent to populated (e.g. embedding enabled later), persist it.
	if len(existing.Vector) == 0 && len(incoming.Vector) > 0 {
		return true
	}
	return false
}

func hashOccurrenceKey(textHash string, count int) string {
	return fmt.Sprintf("%s-%d", textHash, count)
}

func newUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
