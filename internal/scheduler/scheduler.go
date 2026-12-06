// Package scheduler sends weekly reports every Friday at the user's local send hour.
//
// It sleeps until the next :00 or :30 (UTC) and only then looks for due reports.
// Half-hour slots are the fewest wake-ups that still hit 9:00 in every timezone,
// including UTC+5:30. A check only reads local data; X is called only for
// reports that are actually due.
package scheduler

import (
	"amplifly/internal/algo"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"amplifly/internal/credits"
	"amplifly/internal/model"
	"amplifly/internal/pipeline"
	"amplifly/internal/plans"
	"amplifly/internal/report"
	"amplifly/internal/store"
	"amplifly/internal/window"
	"amplifly/internal/xapi"
)

type Scheduler struct {
	Store       store.Store
	Runner      *pipeline.Runner
	SendHour    int
	Slot        time.Duration // wake-up slot, default 30m (aligned to the clock)
	Concurrency int
	Log         *slog.Logger
	// TrackAlgo turns on the X algorithm update check (off in tests).
	TrackAlgo bool
	// AlgoFetch reads X's algorithm repo; nil means GitHub.
	AlgoFetch algo.Fetcher

	mu       sync.Mutex
	attempts map[string]time.Time // user+window -> last failed attempt
	warned   map[string]bool      // payer+window -> "out of credits" email sent
}

// errNoCredits means a pay-per-use report was skipped for lack of credits.
var errNoCredits = errors.New("not enough credits")

// Start runs until ctx is cancelled.
func (s *Scheduler) Start(ctx context.Context) {
	s.attempts = map[string]time.Time{}
	if s.Slot == 0 {
		s.Slot = 30 * time.Minute
	}
	if s.Concurrency == 0 {
		s.Concurrency = 4
	}
	s.tick(ctx) // catch up once at startup (e.g. after a deploy during a send slot)
	for {
		t := time.NewTimer(time.Until(NextSlot(time.Now(), s.Slot)))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
			s.tick(ctx)
		}
	}
}

// NextSlot returns the next clock-aligned slot strictly after now
// (e.g. 10:00, 10:30, 11:00 for a 30m slot), plus a few seconds of margin.
func NextSlot(now time.Time, slot time.Duration) time.Time {
	return now.Truncate(slot).Add(slot).Add(5 * time.Second)
}

func (s *Scheduler) tick(ctx context.Context) {
	users, err := s.Store.ListUsers()
	if err != nil {
		s.Log.Error("list users", "err", err)
		return
	}
	now := time.Now()
	if s.TrackAlgo {
		go s.checkAlgo(ctx, now)
	}
	sem := make(chan struct{}, s.Concurrency)
	var wg sync.WaitGroup
	run := func(u model.User, w model.Window, kind string, fn func(context.Context, string, model.Window) (*report.Report, error)) {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			rctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
			defer cancel()
			if _, err := fn(rctx, u.ID, w); err != nil {
				s.Log.Error(kind+" failed, will retry in 1h", "user", u.Username, "window", w.Key, "err", err)
				s.markFailed(u.ID, w, time.Now())
			}
		}()
	}
	if xapi.NoCredits() {
		s.Log.Warn("X credits are used up: skipping this round, reports wait until they're topped up")
		return
	}
	for _, u := range users {
		if u.SignupPending && s.shouldTry(u.ID, model.Window{Key: "signup"}, now) {
			run(u, model.Window{Key: "signup"}, "queued first report", s.runSignup)
		}
		lim := plans.Get(store.PlanFor(s.Store, u, now))
		if !lim.WeeklyReports {
			continue
		}
		loc, err := time.LoadLocation(u.Timezone)
		if err != nil {
			loc = time.UTC
		}
		done := func(key string) bool { return s.Store.HasWindow(u.ID, key) }
		if w, due := window.DueForWeekly(now, loc, s.SendHour, done); due && s.shouldTry(u.ID, w, now) {
			if lim.PayPerUse {
				run(u, w, "weekly report", s.paidRun(u))
			} else {
				run(u, w, "weekly report", s.Runner.Run)
			}
		}
		if !lim.MidWeekCheck {
			continue
		}
		if w, due := window.DueForMidweek(now, loc, s.SendHour, done); due && s.shouldTry(u.ID, w, now) {
			run(u, w, "midweek check", s.Runner.RunMidweek)
		}
	}
	wg.Wait()
}

// runSignup makes a first report that was queued when X credits ran out, then
// clears the queue flag.
func (s *Scheduler) runSignup(ctx context.Context, userID string, _ model.Window) (*report.Report, error) {
	u, ok, err := s.Store.GetUser(userID)
	if err != nil || !ok {
		return nil, err
	}
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		loc = time.UTC
	}
	rep, err := s.Runner.Run(ctx, userID, window.Signup(time.Now(), loc))
	if err != nil && !strings.Contains(err.Error(), "already exists") {
		return nil, err
	}
	if u, ok, gerr := s.Store.GetUser(userID); gerr == nil && ok {
		u.SignupPending = false
		u.FreeReportNote = ""
		if uerr := s.Store.UpsertUser(u); uerr != nil {
			return rep, uerr
		}
	}
	return rep, nil
}

// paidRun runs a pay-per-use weekly report: the paying account (the agency
// owner, or the account itself) is charged plans.CreditsWeeklyReport credits
// first, and gets them back if the report fails. With too few credits nothing
// is read from X and the payer is emailed once for that week.
func (s *Scheduler) paidRun(u model.User) func(context.Context, string, model.Window) (*report.Report, error) {
	return func(ctx context.Context, userID string, w model.Window) (*report.Report, error) {
		payer := u.ID
		if u.OwnerID != "" {
			payer = u.OwnerID
		}
		cs, ok := s.Store.(store.Credits)
		if !ok {
			return nil, errNoCredits
		}
		var used map[string]int
		err := cs.UpdateCredits(payer, func(l *credits.Ledger) error {
			var err error
			used, err = l.Spend(plans.CreditsWeeklyReport, time.Now())
			return err
		})
		if err != nil {
			s.warnNoCredits(ctx, payer, w)
			return nil, errNoCredits
		}
		rep, err := s.Runner.Run(ctx, userID, w)
		if err != nil {
			if rerr := cs.UpdateCredits(payer, func(l *credits.Ledger) error { l.Refund(used, time.Now()); return nil }); rerr != nil {
				s.Log.Error("refund weekly report credits", "payer", payer, "err", rerr)
			}
			return nil, err
		}
		return rep, nil
	}
}

func (s *Scheduler) warnNoCredits(ctx context.Context, payer string, w model.Window) {
	s.mu.Lock()
	if s.warned == nil {
		s.warned = map[string]bool{}
	}
	key := payer + "|" + w.Key
	already := s.warned[key]
	s.warned[key] = true
	s.mu.Unlock()
	if already {
		return
	}
	s.Log.Warn("weekly report paused: out of credits", "payer", payer, "window", w.Key)
	p, ok, _ := s.Store.GetUser(payer)
	if !ok || p.Email == "" || s.Runner == nil || s.Runner.Mailer == nil {
		return
	}
	body := `<p>Your Amplifly credits have run out, so this week's client reports are paused.</p>
<p>Each account's weekly report takes ` + fmt.Sprint(plans.CreditsWeeklyReport) + ` credits. Buy credits in your dashboard and the paused reports are made within the hour.</p>`
	if err := s.Runner.Mailer.Send(ctx, p.Email, "Client reports paused: add credits", body); err != nil {
		s.Log.Error("out of credits email", "err", err)
	}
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
