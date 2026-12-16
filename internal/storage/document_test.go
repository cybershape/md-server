package storage

import (
	"errors"
	"testing"
)

func TestUpdateChecksBeforeTransform(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	doc, err := store.Create("a.md", "original")
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]error{"../a.md": ErrInvalidPath, "missing.md": ErrNotFound, doc.Path: ErrConflict} {
		_, err := store.Update(path, "stale", func(string) (string, error) {
			t.Fatal("unexpected transform")
			return "", nil
		})
		if !errors.Is(err, want) {
			t.Errorf("Update(%q): %v, want %v", path, err, want)
		}
	}
	failed := errors.New("failed transform")
	_, err = store.Update(doc.Path, doc.Hash, func(string) (string, error) { return "changed", failed })
	if !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if got, err := store.Read(doc.Path); err != nil || *got != *doc {
		t.Fatalf("unexpected change: %+v, %v", got, err)
	}
}

func TestUpdateConcurrent(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	doc, err := store.Create("a.md", "")
	if err != nil {
		t.Fatal(err)
	}
	const writers = 12
	for _, hash := range []string{doc.Hash, ""} {
		results := make(chan error, writers)
		for range writers {
			go func() {
				_, err := store.Update(doc.Path, hash, func(current string) (string, error) { return current + "x", nil })
				results <- err
			}()
		}
		var conflicts int
		for range writers {
			if err := <-results; errors.Is(err, ErrConflict) {
				conflicts++
			} else if err != nil {
				t.Errorf("Update: %v", err)
			}
		}
		if (hash != "" && conflicts != writers-1) || (hash == "" && conflicts != 0) {
			t.Errorf("unexpected conflicts: %d", conflicts)
		}
	}
	if got, err := store.Read(doc.Path); err != nil || len(got.Content) != writers+1 {
		t.Fatalf("expected %d successful updates, got %+v, %v", writers+1, got, err)
	}
}
