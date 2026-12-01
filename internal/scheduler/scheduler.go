// Package scheduler sends weekly reports every Friday at the user's local send hour.
package scheduler

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"amplifly/internal/model"
	"amplifly/internal/pipeline"
	"amplifly/internal/plans"
	"amplifly/internal/store"
	"amplifly/internal/window"
)

type Scheduler struct {
	Store       store.Store
	Runner      *pipeline.Runner
	SendHour    int
	Interval    time.Duration // how often to check, e.g. 5m
	Concurrency int
	Log         *slog.Logger

	mu       sync.Mutex
	attempts map[string]time.Time // user+window -> last failed attempt
}

// Start runs until ctx is cancelled.
func (s *Scheduler) Start(ctx context.Context) {
	s.attempts = map[string]time.Time{}
	if s.Interval == 0 {
		s.Interval = 5 * time.Minute
	}
	if s.Concurrency == 0 {
		s.Concurrency = 4
	}
	t := time.NewTicker(s.Interval)
	defer t.Stop()
	s.tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.tick(ctx)
		}
	}
}

func (s *Scheduler) tick(ctx context.Context) {
	users, err := s.Store.ListUsers()
	if err != nil {
		s.Log.Error("list users", "err", err)
		return
	}
	now := time.Now()
	sem := make(chan struct{}, s.Concurrency)
	var wg sync.WaitGroup
	for _, u := range users {
		if !plans.Get(store.PlanFor(s.Store, u, now)).WeeklyReports {
			continue
		}
		loc, err := time.LoadLocation(u.Timezone)
		if err != nil {
			loc = time.UTC
		}
		w, due := window.DueForWeekly(now, loc, s.SendHour, func(key string) bool { return s.Store.HasWindow(u.ID, key) })
		if !due || !s.shouldTry(u.ID, w, now) {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(u model.User, w model.Window) {
			defer wg.Done()
			defer func() { <-sem }()
			rctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
			defer cancel()
			if _, err := s.Runner.Run(rctx, u.ID, w); err != nil {
				s.Log.Error("weekly report failed, will retry in 1h", "user", u.Username, "window", w.Key, "err", err)
				s.markFailed(u.ID, w, time.Now())
			}
		}(u, w)
	}
	wg.Wait()
}

// shouldTry backs off for an hour after a failure so a broken token or an API
// outage doesn't hammer X (and your bill) every few minutes.
func (s *Scheduler) shouldTry(userID string, w model.Window, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	last, ok := s.attempts[userID+"|"+w.Key]
	return !ok || now.Sub(last) >= time.Hour
}

func (s *Scheduler) markFailed(userID string, w model.Window, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.attempts[userID+"|"+w.Key] = at
}
