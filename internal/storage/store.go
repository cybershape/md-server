package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidPath    = errors.New("invalid document path")
	ErrNotFound       = errors.New("document not found")
	ErrAlreadyExists  = errors.New("document already exists")
	ErrConflict       = errors.New("document was modified concurrently")
	ErrEditNotFound   = errors.New("target text not found")
	ErrEditAmbiguous  = errors.New("target text matched multiple times")
	ErrFolderNotEmpty = errors.New("folder is not empty")
)

type DocumentMeta struct {
	Path      string    `json:"path"`
	Title     string    `json:"title"`
	Size      int64     `json:"size"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Document struct {
	DocumentMeta
	Content string `json:"content"`
	Hash    string `json:"hash"`
}

type Store struct {
	rootDir string
	mu      sync.RWMutex
}

func New(rootDir string) (*Store, error) {
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("resolve docs dir: %w", err)
	}
	if err := os.MkdirAll(absRoot, 0o755); err != nil {
		return nil, fmt.Errorf("create docs dir: %w", err)
	}
	return &Store{rootDir: filepath.Clean(absRoot)}, nil
}

func (s *Store) RootDir() string {
	return s.rootDir
}

func (s *Store) NormalizePath(raw string) (string, error) {
	cleaned := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	cleaned = strings.TrimLeft(cleaned, "/")
	if cleaned == "" || strings.ContainsRune(cleaned, '\x00') {
		return "", ErrInvalidPath
	}
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == ".." {
			return "", ErrInvalidPath
		}
	}
	cleaned = path.Clean(cleaned)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", ErrInvalidPath
	}
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return "", ErrInvalidPath
		}
	}
	if !strings.HasSuffix(strings.ToLower(cleaned), ".md") {
		return "", fmt.Errorf("%w: must end with .md", ErrInvalidPath)
	}

	absTarget := filepath.Join(s.rootDir, filepath.FromSlash(cleaned))
	rel, err := filepath.Rel(s.rootDir, absTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", ErrInvalidPath
	}
	return cleaned, nil
}

// NormalizeFolderPath validates a folder path relative to the docs root.
// Unlike NormalizePath it does not require a file extension, but it still
// rejects absolute paths, "." / ".." segments, hidden segments and any path
// that would escape the docs root. The root itself is not a valid folder.
func (s *Store) NormalizeFolderPath(raw string) (string, error) {
	cleaned := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	cleaned = strings.Trim(cleaned, "/")
	if cleaned == "" || strings.ContainsRune(cleaned, '\x00') {
		return "", fmt.Errorf("%w: folder path is empty", ErrInvalidPath)
	}
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == ".." {
			return "", ErrInvalidPath
		}
	}
	cleaned = path.Clean(cleaned)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", ErrInvalidPath
	}
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return "", fmt.Errorf("%w: invalid folder segment %q", ErrInvalidPath, seg)
		}
	}

	absTarget := filepath.Join(s.rootDir, filepath.FromSlash(cleaned))
	rel, err := filepath.Rel(s.rootDir, absTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", ErrInvalidPath
	}
	return cleaned, nil
}

func (s *Store) fullPath(relPath string) string {
	return filepath.Join(s.rootDir, filepath.FromSlash(relPath))
}

func (s *Store) List(prefix string) ([]DocumentMeta, error) {
	var docs []DocumentMeta
	err := s.WalkDocuments(prefix, func(doc DocumentMeta, _ string) error {
		docs = append(docs, doc)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(docs, func(i, j int) bool {
		return docs[i].Path < docs[j].Path
	})
	return docs, nil
}

func (s *Store) WalkDocuments(prefix string, visit func(DocumentMeta, string) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	normPrefix := strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(prefix), "\\", "/"), "/")

	err := filepath.WalkDir(s.rootDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == s.rootDir {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if normPrefix != "" {
				rel, err := filepath.Rel(s.rootDir, p)
				if err != nil {
					return err
				}
				dir := filepath.ToSlash(rel) + "/"
				if !strings.HasPrefix(normPrefix, dir) && !strings.HasPrefix(dir, normPrefix) {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(strings.ToLower(name), ".md") {
			return nil
		}

		rel, err := filepath.Rel(s.rootDir, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if normPrefix != "" && !strings.HasPrefix(relSlash, normPrefix) {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		content := string(raw)
		return visit(DocumentMeta{
			Path:      relSlash,
			Title:     extractTitle(relSlash, content),
			Size:      info.Size(),
			UpdatedAt: info.ModTime().UTC(),
		}, content)
	})
	if err != nil {
		return fmt.Errorf("walk docs dir: %w", err)
	}
	return nil
}

func (s *Store) ListFolders(prefix string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	normPrefix := strings.Trim(strings.ReplaceAll(strings.TrimSpace(prefix), "\\", "/"), "/")

	folderSet := make(map[string]struct{})
	err := filepath.WalkDir(s.rootDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == s.rootDir {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(strings.ToLower(name), ".md") {
			return nil
		}

		rel, err := filepath.Rel(s.rootDir, p)
		if err != nil {
			return err
		}
		for folder := path.Dir(filepath.ToSlash(rel)); folder != "."; folder = path.Dir(folder) {
			if normPrefix != "" && folder != normPrefix && !strings.HasPrefix(folder, normPrefix+"/") {
				break
			}
			folderSet[folder] = struct{}{}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk docs folders: %w", err)
	}

	var folders []string
	for folder := range folderSet {
		folders = append(folders, folder)
	}
	sort.Strings(folders)
	return folders, nil
}

// ListAllFolders returns every non-hidden folder below the docs root,
// including folders that contain no Markdown document yet.
func (s *Store) ListAllFolders() ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var folders []string
	err := filepath.WalkDir(s.rootDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == s.rootDir {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(s.rootDir, p)
		if err != nil {
			return err
		}
		folders = append(folders, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk docs folders: %w", err)
	}

	sort.Strings(folders)
	return folders, nil
}

// CreateFolder creates a folder (including missing parents) below the docs
// root. It reports ErrAlreadyExists when the folder is already present.
func (s *Store) CreateFolder(rawPath string) (string, error) {
	relPath, err := s.NormalizeFolderPath(rawPath)
	if err != nil {
		return "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	root, err := os.OpenRoot(s.rootDir)
	if err != nil {
		return "", err
	}
	defer root.Close()

	dirPath := filepath.FromSlash(relPath)
	if info, err := root.Lstat(dirPath); err == nil {
		if info.IsDir() {
			return "", ErrAlreadyExists
		}
		return "", fmt.Errorf("%w: %q is not a folder", ErrInvalidPath, relPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	if err := root.MkdirAll(dirPath, 0o755); err != nil {
		return "", fmt.Errorf("create folder: %w", err)
	}
	return relPath, nil
}

// MoveFolder renames a folder, creating missing destination parents. It
// rejects moving a folder into itself or one of its own descendants.
func (s *Store) MoveFolder(rawSource, rawDestination string) (string, error) {
	source, err := s.NormalizeFolderPath(rawSource)
	if err != nil {
		return "", fmt.Errorf("source path: %w", err)
	}
	destination, err := s.NormalizeFolderPath(rawDestination)
	if err != nil {
		return "", fmt.Errorf("destination path: %w", err)
	}
	if source == destination {
		return "", ErrAlreadyExists
	}
	if strings.HasPrefix(destination, source+"/") {
		return "", fmt.Errorf("%w: cannot move a folder into itself", ErrInvalidPath)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	root, err := os.OpenRoot(s.rootDir)
	if err != nil {
		return "", err
	}
	defer root.Close()

	sourcePath := filepath.FromSlash(source)
	destinationPath := filepath.FromSlash(destination)

	info, err := root.Lstat(sourcePath)
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("source path: %w: must be a folder", ErrInvalidPath)
	}
	if _, err := root.Lstat(destinationPath); err == nil {
		return "", ErrAlreadyExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	if err := root.MkdirAll(filepath.Dir(destinationPath), 0o755); err != nil {
		return "", fmt.Errorf("create parent dir: %w", err)
	}
	if err := root.Rename(sourcePath, destinationPath); err != nil {
		return "", fmt.Errorf("move folder: %w", err)
	}
	return destination, nil
}

// ListFolderDocs returns the relative paths of all Markdown documents stored
// below rawFolder (recursively).
func (s *Store) ListFolderDocs(rawFolder string) ([]string, error) {
	relFolder, err := s.NormalizeFolderPath(rawFolder)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	var docs []string
	err = filepath.WalkDir(s.fullPath(relFolder), func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, os.ErrNotExist) {
				return ErrNotFound
			}
			return walkErr
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			return nil
		}
		rel, err := filepath.Rel(s.rootDir, p)
		if err != nil {
			return err
		}
		docs = append(docs, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("walk folder docs: %w", err)
	}

	sort.Strings(docs)
	return docs, nil
}

// DeleteFolder removes a folder and everything below it. It reports
// ErrFolderNotEmpty unless recursive is true.
func (s *Store) DeleteFolder(rawPath string, recursive bool) error {
	relPath, err := s.NormalizeFolderPath(rawPath)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	root, err := os.OpenRoot(s.rootDir)
	if err != nil {
		return err
	}
	defer root.Close()

	dirPath := filepath.FromSlash(relPath)
	info, err := root.Lstat(dirPath)
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: must be a folder", ErrInvalidPath)
	}

	if !recursive {
		entries, err := root.Open(dirPath)
		if err != nil {
			return err
		}
		names, err := entries.Readdirnames(-1)
		_ = entries.Close()
		if err != nil {
			return err
		}
		if len(names) > 0 {
			return ErrFolderNotEmpty
		}
	}

	if err := root.RemoveAll(dirPath); err != nil {
		return fmt.Errorf("delete folder: %w", err)
	}
	return nil
}

func (s *Store) Read(rawPath string) (*Document, error) {
	relPath, err := s.NormalizePath(rawPath)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.readLocked(relPath)
}

func (s *Store) Create(rawPath, content string) (*Document, error) {
	relPath, err := s.NormalizePath(rawPath)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	fp := s.fullPath(relPath)
	if _, err := os.Stat(fp); err == nil {
		return nil, ErrAlreadyExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	if err := s.writeAtomicLocked(fp, []byte(content)); err != nil {
		return nil, err
	}
	return s.readLocked(relPath)
}

func (s *Store) Save(rawPath, content, expectedHash string) (*Document, error) {
	relPath, err := s.NormalizePath(rawPath)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	fp := s.fullPath(relPath)
	if expectedHash != "" {
		existing, err := s.readLocked(relPath)
		if err != nil {
			return nil, err
		}
		if existing.Hash != expectedHash {
			return nil, ErrConflict
		}
	}

	if err := s.writeAtomicLocked(fp, []byte(content)); err != nil {
		return nil, err
	}
	return s.readLocked(relPath)
}

func (s *Store) Edit(rawPath, oldStr, newStr string, replaceAll bool) (*Document, error) {
	if oldStr == "" {
		return nil, fmt.Errorf("%w: old_string must not be empty", ErrEditNotFound)
	}
	return s.Update(rawPath, "", func(content string) (string, error) {
		count := strings.Count(content, oldStr)
		if count == 0 {
			return "", ErrEditNotFound
		}
		if count > 1 && !replaceAll {
			return "", fmt.Errorf("%w (%d occurrences)", ErrEditAmbiguous, count)
		}
		return strings.ReplaceAll(content, oldStr, newStr), nil
	})
}

func (s *Store) Move(rawSource, rawDestination string) (*Document, error) {
	source, err := s.NormalizePath(rawSource)
	if err != nil {
		return nil, fmt.Errorf("source path: %w", err)
	}
	destination, err := s.NormalizePath(rawDestination)
	if err != nil {
		return nil, fmt.Errorf("destination path: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	root, err := os.OpenRoot(s.rootDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	sourcePath := filepath.FromSlash(source)
	destinationPath := filepath.FromSlash(destination)
	info, err := root.Lstat(sourcePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("source path: %w: must be a regular file", ErrInvalidPath)
	}
	if _, err := root.Lstat(destinationPath); err == nil {
		return nil, ErrAlreadyExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	raw, err := root.ReadFile(sourcePath)
	if err != nil {
		return nil, err
	}
	if err := root.MkdirAll(filepath.Dir(destinationPath), 0o755); err != nil {
		return nil, fmt.Errorf("create parent dir: %w", err)
	}
	if err := root.Rename(sourcePath, destinationPath); err != nil {
		return nil, fmt.Errorf("move document: %w", err)
	}
	return documentFromFile(destination, info, raw), nil
}

func (s *Store) Delete(rawPath string) error {
	relPath, err := s.NormalizePath(rawPath)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	fp := s.fullPath(relPath)
	if err := os.Remove(fp); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}
	s.pruneEmptyParentsLocked(filepath.Dir(fp))
	return nil
}

func (s *Store) readLocked(relPath string) (*Document, error) {
	fp := s.fullPath(relPath)
	info, err := os.Stat(fp)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if info.IsDir() {
		return nil, ErrInvalidPath
	}

	raw, err := os.ReadFile(fp)
	if err != nil {
		return nil, err
	}
	return documentFromFile(relPath, info, raw), nil
}

func documentFromFile(relPath string, info fs.FileInfo, raw []byte) *Document {
	content := string(raw)
	sum := sha256.Sum256(raw)

	return &Document{
		DocumentMeta: DocumentMeta{
			Path:      relPath,
			Title:     extractTitle(relPath, content),
			Size:      info.Size(),
			UpdatedAt: info.ModTime().UTC(),
		},
		Content: content,
		Hash:    hex.EncodeToString(sum[:]),
	}
}

func (s *Store) writeAtomicLocked(targetPath string, data []byte) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create parent dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".md-server-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	cleanup = false
	return nil
}

func (s *Store) pruneEmptyParentsLocked(dir string) {
	for dir != s.rootDir && strings.HasPrefix(dir, s.rootDir+string(os.PathSeparator)) {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) > 0 {
			return
		}
		if err := os.Remove(dir); err != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}

func extractTitle(relPath, content string) string {
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# ") {
			title := strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
			if title != "" {
				return title
			}
		}
	}
	base := path.Base(relPath)
	return strings.TrimSuffix(base, path.Ext(base))
}
