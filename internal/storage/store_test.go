package storage

import (
	"errors"
	"testing"
)

func TestStoreCRUDAndPathSafety(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	invalidPaths := []string{"", "../secret.md", "/etc/passwd", "notes/file.txt", ".hidden/a.md", "a/../b.md"}
	for _, p := range invalidPaths {
		if _, err := store.NormalizePath(p); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("expected ErrInvalidPath for %q, got %v", p, err)
		}
	}

	doc, err := store.Create("notes/hello.md", "# Hello\n\nWorld\n")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if doc.Title != "Hello" || doc.Path != "notes/hello.md" || doc.Hash == "" {
		t.Fatalf("unexpected created doc: %+v", doc)
	}

	if _, err := store.Create("notes/hello.md", "dup"); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists, got %v", err)
	}

	if _, err := store.Save("notes/hello.md", "# Updated", "wrong-hash"); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}

	updated, err := store.Edit("notes/hello.md", "World", "Zvec", false)
	if err != nil {
		t.Fatalf("Edit: %v", err)
	}
	if updated.Content != "# Hello\n\nZvec\n" {
		t.Fatalf("unexpected edited content: %q", updated.Content)
	}

	docs, err := store.List("notes/")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(docs) != 1 || docs[0].Path != "notes/hello.md" {
		t.Fatalf("unexpected list: %+v", docs)
	}

	if err := store.Delete("notes/hello.md"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Read("notes/hello.md"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}
