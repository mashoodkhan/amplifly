// Package pipeline generates one report end to end:
// fetch from X -> compute stats -> tone check -> niche trends -> insights -> save -> email.
package pipeline

import (
	"amplifly/internal/algo"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"amplifly/internal/config"
	"amplifly/internal/crypto"
	"amplifly/internal/email"
	"amplifly/internal/grok"
	"amplifly/internal/insights"
	"amplifly/internal/model"
	"amplifly/internal/plans"
	"amplifly/internal/report"
	"amplifly/internal/stats"
	"amplifly/internal/store"
	"amplifly/internal/tone"
	"amplifly/internal/window"
	"amplifly/internal/xapi"
)

type Runner struct {
	Cfg    config.Config
	Store  store.Store
	OAuth  *xapi.OAuth
	Box    *crypto.Box
	Writer *insights.Writer
	Grok   *grok.Client // optional, for the niche scan
	Mailer *email.Resend
	Log    *slog.Logger

	locks sync.Map // userID -> *sync.Mutex, so a user never has two runs at once
}

func (r *Runner) lock(userID string) func() {
	m, _ := r.locks.LoadOrStore(userID, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// accessToken returns a valid token, refreshing (and saving the rotated refresh token) when needed.
func (r *Runner) accessToken(ctx context.Context, u *model.User, force bool) (string, error) {
	access, err := r.Box.Open(u.AccessTokenEnc)
	if err != nil {
		return "", fmt.Errorf("decrypt token: %w", err)
	}
	if !force && access != "" && time.Until(u.TokenExpiry) > 2*time.Minute {
		return access, nil
	}
	refresh, err := r.Box.Open(u.RefreshTokenEnc)
	if err != nil || refresh == "" {
		return "", fmt.Errorf("no refresh token, user must sign in again")
	}
	tok, err := r.OAuth.Refresh(ctx, refresh)
	if err != nil {
		return "", err
	}
	if u.AccessTokenEnc, err = r.Box.Seal(tok.AccessToken); err != nil {
		return "", err
	}
	if tok.RefreshToken != "" {
		if u.RefreshTokenEnc, err = r.Box.Seal(tok.RefreshToken); err != nil {
			return "", err
		}
	}
	u.TokenExpiry = tok.Expiry
	if err := r.Store.UpsertUser(*u); err != nil {
		return "", err
	}
	return tok.AccessToken, nil
}

// connect returns an X client for the user (refreshing the token if needed)
// and their current profile.
func (r *Runner) connect(ctx context.Context, u *model.User) (*xapi.Client, model.Account, error) {
	cost := &xapi.Cost{PostRate: r.Cfg.XPostReadUSD, UserRate: r.Cfg.XUserReadUSD}
	token, err := r.accessToken(ctx, u, false)
	if err != nil {
		return nil, model.Account{}, err
	}
	client := xapi.New(token, cost)
	acct, err := client.Me(ctx)
	if errors.Is(err, xapi.ErrUnauthorized) {
		if token, err = r.accessToken(ctx, u, true); err != nil {
			return nil, model.Account{}, err
		}
		client = xapi.New(token, cost)
		acct, err = client.Me(ctx)
	}
	if err != nil {
		return nil, model.Account{}, fmt.Errorf("fetch profile: %w", err)
	}
	return client, acct, nil
}

// reportEmail is where a user's reports go: the agency owner for added accounts.
func (r *Runner) reportEmail(u model.User) string {
	if u.OwnerID != "" {
		if owner, ok, _ := r.Store.GetUser(u.OwnerID); ok {
			return owner.Email
		}
	}
	return u.Email
}

// Run generates and saves the report for one user and window.
func (r *Runner) Run(ctx context.Context, userID string, w model.Window) (*report.Report, error) {
	defer r.lock(userID)()
	if r.Store.HasWindow(userID, w.Key) {
		return nil, fmt.Errorf("report for window %s already exists", w.Key)
	}
	u, ok, err := r.Store.GetUser(userID)
	if err != nil || !ok {
		return nil, fmt.Errorf("user %s not found: %v", userID, err)
	}
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		loc = time.UTC
	}

	client, acct, err := r.connect(ctx, &u)
	if err != nil {
		return nil, err
	}

	plan := store.PlanFor(r.Store, u, time.Now())
	lim := plans.Get(plan)
	fetched, err := client.FetchWindow(ctx, u.ID, xapi.FetchOptions{Start: w.Start, End: w.End,
		OriginalCap: lim.OriginalCap, ReplyCap: lim.ReplyCap, MaxPostReads: lim.MaxPostReads})
	if err != nil {
		return nil, err
	}

	var prev *stats.Summary
	if last, ok, _ := r.Store.LastWeekly(u.ID); ok && !w.Partial && lim.WeekOverWeek {
		s := last.Stats.Summary
		prev = &s
	}
	st := stats.Compute(stats.Input{Posts: fetched.Posts, Account: acct, Window: w, Loc: loc,
		Prev: prev, RepliesCapped: fetched.RepliesCapped || fetched.BudgetHit, OriginalsCapped: fetched.OriginalsCapped})
	tr := tone.Analyze(fetched.Posts)

	facts := insights.Facts{Window: window.Label(w), Niche: u.Niche, Stats: st, Tone: tr, Posts: lim.Ideas}
	freeTier := plan == "free"
	var in insights.Insights
	if freeTier && !r.Cfg.AIForFree {
		// Free reports spend nothing on AI: the numbers are the same, the
		// written parts come from rules. AI topics and plans are a paid perk.
		in = insights.Rules(facts)
	} else if in, err = r.Writer.Write(ctx, facts); err != nil {
		return nil, fmt.Errorf("insights: %w", err)
	}
	if len(in.Ideas) > lim.Ideas {
		in.Ideas = in.Ideas[:lim.Ideas]
	}
	if lim.NicheTrends {
		in.NicheTrends = r.nicheTrends(ctx, u.Niche, w.Key)
	}
	comps, compPosts, compUsers := r.competitors(ctx, client, u, lim, w, loc)

	// Billable reads: unique posts fetched (X dedupes repeats within a UTC day) + profile reads.
	postReads := fetched.PostReads + compPosts
	xCost := float64(postReads)*r.Cfg.XPostReadUSD + float64(1+compUsers)*r.Cfg.XUserReadUSD

	rep := &report.Report{
		ID: crypto.RandomToken(12), UserID: u.ID, Username: acct.Username, Name: acct.Name, AvatarURL: acct.AvatarURL,
		WindowKey: w.Key, WindowLabel: window.Label(w), Partial: w.Partial, FreeTier: freeTier, Timezone: loc.String(),
		GeneratedAt: time.Now().In(loc), Stats: st, Tone: tr, Insights: in,
		XPostReads: int64(postReads), XCostUSD: xCost, Competitors: comps,
	}
	if lim.AlgoUpdates {
		rep.Algo = algo.BriefFor(store.AlgoFor(r.Store), time.Now(), 5)
	}
	if err := r.Store.SaveReport(rep); err != nil {
		return nil, err
	}
	r.Log.Info("report generated", "user", u.Username, "window", w.Key, "posts", len(fetched.Posts),
		"plan", plan, "x_reads", fetched.PostReads, "x_cost_usd", fmt.Sprintf("%.3f", xCost),
		"insights", in.Source, "dropped", in.Dropped)

	to := r.reportEmail(u)
	if r.Mailer != nil && to != "" {
		subj, body := email.ReportReady(acct.Username, rep.WindowLabel, in.Headline, r.Cfg.BaseURL+"/r/"+rep.ID)
		if err := r.Mailer.Send(ctx, to, subj, body); err != nil {
			r.Log.Warn("email failed", "user", u.Username, "err", err)
		}
	}
	return rep, nil
}

// competitors fetches the public week of each tracked account the plan allows.
// A missing or private account is shown with a note instead of failing the report.
func (r *Runner) competitors(ctx context.Context, c *xapi.Client, u model.User, lim plans.Limits, w model.Window, loc *time.Location) (out []stats.Competitor, postReads, userReads int) {
	if lim.Competitors == 0 {
		return nil, 0, 0
	}
	for i, h := range u.Competitors {
		if i >= lim.Competitors {
			break
		}
		acct, err := c.UserByUsername(ctx, h)
		if err != nil {
			if !errors.Is(err, xapi.ErrNotFound) {
				r.Log.Warn("competitor lookup", "user", u.Username, "competitor", h, "err", err)
			} else {
				userReads++ // X still bills the lookup
			}
			out = append(out, stats.Competitor{Username: h, Error: "Couldn't read this account. It may be private, suspended or renamed."})
			continue
		}
		userReads++
		res, err := c.PublicPosts(ctx, acct.ID, w.Start, w.End, plans.CompetitorPostCap)
		postReads += res.PostReads
		if err != nil {
			r.Log.Warn("competitor posts", "user", u.Username, "competitor", h, "err", err)
			out = append(out, stats.Competitor{Username: acct.Username, Name: acct.Name, Followers: acct.Followers,
				Error: "Couldn't read this account's posts this week."})
			continue
		}
		out = append(out, stats.Compare(acct, res.Posts, res.Capped, loc))
	}
	return out, postReads, userReads
}

// nicheTrends runs the Grok X Search scan once per niche per week and caches it.
func (r *Runner) nicheTrends(ctx context.Context, niche, week string) []string {
	if niche == "" || r.Grok == nil || !r.Cfg.GrokNicheScan {
		return nil
	}
	if t, ok := r.Store.GetNiche(niche, week); ok {
		return t
	}
	t, err := insights.Niche(ctx, r.Grok, niche, nil)
	if err != nil {
		r.Log.Warn("niche scan failed", "niche", niche, "err", err)
		return nil
	}
	_ = r.Store.SaveNiche(niche, week, t)
	return t
}

// MidweekPostCap is how many original posts the Tuesday check reads at most.
const MidweekPostCap = 50

// RunMidweek makes the Tuesday check for plans that include it: original posts
// so far this week, compared with last week's pace. No AI, no replies.
func (r *Runner) RunMidweek(ctx context.Context, userID string, w model.Window) (*report.Report, error) {
	defer r.lock(userID)()
	if r.Store.HasWindow(userID, w.Key) {
		return nil, fmt.Errorf("midweek check %s already exists", w.Key)
	}
	u, ok, err := r.Store.GetUser(userID)
	if err != nil || !ok {
		return nil, fmt.Errorf("user %s not found: %v", userID, err)
	}
	plan := store.PlanFor(r.Store, u, time.Now())
	if !plans.Get(plan).MidWeekCheck {
		return nil, fmt.Errorf("plan %s has no midweek check", plan)
	}
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		loc = time.UTC
	}
	client, acct, err := r.connect(ctx, &u)
	if err != nil {
		return nil, err
	}
	res, err := client.PublicPosts(ctx, u.ID, w.Start, w.End, MidweekPostCap)
	if err != nil {
		return nil, fmt.Errorf("fetch posts: %w", err)
	}
	var prev *stats.Stats
	if last, ok, _ := r.Store.LastWeekly(u.ID); ok {
		prev = &last.Stats
	}
	m := stats.ComputeMidweek(res.Posts, acct, res.Capped, loc, prev)
	headline, lines := report.MidweekLines(m)
	label := window.Label(model.Window{Start: w.Start, End: w.End})
	rep := &report.Report{
		ID: crypto.RandomToken(12), UserID: u.ID, Username: acct.Username, Name: acct.Name,
		WindowKey: w.Key, WindowLabel: label, Timezone: loc.String(), GeneratedAt: time.Now().In(loc),
		Kind: "midweek", Midweek: &m, Insights: insights.Insights{Headline: headline, Do: lines, Source: "rules"},
		XPostReads: int64(res.PostReads), XCostUSD: float64(res.PostReads)*r.Cfg.XPostReadUSD + r.Cfg.XUserReadUSD,
	}
	if err := r.Store.SaveReport(rep); err != nil {
		return nil, err
	}
	r.Log.Info("midweek check generated", "user", u.Username, "window", w.Key, "posts", m.Posts, "x_reads", res.PostReads)
	if to := r.reportEmail(u); r.Mailer != nil && to != "" {
		subj, body := email.MidweekReady(acct.Username, headline, r.Cfg.BaseURL+"/r/"+rep.ID)
		if err := r.Mailer.Send(ctx, to, subj, body); err != nil {
			r.Log.Warn("email failed", "user", u.Username, "err", err)
		}
	}
	return rep, nil
}
