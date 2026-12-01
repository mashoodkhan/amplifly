package stats

import (
	"time"

	"amplifly/internal/model"
)

// Competitor is one tracked account's public week, computed the same way as
// the user's own originals so the comparison is fair. Only public metrics are
// available for other accounts.
type Competitor struct {
	Username       string    `json:"username"`
	Name           string    `json:"name"`
	Followers      int64     `json:"followers"`
	Posts          int       `json:"posts"`
	Impressions    int64     `json:"impressions"`
	AvgImpressions int64     `json:"avg_impressions"`
	ERPct          float64   `json:"engagement_rate_pct"`
	BestFormat     string    `json:"best_format,omitempty"` // only with enough posts
	Top            *PostStat `json:"top_post,omitempty"`
	Capped         bool      `json:"capped"`          // more posts existed than we read
	Error          string    `json:"error,omitempty"` // e.g. account not found
}

// Compare summarises a competitor's original posts.
func Compare(acct model.Account, posts []model.Post, capped bool, loc *time.Location) Competitor {
	c := Competitor{Username: acct.Username, Name: acct.Name, Followers: acct.Followers, Capped: capped}
	var engs int64
	var top *model.Post
	for i, p := range posts {
		if !p.IsOriginal() {
			continue
		}
		c.Posts++
		c.Impressions += p.Impressions
		engs += p.Engagements()
		if top == nil || p.Impressions > top.Impressions {
			top = &posts[i]
		}
	}
	c.AvgImpressions = avg(c.Impressions, c.Posts)
	c.ERPct = pct(engs, c.Impressions)
	if top != nil {
		s := toStat(*top, acct.Username, loc)
		c.Top = &s
	}
	for _, g := range groupBy(posts, func(p model.Post) string { return string(p.Format) }) {
		if g.Enough {
			c.BestFormat = g.Name // groupBy sorts by avg impressions, best first
			break
		}
	}
	return c
}
