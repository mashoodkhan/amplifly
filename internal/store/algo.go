package store

import (
	"path/filepath"

	"amplifly/internal/algo"
)

// Algo stores what we know about X's algorithm. FileStore implements it.
type Algo interface {
	AlgoState() algo.State
	SaveAlgo(algo.State) error
}

func (s *FileStore) algoPath() string { return filepath.Join(s.dir, "algo.json") }

// AlgoState returns the stored state, or the built-in seed on first run.
func (s *FileStore) AlgoState() algo.State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var st algo.State
	if ok, err := readJSON(s.algoPath(), &st); !ok || err != nil {
		return algo.Seed()
	}
	return st
}

func (s *FileStore) SaveAlgo(st algo.State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSON(s.algoPath(), st)
}

// AlgoFor returns the algorithm state from any store (seed if unsupported).
func AlgoFor(s Store) algo.State {
	if a, ok := s.(Algo); ok {
		return a.AlgoState()
	}
	return algo.Seed()
}
