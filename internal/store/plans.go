package store

import (
	"os"
	"path/filepath"
	"sort"

	"amplifly/internal/plan"
)

// Plans stores campaign plans. FileStore implements it.
type Plans interface {
	SavePlan(l *plan.Plan) error
	GetPlan(id string) (*plan.Plan, bool, error)
	ListPlans(ownerID string) ([]*plan.Plan, error)
	DeletePlan(id string) error
}

func (s *FileStore) SavePlan(l *plan.Plan) error {
	p, err := s.path("plans", l.ID)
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

func (s *FileStore) GetPlan(id string) (*plan.Plan, bool, error) {
	p, err := s.path("plans", id)
	if err != nil {
		return nil, false, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var l plan.Plan
	ok, err := readJSON(p, &l)
	if !ok || err != nil {
		return nil, ok, err
	}
	return &l, true, nil
}

// ListPlans returns the owner's plans, newest first.
func (s *FileStore) ListPlans(ownerID string) ([]*plan.Plan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	files, _ := filepath.Glob(filepath.Join(s.dir, "plans", "*.json"))
	var out []*plan.Plan
	for _, f := range files {
		var l plan.Plan
		if ok, err := readJSON(f, &l); err == nil && ok && l.OwnerID == ownerID {
			out = append(out, &l)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *FileStore) DeletePlan(id string) error {
	p, err := s.path("plans", id)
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


// Tracking-link codes point at a plan. One small index file maps code →
// plan id, so a click finds its plan without reading every plan.
type TrackLinks interface {
	SetTrack(code, planID string) error
	TrackPlan(code string) (string, bool)
	DropTracks(codes []string) error
}

func (s *FileStore) trackPath() string { return filepath.Join(s.dir, "tracklinks.json") }

func (s *FileStore) SetTrack(code, planID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := map[string]string{}
	readJSON(s.trackPath(), &m)
	m[code] = planID
	return writeJSON(s.trackPath(), m)
}

func (s *FileStore) TrackPlan(code string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m := map[string]string{}
	readJSON(s.trackPath(), &m)
	id, ok := m[code]
	return id, ok
}

func (s *FileStore) DropTracks(codes []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := map[string]string{}
	readJSON(s.trackPath(), &m)
	for _, c := range codes {
		delete(m, c)
	}
	return writeJSON(s.trackPath(), m)
}
