package storage

func (s *Store) Update(rawPath, expectedHash string, update func(string) (string, error)) (*Document, error) {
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
	if expectedHash != "" && doc.Hash != expectedHash {
		return nil, ErrConflict
	}
	updated, err := update(doc.Content)
	if err != nil {
		return nil, err
	}
	if err := s.writeAtomicLocked(s.fullPath(relPath), []byte(updated)); err != nil {
		return nil, err
	}
	return s.readLocked(relPath)
}
