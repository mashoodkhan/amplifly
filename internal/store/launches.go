package store

import (
	"os"
	"path/filepath"
	"sort"
	"time"

	"amplifly/internal/credits"
	"amplifly/internal/launch"
)

// Launches stores launch reports. FileStore implements it.
type Launches interface {
	SaveLaunch(l *launch.Launch) error
	GetLaunch(id string) (*launch.Launch, bool, error)
	ListLaunches(ownerID string) ([]*launch.Launch, error)
	DeleteLaunch(id string) error
}

func (s *FileStore) SaveLaunch(l *launch.Launch) error {
	p, err := s.path("launches", l.ID)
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

func (s *FileStore) GetLaunch(id string) (*launch.Launch, bool, error) {
	p, err := s.path("launches", id)
	if err != nil {
		return nil, false, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var l launch.Launch
	ok, err := readJSON(p, &l)
	if !ok || err != nil {
		return nil, ok, err
	}
	return &l, true, nil
}

// ListLaunches returns the owner's launch reports, newest first.
func (s *FileStore) ListLaunches(ownerID string) ([]*launch.Launch, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	files, _ := filepath.Glob(filepath.Join(s.dir, "launches", "*.json"))
	var out []*launch.Launch
	for _, f := range files {
		var l launch.Launch
		if ok, err := readJSON(f, &l); err == nil && ok && l.OwnerID == ownerID {
			out = append(out, &l)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *FileStore) DeleteLaunch(id string) error {
	p, err := s.path("launches", id)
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

// RefundLaunchCredits gives back n of the credits a launch report used
// (all of them if n >= what it used) and removes them from the report.
func RefundLaunchCredits(s Store, l *launch.Launch, n int, now time.Time) error {
	cs, ok := s.(Credits)
	if !ok || len(l.CreditsUsed) == 0 || n <= 0 {
		return nil
	}
	back := map[string]int{}
	for id, v := range l.CreditsUsed {
		if n == 0 {
			break
		}
		t := min(v, n)
		back[id] = t
		n -= t
	}
	if err := cs.UpdateCredits(l.OwnerID, func(led *credits.Ledger) error { led.Refund(back, now); return nil }); err != nil {
		return err
	}
	for id, v := range back {
		if l.CreditsUsed[id] -= v; l.CreditsUsed[id] <= 0 {
			delete(l.CreditsUsed, id)
		}
	}
	return nil
}
