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
	ErrInvalidPath   = errors.New("invalid document path")
	ErrNotFound      = errors.New("document not found")
	ErrAlreadyExists = errors.New("document already exists")
	ErrConflict      = errors.New("document was modified concurrently")
	ErrEditNotFound  = errors.New("target text not found")
	ErrEditAmbiguous = errors.New("target text matched multiple times")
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

func (s *Store) fullPath(relPath string) string {
	return filepath.Join(s.rootDir, filepath.FromSlash(relPath))
}

func (s *Store) List(prefix string) ([]DocumentMeta, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	normPrefix := strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(prefix), "\\", "/"), "/")

	var docs []DocumentMeta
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
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(name), ".md") {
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
		docs = append(docs, DocumentMeta{
			Path:      relSlash,
			Title:     extractTitle(relSlash, string(raw)),
			Size:      info.Size(),
			UpdatedAt: info.ModTime().UTC(),
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk docs dir: %w", err)
	}

	sort.Slice(docs, func(i, j int) bool {
		return docs[i].Path < docs[j].Path
	})
	return docs, nil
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
	relPath, err := s.NormalizePath(rawPath)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	doc, err := s.readLocked(relPath)
	if err != nil {
		return nil, err
	}

	count := strings.Count(doc.Content, oldStr)
	if count == 0 {
		return nil, ErrEditNotFound
	}
	if count > 1 && !replaceAll {
		return nil, fmt.Errorf("%w (%d occurrences)", ErrEditAmbiguous, count)
	}

	var updated string
	if replaceAll {
		updated = strings.ReplaceAll(doc.Content, oldStr, newStr)
	} else {
		updated = strings.Replace(doc.Content, oldStr, newStr, 1)
	}

	if err := s.writeAtomicLocked(s.fullPath(relPath), []byte(updated)); err != nil {
		return nil, err
	}
	return s.readLocked(relPath)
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
	}, nil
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
