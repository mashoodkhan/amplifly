// Package algo tracks how X's "For You" algorithm works and when it changes.
//
// X publishes its ranking code at github.com/xai-org/x-algorithm, with a
// "Notable Updates" section in the README. Amplifly checks that section at
// most twice a day (two free GitHub requests). A new dated entry becomes an
// Update: it is summarised for creators (by Grok when a key is set, otherwise
// the release note text is cleaned up), shown on the platform and in Creator
// and Agency reports, and emailed to those customers once.
//
// The Guide is hand-written from the public code. Weights quoted there come
// from home-mixer/params/param.rs; X's live service can use different values.
package algo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const (
	RepoURL        = "https://github.com/xai-org/x-algorithm"
	UnderTheHood   = "https://x.com/i/jf/under_the_hood"
	readmeURL      = "https://raw.githubusercontent.com/xai-org/x-algorithm/main/README.md"
	commitsURL     = "https://api.github.com/repos/xai-org/x-algorithm/commits?per_page=1"
	CheckEvery     = 12 * time.Hour
	FreshFor       = 30 * 24 * time.Hour // an update is shown as "new" this long
	maxSummaryLine = 220
)

// Point is one rule of how the algorithm behaves, with what to do about it.
type Point struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Do    string `json:"do"`
}

// Update is one dated change X announced.
type Update struct {
	Date    string    `json:"date"`   // as X wrote it, e.g. "October 26th, 2026"
	Day     time.Time `json:"day"`    // parsed Date
	Points  []string  `json:"points"` // plain-English summary for creators
	Source  string    `json:"source"` // link to the entry
	FoundAt time.Time `json:"found_at"`
}

// IsNew reports whether the update came out recently.
func (u Update) IsNew(now time.Time) bool { return now.Sub(u.Day) < FreshFor }

// State is what's stored between checks.
type State struct {
	Updates    []Update  `json:"updates"` // newest first
	LastCommit string    `json:"last_commit"`
	CheckedAt  time.Time `json:"checked_at"`
}

// Latest returns the newest update, if any.
func (s State) Latest() (Update, bool) {
	if len(s.Updates) == 0 {
		return Update{}, false
	}
	return s.Updates[0], true
}

// Brief is the slice of this that goes into a report.
type Brief struct {
	How       []string `json:"how,omitempty"`
	Latest    *Update  `json:"latest,omitempty"`
	LatestNew bool     `json:"latest_new,omitempty"`
	Points    []Point  `json:"points"`
}

// BriefFor builds the report section: the newest update and the top points.
func BriefFor(s State, now time.Time, n int) *Brief {
	b := &Brief{Points: Guide, How: HowItWorks}
	if n > 0 && n < len(Guide) {
		b.Points = Guide[:n]
	}
	if u, ok := s.Latest(); ok {
		b.Latest = &u
		b.LatestNew = u.IsNew(now)
	}
	return b
}

// Seed is what X had published when this was written, so the platform has
// history from day one without emailing anyone about old news.
func Seed() State {
	mk := func(date string, pts ...string) Update {
		d, _ := ParseDate(date)
		return Update{Date: date, Day: d, Points: pts, Source: RepoURL + "#" + anchor(date)}
	}
	return State{Updates: []Update{
		mk("October 26th, 2026",
			"The Brazil election filter is gone. Posts from the accounts it covered can be recommended again."),
		mk("October 13th, 2026",
			"X now looks for posts that people read all the way to the end when it picks what to show non-followers.",
			"Posts that hold attention to the last line get found more. Clickbait that people abandon loses out."),
		mk("October 8th, 2026",
			"X got better at predicting how long someone will spend on your post.",
			"Time spent reading counts more reliably now, so posts worth reading fully rank better."),
		mk("September 18th, 2026",
			"Under the Hood now also shows if a post or your account was limited in a country because of a legal demand, and which country."),
		mk("August 14th, 2026",
			"X explained that weights multiply each viewer's predicted chance of an action, not your raw counts. One report does not cancel out hundreds of likes.",
			"A Brazil election filter was added for that election (removed October 26th)."),
		mk("August 13th, 2026",
			"X published its ranking weights, the filters that can hide posts, and a new source of recommendations (SimClusters).",
			"It launched Under the Hood, where you can see labels that limit your reach."),
	}}
}

