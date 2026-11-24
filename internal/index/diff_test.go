package index

import (
	"reflect"
	"testing"
)

func makeTestChunk(id, hash, prev, next, heading string, start, end int) IndexedChunk {
	return IndexedChunk{
		ChunkID:     id,
		DocPath:     "notes/doc.md",
		TextHash:    hash,
		PrevChunkID: prev,
		NextChunkID: next,
		Heading:     heading,
		Content:     "content-" + hash,
		StartLine:   start,
		EndLine:     end,
		CreatedAt:   1700000000,
		UpdatedAt:   1700000000,
		Vector:      []float32{0.1, 0.2},
	}
}

func chunkIDs(chunks []IndexedChunk) []string {
	ids := make([]string, len(chunks))
	for i, c := range chunks {
		ids[i] = c.ChunkID
	}
	return ids
}

func findChunk(t *testing.T, chunks []IndexedChunk, id string) IndexedChunk {
	t.Helper()
	for _, c := range chunks {
		if c.ChunkID == id {
			return c
		}
	}
	t.Fatalf("chunk %q not found in %v", id, chunkIDs(chunks))
	return IndexedChunk{}
}

func TestCalculateChunkDiffsNoChange(t *testing.T) {
	existing := []IndexedChunk{
		makeTestChunk("id1", "h1", "", "id2", "S1", 1, 5),
		makeTestChunk("id2", "h2", "id1", "", "S2", 6, 10),
	}
	incoming := []IndexedChunk{
		makeTestChunk("id3", "h1", "", "id4", "S1", 1, 5),
		makeTestChunk("id4", "h2", "id3", "", "S2", 6, 10),
	}

	diff := CalculateChunkDiffs(existing, incoming)
	if !diff.IsEmpty() {
		t.Fatalf("expected empty diff, got %+v", diff)
	}
}

func TestCalculateChunkDiffsMetadataChange(t *testing.T) {
	existing := []IndexedChunk{
		makeTestChunk("id1", "h1", "", "id2", "Old", 1, 5),
		makeTestChunk("id2", "h2", "id1", "", "S2", 6, 10),
	}
	incoming := []IndexedChunk{
		makeTestChunk("id3", "h1", "", "id4", "New", 1, 5),
		makeTestChunk("id4", "h2", "id3", "", "S2", 6, 10),
	}

	diff := CalculateChunkDiffs(existing, incoming)
	if len(diff.Deleting) != 0 || len(diff.Creating) != 0 {
		t.Fatalf("unexpected deleting/creating: %+v", diff)
	}
	if !reflect.DeepEqual(chunkIDs(diff.Changed), []string{"id1"}) {
		t.Fatalf("expected changed=[id1], got %v", chunkIDs(diff.Changed))
	}
	if diff.Changed[0].Heading != "New" {
		t.Fatalf("expected updated heading, got %q", diff.Changed[0].Heading)
	}
}

func TestCalculateChunkDiffsInsertInMiddle(t *testing.T) {
	existing := []IndexedChunk{
		makeTestChunk("id1", "h1", "", "id2", "S1", 1, 5),
		makeTestChunk("id2", "h2", "id1", "", "S2", 6, 10),
	}
	incoming := []IndexedChunk{
		makeTestChunk("id3", "h1", "", "id4", "S1", 1, 5),
		makeTestChunk("id4", "h3", "id3", "id5", "S1.5", 6, 9),
		makeTestChunk("id5", "h2", "id4", "", "S2", 10, 14),
	}

	diff := CalculateChunkDiffs(existing, incoming)
	if len(diff.Deleting) != 0 {
		t.Fatalf("expected no deletions, got %v", chunkIDs(diff.Deleting))
	}
	if !reflect.DeepEqual(chunkIDs(diff.Creating), []string{"id4"}) {
		t.Fatalf("expected creating=[id4], got %v", chunkIDs(diff.Creating))
	}
	if !reflect.DeepEqual(chunkIDs(diff.Changed), []string{"id1", "id2"}) {
		t.Fatalf("expected changed=[id1 id2], got %v", chunkIDs(diff.Changed))
	}
	if got := findChunk(t, diff.Changed, "id1").NextChunkID; got != "id4" {
		t.Fatalf("id1.NextChunkID = %q, want id4", got)
	}
	if got := findChunk(t, diff.Changed, "id2").PrevChunkID; got != "id4" {
		t.Fatalf("id2.PrevChunkID = %q, want id4", got)
	}
	if diff.Creating[0].PrevChunkID != "id1" || diff.Creating[0].NextChunkID != "id2" {
		t.Fatalf("new chunk links not remapped: %+v", diff.Creating[0])
	}
}

