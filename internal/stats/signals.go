package stats

import (
	"math"

	"amplifly/internal/model"
)

// Signals are ratios X's own analytics doesn't show: how consistent, save-worthy,
// shareable and follow-worthy the week was, and how replies pay off against posts.
// Rates are per 1,000 impressions unless named otherwise. A rate is 0 when there
// are no impressions to divide by.
type Signals struct {
	HitPosts    int     `json:"hit_posts"`     // originals that beat the week's average impressions
	HitRatePct  float64 `json:"hit_rate_pct"`  // HitPosts / originals
	TopSharePct float64 `json:"top_share_pct"` // best original's share of all original impressions

	SavesPer1k   float64 `json:"saves_per_1k"`  // bookmarks per 1k impressions (originals)
	SharesPer1k  float64 `json:"shares_per_1k"` // reposts + quotes per 1k impressions (originals)
	TalksPer1k   float64 `json:"talks_per_1k"`  // replies received per 1k impressions (originals)
	PullPer1k    float64 `json:"pull_per_1k"`   // profile clicks per 1k impressions, posts and replies together
	PostPull1k   float64 `json:"post_pull_per_1k"`
	ReplyPull1k  float64 `json:"reply_pull_per_1k"`
	FollowsPer10 float64 `json:"follows_per_10k"` // new followers per 10k impressions (needs last week)
	HasFollows   bool    `json:"has_follows"`

	AvgPerReply    int64   `json:"avg_impressions_per_reply"`
	RepliesPerPost float64 `json:"replies_per_post_reach"` // replies it takes to match one post's average reach

	ActiveDays int `json:"active_days"` // days with at least one post or reply
	WindowDays int `json:"window_days"`
}

func per1k(n, impressions int64) float64 {
	if impressions <= 0 {
		return 0
	}
	return round1(float64(n) / float64(impressions) * 1000)
}

func computeSignals(originals, replies []model.Post, sum Summary, days []DayPoint) Signals {
	var g Signals
	var saves, shares, talks, top int64
	for _, p := range originals {
		if p.Impressions > sum.AvgOriginalImpressions {
			g.HitPosts++
		}
		if p.Impressions > top {
			top = p.Impressions
		}
		saves += p.Bookmarks
		shares += p.Reposts + p.Quotes
		talks += p.Replies
	}
	if n := len(originals); n > 0 {
		g.HitRatePct = round1(float64(g.HitPosts) / float64(n) * 100)
	}
	g.TopSharePct = pct(top, sum.OriginalImpressions)
	g.SavesPer1k = per1k(saves, sum.OriginalImpressions)
	g.SharesPer1k = per1k(shares, sum.OriginalImpressions)
	g.TalksPer1k = per1k(talks, sum.OriginalImpressions)
	g.PullPer1k = per1k(sum.ProfileClicks, sum.Impressions)
	g.PostPull1k = per1k(sum.OriginalProfileClicks, sum.OriginalImpressions)
	g.ReplyPull1k = per1k(sum.ReplyProfileClicks, sum.ReplyImpressions)
	if d := sum.FollowersDelta; d != nil && sum.Impressions > 0 {
		g.HasFollows = true
		g.FollowsPer10 = round1(float64(*d) / float64(sum.Impressions) * 10000)
	}
	g.AvgPerReply = avg(sum.ReplyImpressions, len(replies))
	if g.AvgPerReply > 0 && sum.AvgOriginalImpressions > 0 {
		g.RepliesPerPost = math.Round(float64(sum.AvgOriginalImpressions)/float64(g.AvgPerReply)*10) / 10
	}
	g.WindowDays = len(days)
	for _, d := range days {
		if d.Posts+d.Replies > 0 {
			g.ActiveDays++
		}
	}
	return g
}
