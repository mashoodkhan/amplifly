package pipeline

import (
	"context"
	"errors"
	"fmt"
	"time"

	"amplifly/internal/campaign"
	"amplifly/internal/store"
	"amplifly/internal/xapi"
)

// RunCampaign reads a saved campaign's posts and stores the finished report.
// It uses the app bearer token when set (public reads), otherwise the owner's
// own X token.
func (r *Runner) RunCampaign(ctx context.Context, cs store.Campaigns, id string) error {
	c, ok, err := cs.GetCampaign(id)
	if err != nil || !ok {
		return fmt.Errorf("campaign %s not found: %v", id, err)
	}
	fail := func(msg string, err error) error {
		c.Status, c.Error, c.FinishedAt = campaign.StatusFailed, msg, time.Now().UTC()
		if len(c.CreditsUsed) > 0 {
			if rerr := store.RefundCampaign(r.Store, c, time.Now()); rerr != nil {
				if r.Log != nil {
					r.Log.Error("campaign credit refund", "id", id, "err", rerr)
				}
			} else {
				c.Error += " Your credits for it were given back."
			}
		}
		if serr := cs.SaveCampaign(c); serr != nil {
			return serr
		}
		return err
	}

	cost := &xapi.Cost{PostRate: r.Cfg.XPostReadUSD, UserRate: r.Cfg.XUserReadUSD}
	var client *xapi.Client
	if r.Cfg.XBearerToken != "" {
		client = xapi.New(r.Cfg.XBearerToken, cost)
	} else {
		owner, ok, err := r.Store.GetUser(c.OwnerID)
		if err != nil || !ok {
			return fail("Your account couldn't be found. Sign in again and retry.", err)
		}
		if client, _, err = r.connect(ctx, &owner); err != nil {
			return fail("We couldn't reach X with your account. Sign in again and retry.", err)
		}
		client.Cost = cost
		cost.UserReads = 0 // the profile check isn't part of this report's cost
	}

	var cls campaign.Classifier
	if r.Grok != nil {
		cls = campaign.GrokClassifier{Client: r.Grok}
	}
	res, err := campaign.Build(ctx, client, cls, c, time.Now())
	if err != nil {
		msg := "X didn't answer. Try again in a few minutes."
		if errors.Is(err, xapi.ErrUnauthorized) {
			msg = "We couldn't read X right now. Try again later, or email support if it keeps happening."
		}
		if errors.Is(err, xapi.ErrNoCredits) {
			msg = "We're very busy right now and couldn't make this report. Try again in a few hours."
		}
		if r.Log != nil {
			r.Log.Error("campaign", "id", id, "err", err)
		}
		return fail(msg, err)
	}
	res.XPostReads, res.XUserReads, res.CostUSD = cost.PostReads, cost.UserReads, cost.USD()
	c.Result, c.Status, c.Error, c.FinishedAt = &res, campaign.StatusDone, "", time.Now().UTC()
	if r.Log != nil {
		r.Log.Info("campaign done", "id", id, "posts", len(res.Rows), "x_post_reads", res.XPostReads, "x_cost_usd", res.CostUSD)
	}
	return cs.SaveCampaign(c)
}
