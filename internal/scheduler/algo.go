package scheduler

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"amplifly/internal/algo"
	"amplifly/internal/email"
	"amplifly/internal/grok"
	"amplifly/internal/plans"
	"amplifly/internal/store"
)

var algoRunning atomic.Bool

// checkAlgo looks for a new X algorithm update at most every algo.CheckEvery,
// saves it, and emails Creator and Agency customers once. It costs two free
// GitHub requests, plus one small Grok call only when X posts something new.
func (s *Scheduler) checkAlgo(ctx context.Context, now time.Time) {
	as, ok := s.Store.(store.Algo)
	if !ok || !algoRunning.CompareAndSwap(false, true) {
		return
	}
	defer algoRunning.Store(false)
	prev := as.AlgoState()
	if now.Sub(prev.CheckedAt) < algo.CheckEvery {
		return
	}
	fetch := s.AlgoFetch
	if fetch == nil {
		fetch = algo.GitHub(&http.Client{Timeout: 30 * time.Second})
	}
	var sum algo.Summarizer
	if s.Runner != nil && s.Runner.Grok != nil {
		g := s.Runner.Grok
		sum = func(ctx context.Context, date, text string) []string {
			raw, _, err := g.ChatJSON(ctx, []grok.Message{
				{Role: "system", Content: algo.SummaryPrompt},
				{Role: "user", Content: "Release note from " + date + ":\n\n" + text},
			})
			if err != nil {
				s.Log.Warn("algo summary failed, using the note text", "err", err)
				return nil
			}
			return algo.ParseSummary(raw, text)
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	next, fresh, err := algo.Check(cctx, prev, now, fetch, sum)
	if err != nil {
		s.Log.Warn("algo check failed", "err", err)
		next.CheckedAt = now.Add(-algo.CheckEvery + time.Hour) // retry in an hour
	}
	if err := as.SaveAlgo(next); err != nil {
		s.Log.Error("save algo state", "err", err)
		return
	}
	if len(fresh) == 0 {
		return
	}
	s.Log.Info("X algorithm updated", "date", fresh[0].Date, "new_entries", len(fresh))
	s.notifyAlgo(ctx, fresh[0], now)
}

// notifyAlgo emails each paying Creator and Agency customer once.
func (s *Scheduler) notifyAlgo(ctx context.Context, u algo.Update, now time.Time) {
	if s.Runner == nil || s.Runner.Mailer == nil {
		return
	}
	users, err := s.Store.ListUsers()
	if err != nil {
		return
	}
	link := strings.TrimRight(s.Runner.Cfg.BaseURL, "/") + "/app/algorithm"
	subj, body := email.AlgoUpdate(u.Date, u.Points, link)
	sent := map[string]bool{}
	for _, usr := range users {
		if usr.OwnerID != "" || usr.Email == "" || sent[strings.ToLower(usr.Email)] {
			continue // agency clients: the agency owner gets it
		}
		if !plans.Get(store.PlanFor(s.Store, usr, now)).AlgoUpdates {
			continue
		}
		sent[strings.ToLower(usr.Email)] = true
		if err := s.Runner.Mailer.Send(ctx, usr.Email, subj, body); err != nil {
			s.Log.Warn("algo email failed", "user", usr.Username, "err", err)
		}
	}
	s.Log.Info("algo update emails sent", "count", len(sent))
}