// HowItWorks is how a post reaches someone's For You feed, step by step,
// from the README and code of X's public algorithm.
var HowItWorks = []string{
	"X collects candidate posts from two places: accounts you follow, and accounts you don't follow that post things similar to what you engage with.",
	"Filters remove posts older than 48 hours, posts you've already seen, duplicates, muted words, accounts you block or mute, and replies or reposts from accounts you don't follow.",
	"X's ranking model (Phoenix) predicts, for each viewer, the chance they'll like, reply, repost, quote, share, click, keep reading or follow the author.",
	"It also predicts the bad outcomes: 'not interested', mute, block, report, or scrolling straight past.",
	"Each predicted chance is multiplied by a weight and added up. Good actions add to the score, bad ones subtract.",
	"Then the score is adjusted: posts from accounts the viewer doesn't follow are discounted, repeat posts from the same author are scaled down, and small authors get a lift.",
	"A safety check can still drop a post or hide it behind a warning, and is stricter when the post is shown to non-followers.",
	"The highest scores fill the feed. It's personal: the same post scores differently for every viewer.",
}

// Guide is how the For You feed behaves, from X's public code.
var Guide = []Point{
	{"Replies and quotes beat likes",
		"In X's public weights a reply or a quote counts 5, a like 0.7 and a repost 1. When the viewer and you follow each other, a reply to your original post counts 20.",
		"End posts with a real question, reply to the people who answer in the first hour, and follow back people you talk with."},
	{"Shares count a lot",
		"Copying your post's link is weighted 20 and sending it by DM 5. Posts people pass to friends travel far.",
		"Post things people want to send someone: a useful list, a sharp take, a result with numbers."},
	{"Time spent reading counts",
		"X predicts how long each person will spend on your post and, since October 2026, favours posts people read to the end.",
		"Make the first line pull people in and keep every line after it worth reading. Cut filler."},
	{"Negative reactions hurt hard",
		"'Not interested' (-56), mute (-59), block (-31) and report (-234) are all weighted against your post.",
		"Avoid bait, mass-tagging, off-topic posts and repeating yourself. Annoying people costs more than a like earns."},
	{"Posts expire after 48 hours",
		"For You drops posts older than 48 hours. Almost all reach happens in the first day.",
		"Post when your audience is online. Your report shows your best hours."},
	{"Spread your posts out",
		"Each extra post of yours in someone's feed gets scaled down. Bursts compete with each other.",
		"Space posts a few hours apart, like the 2-a-day plan in your report."},
	{"Original posts travel, replies mostly don't",
		"Replies and reposts from accounts a viewer doesn't follow are filtered out of their For You feed.",
		"Use replies to build relationships. Use original posts and quotes to reach new people."},
	{"Reaching non-followers is harder",
		"Posts shown to people who don't follow you are scored down by a discount, so they need stronger predicted engagement.",
		"Write for your niche so X knows who to show you to. Stay on a few clear topics."},
	{"Links earn little",
		"A link click is weighted 0.2, against 5 for a reply. A post that's only a link has little else to score on.",
		"Put the value in the post itself and add the link in a reply if you need it."},
	{"Small accounts get a lift",
		"Authors with few impressions are boosted toward a target position in feeds.",
		"If you're small, post consistently. The boost helps, but only if people stay and engage."},
	{"Check if you're limited",
		"Under the Hood shows labels on your account or posts that limit reach, including legal limits by country.",
		"Check it when reach drops suddenly: " + UnderTheHood},
}

// ---------------------------------------------------------------- tracking

// Note is one dated entry from the README's "Notable Updates" section.
type Note struct {
	Date string
	Text string
}

var (
	headRe  = regexp.MustCompile(`(?m)^###\s+(.+?)\s*$`)
	sectRe  = regexp.MustCompile(`(?m)^##\s+`)
	linkRe  = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	emphRe  = regexp.MustCompile("[*_`]+")
	ordRe   = regexp.MustCompile(`(\d+)(st|nd|rd|th)`)
	spaceRe = regexp.MustCompile(`[ \t]+`)
)

// ParseNotes reads the dated entries from the README, newest first.
func ParseNotes(readme string) []Note {
	i := strings.Index(readme, "## Notable Updates")
	if i < 0 {
		return nil
	}
	body := readme[i+len("## Notable Updates"):]
	if j := sectRe.FindStringIndex(body); j != nil {
		body = body[:j[0]]
	}
	heads := headRe.FindAllStringSubmatchIndex(body, -1)
	var out []Note
	for k, h := range heads {
		date := strings.TrimSpace(body[h[2]:h[3]])
		if _, err := ParseDate(date); err != nil {
			continue
		}
		end := len(body)
		if k+1 < len(heads) {
			end = heads[k+1][0]
		}
		text := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(body[h[1]:end]), "-"))
		out = append(out, Note{Date: date, Text: text})
	}
	return out
}

// ParseDate reads "October 26th, 2026".
func ParseDate(s string) (time.Time, error) {
	return time.Parse("January 2, 2006", ordRe.ReplaceAllString(strings.TrimSpace(s), "$1"))
}

func anchor(date string) string {
	a := strings.ToLower(date)
	a = strings.ReplaceAll(a, ",", "")
	return strings.ReplaceAll(a, " ", "-")
}

