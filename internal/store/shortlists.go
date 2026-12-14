package store

import (
	"os"
	"path/filepath"
	"sort"

	"amplifly/internal/finder"
)

// Shortlists stores creator shortlists. FileStore implements it.
type Shortlists interface {
	SaveShortlist(l *finder.Shortlist) error
	GetShortlist(id string) (*finder.Shortlist, bool, error)
	ListShortlists(ownerID string) ([]*finder.Shortlist, error)
	DeleteShortlist(id string) error
}

func (s *FileStore) SaveShortlist(l *finder.Shortlist) error {
	p, err := s.path("shortlists", l.ID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSON(p, l)
}

func (s *FileStore) GetShortlist(id string) (*finder.Shortlist, bool, error) {
	p, err := s.path("shortlists", id)
	if err != nil {
		return nil, false, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var l finder.Shortlist
	ok, err := readJSON(p, &l)
	if !ok || err != nil {
		return nil, ok, err
	}
	return &l, true, nil
}

// ListShortlists returns the owner's shortlists, newest first.
func (s *FileStore) ListShortlists(ownerID string) ([]*finder.Shortlist, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	files, _ := filepath.Glob(filepath.Join(s.dir, "shortlists", "*.json"))
	var out []*finder.Shortlist
	for _, f := range files {
		var l finder.Shortlist
		if ok, err := readJSON(f, &l); err == nil && ok && l.OwnerID == ownerID {
			out = append(out, &l)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *FileStore) DeleteShortlist(id string) error {
	p, err := s.path("shortlists", id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