func TestCalculateChunkDiffsAppend(t *testing.T) {
	existing := []IndexedChunk{
		makeTestChunk("id1", "h1", "", "id2", "S1", 1, 5),
		makeTestChunk("id2", "h2", "id1", "", "S2", 6, 10),
	}
	incoming := []IndexedChunk{
		makeTestChunk("id3", "h1", "", "id4", "S1", 1, 5),
		makeTestChunk("id4", "h2", "id3", "id5", "S2", 6, 10),
		makeTestChunk("id5", "h3", "id4", "", "S3", 11, 15),
	}

	diff := CalculateChunkDiffs(existing, incoming)
	if len(diff.Deleting) != 0 {
		t.Fatalf("expected no deletions, got %v", chunkIDs(diff.Deleting))
	}
	if !reflect.DeepEqual(chunkIDs(diff.Creating), []string{"id5"}) {
		t.Fatalf("expected creating=[id5], got %v", chunkIDs(diff.Creating))
	}
	// id1 is completely untouched! Only id2 needs next pointer updated.
	if !reflect.DeepEqual(chunkIDs(diff.Changed), []string{"id2"}) {
		t.Fatalf("expected changed=[id2], got %v", chunkIDs(diff.Changed))
	}
	if diff.Changed[0].NextChunkID != "id5" {
		t.Fatalf("id2.NextChunkID = %q, want id5", diff.Changed[0].NextChunkID)
	}
}

func TestCalculateChunkDiffsDuplicateHash(t *testing.T) {
	existing := []IndexedChunk{
		makeTestChunk("id1", "h1", "", "id2", "S1", 1, 5),
		makeTestChunk("id2", "h1", "id1", "", "S2", 6, 10),
	}
	incomingSame := []IndexedChunk{
		makeTestChunk("id3", "h1", "", "id4", "S1", 1, 5),
		makeTestChunk("id4", "h1", "id3", "", "S2", 6, 10),
	}
	if diff := CalculateChunkDiffs(existing, incomingSame); !diff.IsEmpty() {
		t.Fatalf("expected empty diff for duplicate unchanged hashes, got %+v", diff)
	}

	// Delete second duplicate occurrence
	incomingOne := []IndexedChunk{
		makeTestChunk("id5", "h1", "", "", "S1", 1, 5),
	}
	diff := CalculateChunkDiffs(existing, incomingOne)
	if !reflect.DeepEqual(chunkIDs(diff.Deleting), []string{"id2"}) {
		t.Fatalf("expected deleting=[id2], got %v", chunkIDs(diff.Deleting))
	}
	if len(diff.Creating) != 0 {
		t.Fatalf("expected no creating, got %v", chunkIDs(diff.Creating))
	}
	if !reflect.DeepEqual(chunkIDs(diff.Changed), []string{"id1"}) {
		t.Fatalf("expected changed=[id1], got %v", chunkIDs(diff.Changed))
	}
	if diff.Changed[0].NextChunkID != "" || diff.Changed[0].PrevChunkID != "" {
		t.Fatalf("expected id1 links cleared, got %+v", diff.Changed[0])
	}
}

func TestCalculateChunkDiffsVectorBackfillTriggersUpdate(t *testing.T) {
	ex := makeTestChunk("id1", "h1", "", "", "S1", 1, 5)
	ex.Vector = nil
	inc := makeTestChunk("id2", "h1", "", "", "S1", 1, 5)
	inc.Vector = []float32{0.5, 0.5}

	diff := CalculateChunkDiffs([]IndexedChunk{ex}, []IndexedChunk{inc})
	if len(diff.Deleting) != 0 || len(diff.Creating) != 0 {
		t.Fatalf("unexpected deleting/creating: %+v", diff)
	}
	if !reflect.DeepEqual(chunkIDs(diff.Changed), []string{"id1"}) {
		t.Fatalf("expected changed=[id1] for vector backfill, got %v", chunkIDs(diff.Changed))
	}
}

func TestCalculateChunkDiffsBrokenChainFallsBackToFullReplace(t *testing.T) {
	// Two heads -> invalid chain
	existing := []IndexedChunk{
		makeTestChunk("id1", "h1", "", "", "S1", 1, 5),
		makeTestChunk("id2", "h2", "", "", "S2", 6, 10),
	}
	incoming := []IndexedChunk{
		makeTestChunk("id3", "h1", "", "", "S1", 1, 5),
	}
	diff := CalculateChunkDiffs(existing, incoming)
	if len(diff.Deleting) != 2 || len(diff.Creating) != 1 || len(diff.Changed) != 0 {
		t.Fatalf("expected full replace fallback, got %+v", diff)
	}
}
