package pipeline

import (
	"context"
	"errors"
	"fmt"
	"time"

	"amplifly/internal/credits"
	"amplifly/internal/launch"
	"amplifly/internal/plans"
	"amplifly/internal/store"
	"amplifly/internal/xapi"
)

// RunLaunch makes a launch report: reads the launch post and up to MaxQuotes
// quotes of it, then gives back any credits that weren't needed (fewer quotes
// than paid for), or all of them if the report fails.
func (r *Runner) RunLaunch(ctx context.Context, ls store.Launches, id string) error {
	l, ok, err := ls.GetLaunch(id)
	if err != nil || !ok {
		return fmt.Errorf("launch %s not found: %v", id, err)
	}
	fail := func(msg string, err error) error {
		l.Status, l.Error, l.FinishedAt = launch.StatusFailed, msg, time.Now().UTC()
		if paid := credits.Total(l.CreditsUsed); paid > 0 {
			if rerr := store.RefundLaunchCredits(r.Store, l, paid, time.Now()); rerr == nil {
				l.Error += " Your credits were given back."
			} else if r.Log != nil {
				r.Log.Error("launch refund", "id", id, "err", rerr)
			}
		}
		if serr := ls.SaveLaunch(l); serr != nil {
			return serr
		}
		return err
	}

	cost := &xapi.Cost{PostRate: r.Cfg.XPostReadUSD, UserRate: r.Cfg.XUserReadUSD}
	var client *xapi.Client
	if r.Cfg.XBearerToken != "" {
		client = xapi.New(r.Cfg.XBearerToken, cost)
	} else {
		owner, ok, err := r.Store.GetUser(l.OwnerID)
		if err != nil || !ok {
			return fail("Your account couldn't be found. Sign in again and retry.", err)
		}
		if client, _, err = r.connect(ctx, &owner); err != nil {
			return fail("We couldn't reach X with your account. Sign in again and retry.", err)
		}
		client.Cost = cost
	}

	posts, authors, err := client.PostsByIDs(ctx, []string{l.PostID})
	if err != nil {
		return fail(launchErr(err), err)
	}
	if len(posts) == 0 {
		return fail("That post wasn't found. It may be deleted or from a private account.", errors.New("launch post not found"))
	}
	p, a := posts[0], authors[posts[0].AuthorID]
	l.Post = &launch.Post{ID: p.ID, URL: launch.PostURL(a.Username, p.ID), Username: a.Username, Text: p.Text, CreatedAt: p.CreatedAt,
		Views: p.Impressions, Likes: p.Likes, Reposts: p.Reposts, Replies: p.Replies, Quotes: p.Quotes,
		Bookmarks: p.Bookmarks, Engagements: p.Engagements()}

	quotes, more, err := client.QuotesWithMetrics(ctx, l.PostID, l.MaxQuotes)
	if err != nil {
		return fail(launchErr(err), err)
	}
	l.Rows = l.Rows[:0]
	for _, q := range quotes {
		l.Rows = append(l.Rows, launch.Row{ID: q.Post.ID, URL: launch.PostURL(q.Author.Username, q.Post.ID),
			Username: q.Author.Username, Name: q.Author.Name, Followers: q.Author.Followers, Text: q.Post.Text,
			Views: q.Post.Impressions, Likes: q.Post.Likes, Reposts: q.Post.Reposts, Replies: q.Post.Replies,
			Quotes: q.Post.Quotes, Bookmarks: q.Post.Bookmarks, Engagements: q.Post.Engagements()})
	}
	l.MoreQuotes = more || int64(len(quotes)) < p.Quotes && len(quotes) >= l.MaxQuotes
	l.Finish()
	l.CostUSD = cost.USD()
	l.Status, l.Error, l.FinishedAt = launch.StatusDone, "", time.Now().UTC()

	// Charge only for the quotes actually read.
	if extra := credits.Total(l.CreditsUsed) - plans.LaunchCredits(len(quotes)); extra > 0 {
		if err := store.RefundLaunchCredits(r.Store, l, extra, time.Now()); err != nil && r.Log != nil {
			r.Log.Error("launch partial refund", "id", id, "err", err)
		}
	}
	if r.Log != nil {
		r.Log.Info("launch report", "id", id, "quotes", len(quotes), "cost_usd", fmt.Sprintf("%.3f", l.CostUSD))
	}
	return ls.SaveLaunch(l)
}

func launchErr(err error) string {
	switch {
	case errors.Is(err, xapi.ErrNoCredits):
		return "We're very busy right now and couldn't make this report. Try again in a few hours."
	case errors.Is(err, xapi.ErrUnauthorized):
		return "We couldn't read X right now. Try again later, or email support if it keeps happening."
	}
	return "X didn't answer. Try again in a few minutes."
}
