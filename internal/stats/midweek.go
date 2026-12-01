package stats

import (
	"time"

	"amplifly/internal/model"
)

// Midweek is the Tuesday check: original posts so far this week, with last
// week's numbers for the same days where we have them.
type Midweek struct {
	Posts          int       `json:"posts"`
	Impressions    int64     `json:"impressions"`
	AvgImpressions int64     `json:"avg_impressions"`
	ERPct          float64   `json:"engagement_rate_pct"`
	Best           *PostStat `json:"best_post,omitempty"`
	Capped         bool      `json:"capped"`

	HasPrev            bool  `json:"has_prev"`
	PrevPostsSameDays  int   `json:"prev_posts_same_days"`  // posts on Thu–Mon last week
	PrevAvgImpressions int64 `json:"prev_avg_impressions"` // last full week, per original post
	Followers          int64 `json:"followers"`
}

// ComputeMidweek summarises this week's original posts so far. prev is last
// week's full report stats, if any.
func ComputeMidweek(posts []model.Post, acct model.Account, capped bool, loc *time.Location, prev *Stats) Midweek {
	m := Midweek{Capped: capped, Followers: acct.Followers}
	var engs int64
	var best *model.Post
	for i, p := range posts {
		if !p.IsOriginal() {
			continue
		}
		m.Posts++
		m.Impressions += p.Impressions
		engs += p.Engagements()
		if best == nil || p.Impressions > best.Impressions {
			best = &posts[i]
		}
	}
	m.AvgImpressions = avg(m.Impressions, m.Posts)
	m.ERPct = pct(engs, m.Impressions)
	if best != nil {
		s := toStat(*best, acct.Username, loc)
		m.Best = &s
	}
	if prev != nil && len(prev.Days) >= 5 {
		m.HasPrev = true
		for _, d := range prev.Days[:5] { // Thu–Mon of last week's Thu–Wed window
			m.PrevPostsSameDays += d.Posts
		}
		m.PrevAvgImpressions = prev.Summary.AvgOriginalImpressions
	}
	return m
}
