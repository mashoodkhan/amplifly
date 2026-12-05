// Package campaign builds a report on a creator campaign from the links to
// the creators' posts: what each post really did, what people said, who is
// worth booking again and what a fair price looks like.
//
// Accuracy rules, same as the weekly report: every number comes from the X
// API and is computed here in Go. The AI only labels comments (positive,
// buying, the question asked); Go does all the counting. Next steps are
// written by rules from the computed numbers, never by the AI.
package campaign

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// MaxPosts is the most posts one campaign report can include.
const MaxPosts = 20

// Per-post read caps (billable X reads). Keep in sync with plans/docs.
const (
	ReplyCap    = 25 // replies read per post (only for posts under 7 days old)
	QuoteCap    = 15 // quote posts read per post
	BaselineCap = 15 // a creator's earlier posts read to learn their usual views
	MinBaseline = 5  // fewer earlier posts than this: no "usual views"
)

// ReadsPerPost is the worst-case billable post reads for one campaign post.
const ReadsPerPost = 1 + ReplyCap + QuoteCap + BaselineCap

// Entry is one pasted post link, with the fee paid for it if given.
type Entry struct {
	URL    string  `json:"url"`
	PostID string  `json:"post_id"`
	Fee    float64 `json:"fee,omitempty"`
	HasFee bool    `json:"has_fee,omitempty"`
}

// Campaign is a saved campaign and, once finished, its result.
type Campaign struct {
	ID         string    `json:"id"`
	OwnerID    string    `json:"owner_id"`
	Name       string    `json:"name"`
	Brand      string    `json:"brand,omitempty"` // the brand being promoted
	Entries    []Entry   `json:"entries"`
	Status     string    `json:"status"` // running | done | failed
	Error      string    `json:"error,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
	Shared     bool      `json:"shared,omitempty"`
	Result     *Result   `json:"result,omitempty"`
	// CreditsUsed is how many bought credits each grant paid for (posts beyond
	// the plan's monthly allowance). Given back if the report fails.
	CreditsUsed map[string]int `json:"credits_used,omitempty"`
}

// PlanPosts is how many of this report's posts came out of the plan's monthly
// allowance (the rest were paid with credits).
func (c *Campaign) PlanPosts() int {
	n := len(c.Entries)
	for _, v := range c.CreditsUsed {
		n -= v
	}
	return max(n, 0)
}

const (
	StatusRunning = "running"
	StatusDone    = "done"
	StatusFailed  = "failed"
)

var (
	linkRE  = regexp.MustCompile(`(?i)(?:https?://)?(?:www\.|mobile\.)?(?:x|twitter)\.com/(?:[A-Za-z0-9_]{1,15}|i/web)/status(?:es)?/(\d{5,25})`)
	idRE    = regexp.MustCompile(`^\d{5,25}$`)
	queryRE = regexp.MustCompile(`\?\S*`)
	feeRE   = regexp.MustCompile(`\$?\s*(\d{1,3}(?:,\d{3})+|\d+)(?:\.(\d{1,2}))?`)
)

// ParseLinks reads one post per line: a post link (x.com or twitter.com) or
// bare post id, optionally followed by the fee, e.g.
//
//	https://x.com/alice/status/1234567890 $600
//
// It returns the entries (duplicates dropped; callers enforce MaxPosts) and the lines
// it could not read.
func ParseLinks(text string) (entries []Entry, bad []string) {
	seen := map[string]bool{}
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		var id, rest, link string
		if m := linkRE.FindStringSubmatchIndex(line); m != nil {
			id = line[m[2]:m[3]]
			link = line[m[0]:m[1]]
			rest = line[:m[0]] + " " + line[m[1]:]
		} else {
			fields := strings.Fields(strings.ReplaceAll(line, ",", " "))
			if len(fields) > 0 && idRE.MatchString(fields[0]) {
				id = fields[0]
				rest = strings.TrimPrefix(line, fields[0])
			}
		}
		if id == "" {
			bad = append(bad, line)
			continue
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		if link == "" {
			link = "https://x.com/i/web/status/" + id
		} else if !strings.HasPrefix(strings.ToLower(link), "http") {
			link = "https://" + link
		}
		e := Entry{URL: link, PostID: id}
		// The fee is the first number after the link (query strings like ?s=20 are ignored).
		rest = queryRE.ReplaceAllString(rest, " ")
		if m := feeRE.FindStringSubmatch(rest); m != nil {
			whole := strings.ReplaceAll(m[1], ",", "")
			f, err := strconv.ParseFloat(whole, 64)
			if err == nil && m[2] != "" {
				cents, _ := strconv.ParseFloat("0."+m[2], 64)
				f += cents
			}
			if err == nil && f >= 0 && f < 10_000_000 {
				e.Fee, e.HasFee = f, true
			}
		}
		entries = append(entries, e)
	}
	return entries, bad
}