// Plain turns a release note into short plain lines (no AI).
func Plain(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimLeft(line, "-*0123456789. ")
		line = linkRe.ReplaceAllString(line, "$1")
		line = emphRe.ReplaceAllString(line, "")
		line = spaceRe.ReplaceAllString(strings.TrimSpace(line), " ")
		if line == "" || strings.HasSuffix(line, ":") {
			continue
		}
		out = append(out, clip(line))
		if len(out) == 4 {
			break
		}
	}
	return out
}

func clip(s string) string {
	if len(s) <= maxSummaryLine {
		return s
	}
	cut := s[:maxSummaryLine]
	if i := strings.LastIndex(cut, " "); i > 100 {
		cut = cut[:i]
	}
	return cut + "…"
}

// Summarizer rewrites a release note for creators. It returns nil when it
// can't (the caller then uses Plain).
type Summarizer func(ctx context.Context, date, text string) []string

// Fetcher reads the latest commit SHA and the README.
type Fetcher func(ctx context.Context) (commit, readme string, err error)

// Check looks for new entries. It returns the new state and the updates that
// are new since last time (to notify about). Old entries already known are
// left alone, and nothing is fetched beyond the README when the commit hasn't
// moved.
func Check(ctx context.Context, prev State, now time.Time, fetch Fetcher, sum Summarizer) (State, []Update, error) {
	commit, readme, err := fetch(ctx)
	if err != nil {
		return prev, nil, err
	}
	next := prev
	next.CheckedAt = now
	if commit != "" && commit == prev.LastCommit {
		return next, nil, nil
	}
	next.LastCommit = commit
	known := map[string]bool{}
	for _, u := range prev.Updates {
		known[u.Date] = true
	}
	var fresh []Update
	for _, n := range ParseNotes(readme) {
		if known[n.Date] {
			continue
		}
		day, _ := ParseDate(n.Date)
		var pts []string
		if sum != nil {
			pts = sum(ctx, n.Date, n.Text)
		}
		if len(pts) == 0 {
			pts = Plain(n.Text)
		}
		if len(pts) == 0 {
			continue
		}
		fresh = append(fresh, Update{Date: n.Date, Day: day, Points: pts, Source: RepoURL + "#" + anchor(n.Date), FoundAt: now})
	}
	if len(fresh) > 0 {
		next.Updates = append(append([]Update{}, fresh...), prev.Updates...)
		sortNewest(next.Updates)
	}
	return next, fresh, nil
}

func sortNewest(us []Update) {
	for i := 1; i < len(us); i++ {
		for j := i; j > 0 && us[j].Day.After(us[j-1].Day); j-- {
			us[j], us[j-1] = us[j-1], us[j]
		}
	}
}

// GitHub fetches the latest commit and README from GitHub (no key needed).
func GitHub(client *http.Client) Fetcher {
	get := func(ctx context.Context, url string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "amplifly-algo-tracker")
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("github %s: status %d", url, resp.StatusCode)
		}
		return b, nil
	}
	return func(ctx context.Context) (string, string, error) {
		commit := ""
		if b, err := get(ctx, commitsURL); err == nil {
			var cs []struct {
				SHA string `json:"sha"`
			}
			if json.Unmarshal(b, &cs) == nil && len(cs) > 0 {
				commit = cs[0].SHA
			}
		}
		b, err := get(ctx, readmeURL)
		if err != nil {
			return "", "", err
		}
		return commit, string(b), nil
	}
}

// SummaryPrompt is the instruction for an AI summarizer.
const SummaryPrompt = `You rewrite X (Twitter) algorithm release notes for creators who are not engineers.
Return JSON: {"points": ["...", "..."]} with 1 to 3 short plain sentences (under 200 characters each).
Say what changed and, if it is clear from the text, what it means for a creator's reach.
Use only facts in the note. Do not invent numbers, dates or advice the note does not support. No code names unless needed.`

var numRe = regexp.MustCompile(`\d+(?:[.,]\d+)?`)

// ParseSummary reads the AI's JSON answer and keeps only sane lines. A line
// with a number that isn't in the note is dropped, so no invented figures.
func ParseSummary(raw, note string) []string {
	var r struct {
		Points []string `json:"points"`
	}
	if json.Unmarshal([]byte(raw), &r) != nil {
		return nil
	}
	var out []string
	for _, p := range r.Points {
		p = strings.TrimSpace(p)
		if p == "" || invents(p, note) {
			continue
		}
		out = append(out, clip(p))
		if len(out) == 3 {
			break
		}
	}
	return out
}

func invents(line, note string) bool {
	for _, n := range numRe.FindAllString(line, -1) {
		if !strings.Contains(note, n) {
			return true
		}
	}
	return false
}
