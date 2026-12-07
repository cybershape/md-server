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

func TestStoreMove(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	original, err := store.Create("drafts/before.md", "Without a heading\n")
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		source, destination string
		wantErr             error
	}{
		{"../before.md", "archive/after.md", ErrInvalidPath},
		{"drafts/before.md", "archive/../after.md", ErrInvalidPath},
		{"drafts/before.md", "archive/after.txt", ErrInvalidPath},
		{"drafts/missing.md", "archive/after.md", ErrNotFound},
		{"drafts/before.md", "drafts/./before.md", ErrAlreadyExists},
	} {
		if _, err := store.Move(tc.source, tc.destination); !errors.Is(err, tc.wantErr) {
			t.Errorf("Move(%q, %q) = %v, want %v", tc.source, tc.destination, err, tc.wantErr)
		}
	}

	moved, err := store.Move("drafts/before.md", "archive/nested/after.md")
	if err != nil {
		t.Fatal(err)
	}
	if moved.Path != "archive/nested/after.md" || moved.Title != "after" || moved.Content != original.Content || moved.Hash != original.Hash || !moved.UpdatedAt.Equal(original.UpdatedAt) {
		t.Fatalf("moved document = %+v, original = %+v", moved, original)
	}
	if _, err := os.Stat(filepath.Join(store.RootDir(), "drafts")); err != nil {
		t.Fatalf("source directory was not preserved: %v", err)
	}
}

