package storage

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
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

func TestStoreListFolders(t *testing.T) {
	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if _, err := store.Create("root.md", "# Root\n"); err != nil {
		t.Fatalf("Create root.md: %v", err)
	}
	if _, err := store.Create("notes/daily/2026.md", "# Daily\n"); err != nil {
		t.Fatalf("Create nested: %v", err)
	}
	if _, err := store.Create("notes-archive/old.md", "# Old\n"); err != nil {
		t.Fatalf("Create archive: %v", err)
	}
	for _, rel := range []string{"empty/sub", "notes/empty"} {
		if err := os.MkdirAll(filepath.Join(root, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range []string{"assets/readme.txt", "hidden-only/.draft.md", "hidden-only/.private/draft.md"} {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("not a listed document"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	folders, err := store.ListFolders("")
	if err != nil {
		t.Fatalf("ListFolders: %v", err)
	}
	wantAll := []string{"notes", "notes-archive", "notes/daily"}
	if !reflect.DeepEqual(folders, wantAll) {
		t.Fatalf("ListFolders(\"\") = %v, want %v", folders, wantAll)
	}

	filtered, err := store.ListFolders("notes/")
	if err != nil {
		t.Fatalf("ListFolders(notes/): %v", err)
	}
	wantFiltered := []string{"notes", "notes/daily"}
	if !reflect.DeepEqual(filtered, wantFiltered) {
		t.Fatalf("ListFolders(\"notes/\") = %v, want %v", filtered, wantFiltered)
	}

	if empty, err := store.ListFolders("notes/empty"); err != nil || len(empty) != 0 {
		t.Fatalf("ListFolders(\"notes/empty\") = %v, %v; want no folders", empty, err)
	}
}
