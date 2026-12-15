// Package store persists users, reports and the cached niche scans.
//
// FileStore keeps one JSON file per record. It is enough for the MVP and the
// first few hundred users. The Store interface is what the rest of the app
// uses, so swapping in Postgres later (see migrations/001_init.sql) does not
// touch any other package.
package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"amplifly/internal/model"
	"amplifly/internal/plans"
	"amplifly/internal/report"
)

type ReportMeta struct {
	ID          string    `json:"id"`
	WindowKey   string    `json:"window_key"`
	WindowLabel string    `json:"window_label"`
	Partial     bool      `json:"partial"`
	GeneratedAt time.Time `json:"generated_at"`
	Headline    string    `json:"headline"`
	Kind        string    `json:"kind,omitempty"`
}

type Store interface {
	UpsertUser(u model.User) error
	GetUser(id string) (model.User, bool, error)
	ListUsers() ([]model.User, error)

	SaveReport(r *report.Report) error
	GetReport(id string) (*report.Report, bool, error)
	ListReports(userID string) ([]ReportMeta, error)
	// LastWeekly returns the newest non-partial report, used for week-over-week deltas.
	LastWeekly(userID string) (*report.Report, bool, error)
	HasWindow(userID, key string) bool
	// DeleteUser removes the user and all their reports.
	DeleteUser(id string) error
	// CountSignupReportsSince counts first (partial) reports made since t, across all users.
	CountSignupReportsSince(t time.Time) int

	GetNiche(niche, week string) ([]string, bool)
	SaveNiche(niche, week string, trends []string) error
}

type FileStore struct {
	dir string
	mu  sync.RWMutex
}

func NewFileStore(dir string) (*FileStore, error) {
	for _, sub := range []string{"users", "reports", "niche"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			return nil, err
		}
	}
	return &FileStore{dir: dir}, nil
}

var safeID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

func (s *FileStore) path(kind, id string) (string, error) {
	if !safeID.MatchString(id) {
		return "", errors.New("store: invalid id")
	}
	return filepath.Join(s.dir, kind, id+".json"), nil
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path) // atomic on the same filesystem
}

func readJSON(path string, v any) (bool, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(b, v)
}

