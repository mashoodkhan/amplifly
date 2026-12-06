// Package launch is the launch report: a brand or agency pastes one launch
// post, and every quote of it is measured, so they see which accounts carried
// the launch furthest. All numbers come from X's public metrics and are
// counted in code.
package launch

import (
	"sort"
	"strings"
	"time"
)

const (
	StatusRunning = "running"
	StatusDone    = "done"
	StatusFailed  = "failed"
)

// Post is the launch post itself.
type Post struct {
	ID          string    `json:"id"`
	URL         string    `json:"url"`
	Username    string    `json:"username"`
	Text        string    `json:"text"`
	CreatedAt   time.Time `json:"created_at"`
	Views       int64     `json:"views"`
	Likes       int64     `json:"likes"`
	Reposts     int64     `json:"reposts"`
	Replies     int64     `json:"replies"`
	Quotes      int64     `json:"quotes"`
	Bookmarks   int64     `json:"bookmarks"`
	Engagements int64     `json:"engagements"`
}

// Row is one quote of the launch post and what it brought.
type Row struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	Username    string `json:"username"`
	Name        string `json:"name"`
	Followers   int64  `json:"followers"`
	Text        string `json:"text"`
	Views       int64  `json:"views"`
	Likes       int64  `json:"likes"`
	Reposts     int64  `json:"reposts"`
	Replies     int64  `json:"replies"`
	Quotes      int64  `json:"quotes"`
	Bookmarks   int64  `json:"bookmarks"`
	Engagements int64  `json:"engagements"`
}

// Totals add up every quote.
type Totals struct {
	Quotes       int     `json:"quotes"` // quotes read
	Accounts     int     `json:"accounts"`
	Views        int64   `json:"views"`
	Engagements  int64   `json:"engagements"`
	ExtraReach   float64 `json:"extra_reach_pct"` // quote views as % of the launch post's views
	TopSharePct  float64 `json:"top_share_pct"`   // share of quote views from the best quote
	FollowersSum int64   `json:"followers_sum"`
}

// Launch is one launch report.
type Launch struct {
	ID          string         `json:"id"`
	OwnerID     string         `json:"owner_id"`
	Name        string         `json:"name"`
	PostID      string         `json:"post_id"`
	MaxQuotes   int            `json:"max_quotes"`
	Status      string         `json:"status"`
	Error       string         `json:"error,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
	FinishedAt  time.Time      `json:"finished_at,omitempty"`
	CreditsUsed map[string]int `json:"credits_used,omitempty"`
	Post        *Post          `json:"post,omitempty"`
	Rows        []Row          `json:"rows,omitempty"`
	Totals      Totals         `json:"totals"`
	// MoreQuotes: X reports more quotes than this report read.
	MoreQuotes bool    `json:"more_quotes,omitempty"`
	CostUSD    float64 `json:"cost_usd,omitempty"`
}

// PostURL builds a link to a post.
func PostURL(username, id string) string {
	if username == "" {
		username = "i/web"
	}
	return "https://x.com/" + username + "/status/" + id
}

// Finish sorts the rows (most views first) and works out the totals.
func (l *Launch) Finish() {
	sort.SliceStable(l.Rows, func(i, j int) bool {
		if l.Rows[i].Views != l.Rows[j].Views {
			return l.Rows[i].Views > l.Rows[j].Views
		}
		return l.Rows[i].Engagements > l.Rows[j].Engagements
	})
	t := Totals{Quotes: len(l.Rows)}
	seen := map[string]bool{}
	for _, r := range l.Rows {
		t.Views += r.Views
		t.Engagements += r.Engagements
		if !seen[strings.ToLower(r.Username)] {
			seen[strings.ToLower(r.Username)] = true
			t.Accounts++
			t.FollowersSum += r.Followers
		}
	}
	if l.Post != nil && l.Post.Views > 0 {
		t.ExtraReach = float64(t.Views) * 100 / float64(l.Post.Views)
	}
	if t.Views > 0 && len(l.Rows) > 0 {
		t.TopSharePct = float64(l.Rows[0].Views) * 100 / float64(t.Views)
	}
	l.Totals = t
}