func TestStoreMoveBlocksSymlinkEscape(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	outsideDoc := filepath.Join(outside, "outside.md")
	if err := os.WriteFile(outsideDoc, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(store.RootDir(), "external")); err != nil {
		t.Skipf("cannot create directory symlink: %v", err)
	}
	if _, err := store.Create("inside.md", "inside"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Move("external/outside.md", "archive/outside.md"); err == nil {
		t.Fatal("Move accepted an out-of-root source path")
	}
	if _, err := store.Move("inside.md", "external/new/inside.md"); err == nil {
		t.Fatal("Move accepted an out-of-root destination path")
	}
	if _, err := os.Stat(outsideDoc); err != nil {
		t.Fatalf("out-of-root source changed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("out-of-root destination parent: got %v, want not exist", err)
	}
	if _, err := store.Read("inside.md"); err != nil {
		t.Fatalf("source changed after rejected move: %v", err)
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

func TestStoreListAllFoldersIncludesEmptyFolders(t *testing.T) {
	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if _, err := store.Create("notes/daily/2026.md", "# Daily\n"); err != nil {
		t.Fatalf("Create nested: %v", err)
	}
	for _, rel := range []string{"empty/sub", "notes/empty"} {
		if err := os.MkdirAll(filepath.Join(root, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "hidden-only", ".private"), 0o755); err != nil {
		t.Fatal(err)
	}

	folders, err := store.ListAllFolders()
	if err != nil {
		t.Fatalf("ListAllFolders: %v", err)
	}
	// "hidden-only" itself is visible, but its ".private" child is skipped.
	want := []string{"empty", "empty/sub", "hidden-only", "notes", "notes/daily", "notes/empty"}
	if !reflect.DeepEqual(folders, want) {
		t.Fatalf("ListAllFolders() = %v, want %v", folders, want)
	}
}

func TestStoreCreateFolder(t *testing.T) {
	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	for _, p := range []string{"", "/", "..", "../escape", "notes/../other", ".hidden", "notes/.private"} {
		if _, err := store.CreateFolder(p); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("CreateFolder(%q) = %v, want ErrInvalidPath", p, err)
		}
	}

	created, err := store.CreateFolder("/notes/daily/")
	if err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	if created != "notes/daily" {
		t.Fatalf("CreateFolder returned %q, want %q", created, "notes/daily")
	}
	if info, err := os.Stat(filepath.Join(root, "notes", "daily")); err != nil || !info.IsDir() {
		t.Fatalf("folder was not created on disk: %v", err)
	}

	if _, err := store.CreateFolder("notes/daily"); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists for existing folder, got %v", err)
	}

	if _, err := store.Create("plain.md", "# Plain\n"); err != nil {
		t.Fatalf("Create plain.md: %v", err)
	}
	if _, err := store.CreateFolder("plain.md"); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("expected ErrInvalidPath when a file occupies the path, got %v", err)
	}
}

func TestStoreMoveFolder(t *testing.T) {
	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if _, err := store.Create("drafts/nested/before.md", "# Before\n"); err != nil {
		t.Fatalf("Create nested: %v", err)
	}
	if _, err := store.Create("drafts/top.md", "# Top\n"); err != nil {
		t.Fatalf("Create top: %v", err)
	}

	for _, tc := range []struct {
		source, destination string
		wantErr             error
	}{
		{"missing", "archive", ErrNotFound},
		{"drafts", "drafts", ErrAlreadyExists},
		{"drafts", "drafts/nested/inner", ErrInvalidPath},
		{"drafts/nested/before.md", "archive", ErrInvalidPath},
	} {
		if _, err := store.MoveFolder(tc.source, tc.destination); !errors.Is(err, tc.wantErr) {
			t.Errorf("MoveFolder(%q, %q) = %v, want %v", tc.source, tc.destination, err, tc.wantErr)
		}
	}

	moved, err := store.MoveFolder("drafts", "archive/deep")
	if err != nil {
		t.Fatalf("MoveFolder: %v", err)
	}
	if moved != "archive/deep" {
		t.Fatalf("MoveFolder returned %q, want %q", moved, "archive/deep")
	}
	for _, rel := range []string{"archive/deep/top.md", "archive/deep/nested/before.md"} {
		if _, err := store.Read(rel); err != nil {
			t.Fatalf("expected %s to exist after folder move: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "drafts")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source folder still present: %v", err)
	}
}

func TestStoreDeleteFolder(t *testing.T) {
	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if _, err := store.Create("notes/daily/2026.md", "# Daily\n"); err != nil {
		t.Fatalf("Create nested: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	docs, err := store.ListFolderDocs("notes")
	if err != nil {
		t.Fatalf("ListFolderDocs: %v", err)
	}
	if !reflect.DeepEqual(docs, []string{"notes/daily/2026.md"}) {
		t.Fatalf("ListFolderDocs(notes) = %v", docs)
	}
	if _, err := store.ListFolderDocs("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ListFolderDocs(missing) = %v, want ErrNotFound", err)
	}

	if err := store.DeleteFolder("notes", false); !errors.Is(err, ErrFolderNotEmpty) {
		t.Fatalf("expected ErrFolderNotEmpty, got %v", err)
	}
	if err := store.DeleteFolder("empty", false); err != nil {
		t.Fatalf("DeleteFolder(empty): %v", err)
	}
	if err := store.DeleteFolder("empty", false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing folder, got %v", err)
	}
	if err := store.DeleteFolder("notes/daily/2026.md", true); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("expected ErrInvalidPath for a file path, got %v", err)
	}

	if err := store.DeleteFolder("notes", true); err != nil {
		t.Fatalf("DeleteFolder recursive: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "notes")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("folder was not removed: %v", err)
	}
}

func TestStoreFolderOperationsBlockSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "outside.md"), []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "external")); err != nil {
		t.Skipf("cannot create directory symlink: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "inside"), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := store.MoveFolder("inside", "external/moved"); err == nil {
		t.Fatal("MoveFolder accepted an out-of-root destination")
	}
	if err := store.DeleteFolder("external", true); err == nil {
		t.Fatal("DeleteFolder accepted an out-of-root source")
	}
	if _, err := os.Stat(filepath.Join(outside, "outside.md")); err != nil {
		t.Fatalf("out-of-root file changed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "moved")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("out-of-root destination was created: %v", err)
	}
}