func (s *FileStore) UpsertUser(u model.User) error {
	p, err := s.path("users", u.ID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSON(p, u)
}

func (s *FileStore) GetUser(id string) (model.User, bool, error) {
	var u model.User
	p, err := s.path("users", id)
	if err != nil {
		return u, false, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	ok, err := readJSON(p, &u)
	return u, ok, err
}

func (s *FileStore) ListUsers() ([]model.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	files, err := filepath.Glob(filepath.Join(s.dir, "users", "*.json"))
	if err != nil {
		return nil, err
	}
	var out []model.User
	for _, f := range files {
		var u model.User
		if ok, err := readJSON(f, &u); err == nil && ok {
			out = append(out, u)
		}
	}
	return out, nil
}

func (s *FileStore) SaveReport(r *report.Report) error {
	p, err := s.path("reports", r.ID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSON(p, r)
}

func (s *FileStore) GetReport(id string) (*report.Report, bool, error) {
	p, err := s.path("reports", id)
	if err != nil {
		return nil, false, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var r report.Report
	ok, err := readJSON(p, &r)
	if !ok || err != nil {
		return nil, ok, err
	}
	return &r, true, nil
}

func (s *FileStore) userReports(userID string) ([]*report.Report, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	files, err := filepath.Glob(filepath.Join(s.dir, "reports", "*.json"))
	if err != nil {
		return nil, err
	}
	var out []*report.Report
	for _, f := range files {
		if strings.HasSuffix(f, ".tmp") {
			continue
		}
		var r report.Report
		if ok, err := readJSON(f, &r); err == nil && ok && r.UserID == userID {
			rr := r
			out = append(out, &rr)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GeneratedAt.After(out[j].GeneratedAt) })
	return out, nil
}

func (s *FileStore) ListReports(userID string) ([]ReportMeta, error) {
	rs, err := s.userReports(userID)
	if err != nil {
		return nil, err
	}
	var out []ReportMeta
	for _, r := range rs {
		out = append(out, ReportMeta{ID: r.ID, WindowKey: r.WindowKey, WindowLabel: r.WindowLabel,
			Partial: r.Partial, GeneratedAt: r.GeneratedAt, Headline: r.Insights.Headline, Kind: r.Kind})
	}
	return out, nil
}

func (s *FileStore) LastWeekly(userID string) (*report.Report, bool, error) {
	rs, err := s.userReports(userID)
	if err != nil {
		return nil, false, err
	}
	for _, r := range rs {
		if !r.Partial && r.Kind == "" {
			return r, true, nil
		}
	}
	return nil, false, nil
}

func (s *FileStore) HasWindow(userID, key string) bool {
	rs, err := s.userReports(userID)
	if err != nil {
		return false
	}
	for _, r := range rs {
		if r.WindowKey == key {
			return true
		}
	}
	return false
}

func nicheID(niche, week string) string {
	n := strings.ToLower(regexp.MustCompile(`[^a-zA-Z0-9]+`).ReplaceAllString(niche, "-"))
	return strings.Trim(n, "-") + "_" + week
}

func (s *FileStore) GetNiche(niche, week string) ([]string, bool) {
	p, err := s.path("niche", nicheID(niche, week))
	if err != nil {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var t []string
	ok, err := readJSON(p, &t)
	return t, ok && err == nil
}

func (s *FileStore) SaveNiche(niche, week string, trends []string) error {
	p, err := s.path("niche", nicheID(niche, week))
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSON(p, trends)
}

func (s *FileStore) CountSignupReportsSince(t time.Time) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	files, _ := filepath.Glob(filepath.Join(s.dir, "reports", "*.json"))
	n := 0
	for _, f := range files {
		var r struct {
			Partial     bool      `json:"partial"`
			GeneratedAt time.Time `json:"generated_at"`
		}
		if ok, err := readJSON(f, &r); err == nil && ok && r.Partial && !r.GeneratedAt.Before(t) {
			n++
		}
	}
	return n
}

func (s *FileStore) DeleteUser(id string) error {
	rs, err := s.userReports(id)
	if err != nil {
		return err
	}
	if err := s.deleteOwnerCampaigns(id); err != nil {
		return err
	}
	if ps, _ := s.ListPlans(id); len(ps) > 0 {
		for _, p := range ps {
			var codes []string
			for _, c := range p.Creators {
				codes = append(codes, c.Code)
				if c.DraftToken != "" {
					codes = append(codes, "d_"+c.DraftToken)
				}
			}
			s.DropTracks(codes)
			if err := s.DeletePlan(p.ID); err != nil {
				return err
			}
		}
	}
	if fs, _ := s.ListShortlists(id); len(fs) > 0 {
		for _, f := range fs {
			if err := s.DeleteShortlist(f.ID); err != nil {
				return err
			}
		}
	}
	if ls, _ := s.ListLaunches(id); len(ls) > 0 {
		for _, l := range ls {
			if err := s.DeleteLaunch(l.ID); err != nil {
				return err
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.deleteCreditsLocked(id); err != nil {
		return err
	}
	for _, r := range rs {
		if p, err := s.path("reports", r.ID); err == nil {
			if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	p, err := s.path("users", id)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// PlanFor returns the plan an X account has right now, following the Agency
// owner for accounts that were added by one.
func PlanFor(s Store, u model.User, now time.Time) string {
	if u.OwnerID == "" {
		return plans.Effective(u, now)
	}
	owner, ok, err := s.GetUser(u.OwnerID)
	if err != nil || !ok {
		return plans.ForAccount(u, nil, now)
	}
	return plans.ForAccount(u, &owner, now)
}

// Linked returns the X accounts an Agency customer added, oldest first.
func Linked(s Store, ownerID string) []model.User {
	users, err := s.ListUsers()
	if err != nil {
		return nil
	}
	var out []model.User
	for _, u := range users {
		if u.OwnerID == ownerID && u.ID != ownerID {
			out = append(out, u)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}
