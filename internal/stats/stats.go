// Package stats computes every number in a report, deterministically.
//
// No AI is involved here. The AI later receives these numbers as facts and is
// only allowed to explain them (see internal/validate).
package stats

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"amplifly/internal/model"
)

// MinSample is the minimum number of posts before a group comparison is
// treated as meaningful. Smaller groups are shown but labelled.
const MinSample = 3

type Summary struct {
	Originals   int `json:"originals"` // posts + threads + quotes
	Posts       int `json:"posts"`
	Threads     int `json:"threads"`
	Quotes      int `json:"quotes"`
	ThreadParts int `json:"thread_parts"`
	Replies     int `json:"replies"`

	Impressions         int64   `json:"impressions"`
	OriginalImpressions int64   `json:"original_impressions"`
	ReplyImpressions    int64   `json:"reply_impressions"`
	Engagements         int64   `json:"engagements"`
	EngagementRatePct   float64 `json:"engagement_rate_pct"`

	AvgOriginalImpressions  int64   `json:"avg_original_impressions"`
	OriginalERPct           float64 `json:"original_engagement_rate_pct"`
	ReplyImpressionSharePct float64 `json:"reply_impression_share_pct"`

	ProfileClicks         int64 `json:"profile_clicks"`
	OriginalProfileClicks int64 `json:"original_profile_clicks"`
	ReplyProfileClicks    int64 `json:"reply_profile_clicks"`
	LinkClicks            int64 `json:"link_clicks"`
	PrivateMetrics        bool  `json:"private_metrics"` // every post had private metrics

	Followers      int64  `json:"followers"`
	FollowersDelta *int64 `json:"followers_delta,omitempty"`
}

type Delta struct {
	Metric string   `json:"metric"`
	Prev   float64  `json:"prev"`
	Curr   float64  `json:"curr"`
	Pct    *float64 `json:"pct,omitempty"` // whole-number % change, nil if prev is 0
}

type PostStat struct {
	ID            string  `json:"id"`
	Text          string  `json:"text"`
	URL           string  `json:"url"`
	Kind          string  `json:"kind"`
	Format        string  `json:"format"`
	Posted        string  `json:"posted"` // local, e.g. "Tue 9 PM"
	ReplyTo       string  `json:"reply_to,omitempty"`
	Impressions   int64   `json:"impressions"`
	Engagements   int64   `json:"engagements"`
	Likes         int64   `json:"likes"`
	Reposts       int64   `json:"reposts"`
	Replies       int64   `json:"replies"`
	Bookmarks     int64   `json:"bookmarks"`
	ProfileClicks int64   `json:"profile_clicks"`
	LinkClicks    int64   `json:"link_clicks"`
	ERPct         float64 `json:"engagement_rate_pct"`
}

type Group struct {
	Name           string  `json:"name"`
	Count          int     `json:"count"`
	AvgImpressions int64   `json:"avg_impressions"`
	AvgERPct       float64 `json:"avg_engagement_rate_pct"`
	Enough         bool    `json:"enough_data"`
}

type Bucket struct {
	Label          string `json:"label"`
	StartHour      int    `json:"start_hour"`
	Count          int    `json:"count"`
	AvgImpressions int64  `json:"avg_impressions"`
}

// HeatCell is one day × 4-hour block.
type HeatCell struct {
	Count          int   `json:"count"`
	AvgImpressions int64 `json:"avg_impressions"`
}

// HeatRow is one day of the heat map; Cells are 12–4 AM, 4–8 AM, … 8 PM–12 AM.
type HeatRow struct {
	Day   string      `json:"day"` // "Mon"
	Cells [6]HeatCell `json:"cells"`
}

// PostLite is one original post, short, for topic labelling.
type PostLite struct {
	ID          string `json:"id"`
	Text        string `json:"text"`
	Format      string `json:"format"`
	Kind        string `json:"kind"`
	Impressions int64  `json:"impressions"`
	URL         string `json:"url"`
}

type DayPoint struct {
	Label       string `json:"label"`
	Posts       int    `json:"posts"`
	Replies     int    `json:"replies"`
	Impressions int64  `json:"impressions"`
}

type ReplyTarget struct {
	Username      string `json:"username"`
	Replies       int    `json:"replies"`
	Impressions   int64  `json:"impressions"`
	ProfileClicks int64  `json:"profile_clicks"`
}

type Stats struct {
	Summary         Summary       `json:"summary"`
	Prev            *Summary      `json:"prev,omitempty"`
	Deltas          []Delta       `json:"deltas,omitempty"`
	Top             []PostStat    `json:"top_posts"`
	Bottom          []PostStat    `json:"bottom_posts"`
	TopReplies      []PostStat    `json:"top_replies"`
	Formats         []Group       `json:"formats"`
	Kinds           []Group       `json:"kinds"`
	Hours           []Bucket      `json:"hours"`
	BestHours       *Bucket       `json:"best_hours,omitempty"`
	Days            []DayPoint    `json:"days"`
	ReplyTargets    []ReplyTarget `json:"reply_targets"`
	Signals         Signals       `json:"signals"`
	RepliesCapped   bool          `json:"replies_capped"`
	OriginalsCapped bool          `json:"originals_capped"`
	// Heat is average impressions per original post by day and 4-hour block
	// (X doesn't show this). Rows follow the report's days in order.
	Heat []HeatRow `json:"heat,omitempty"`
	// Posts lists every original post briefly, so the AI can label topics
	// and the report can link ideas back to the post they build on.
	Posts []PostLite `json:"posts,omitempty"`
	// Coverage says which part of the week a capped report actually read,
	// e.g. "Posts from Nov 27 · replies from Dec 3, 2 PM (your latest 30)".
	// Empty when nothing was cut off.
	Coverage string   `json:"coverage,omitempty"`
	Notes    []string `json:"notes"`
}

// Input is everything Compute needs.
type Input struct {
	Posts           []model.Post
	Account         model.Account
	Window          model.Window
	Loc             *time.Location
	Prev            *Summary // last report's summary, if any
	RepliesCapped   bool
	OriginalsCapped bool
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

func pct(num, den int64) float64 {
	if den == 0 {
		return 0
	}
	return round1(float64(num) / float64(den) * 100)
}

func avg(sum int64, n int) int64 {
	if n == 0 {
		return 0
	}
	return int64(math.Round(float64(sum) / float64(n)))
}

func postURL(username, id string) string { return "https://x.com/" + username + "/status/" + id }

func toStat(p model.Post, username string, loc *time.Location) PostStat {
	t := p.CreatedAt.In(loc)
	return PostStat{
		ID: p.ID, Text: p.Text, URL: postURL(username, p.ID),
		Kind: string(p.Kind), Format: string(p.Format),
		Posted:      t.Format("Mon 3 PM"),
		ReplyTo:     p.InReplyToUsername,
		Impressions: p.Impressions, Engagements: p.Engagements(),
		Likes: p.Likes, Reposts: p.Reposts, Replies: p.Replies, Bookmarks: p.Bookmarks,
		ProfileClicks: p.ProfileClicks, LinkClicks: p.LinkClicks,
		ERPct: pct(p.Engagements(), p.Impressions),
	}
}

// Compute builds the full stats for one report window.
func Compute(in Input) Stats {
	loc := in.Loc
	if loc == nil {
		loc = time.UTC
	}
	var s Stats
	s.RepliesCapped = in.RepliesCapped
	s.OriginalsCapped = in.OriginalsCapped
	sum := &s.Summary
	sum.Followers = in.Account.Followers
	sum.PrivateMetrics = len(in.Posts) > 0

	var originals, replies []model.Post
	for _, p := range in.Posts {
		if !p.CreatedAt.Before(in.Window.End) || p.CreatedAt.Before(in.Window.Start) {
			continue // defensive: never count posts outside the window
		}
		if !p.HasPrivateMetrics {
			sum.PrivateMetrics = false
		}
		switch p.Kind {
		case model.KindPost:
			sum.Posts++
		case model.KindThread:
			sum.Threads++
		case model.KindQuote:
			sum.Quotes++
		case model.KindThreadPart:
			sum.ThreadParts++
		case model.KindReply:
			sum.Replies++
		}
		sum.Impressions += p.Impressions
		sum.Engagements += p.Engagements()
		sum.ProfileClicks += p.ProfileClicks
		sum.LinkClicks += p.LinkClicks
		switch {
		case p.IsOriginal():
			originals = append(originals, p)
			sum.OriginalImpressions += p.Impressions
			sum.OriginalProfileClicks += p.ProfileClicks
		case p.Kind == model.KindReply:
			replies = append(replies, p)
			sum.ReplyImpressions += p.Impressions
			sum.ReplyProfileClicks += p.ProfileClicks
		}
	}
	sum.Originals = len(originals)
	s.Coverage = coverage(originals, replies, in.OriginalsCapped, in.RepliesCapped, in.Window, loc)
	sum.EngagementRatePct = pct(sum.Engagements, sum.Impressions)
	sum.AvgOriginalImpressions = avg(sum.OriginalImpressions, len(originals))
	var origEng int64
	for _, p := range originals {
		origEng += p.Engagements()
	}
	sum.OriginalERPct = pct(origEng, sum.OriginalImpressions)
	sum.ReplyImpressionSharePct = pct(sum.ReplyImpressions, sum.Impressions)

	if in.Prev != nil {
		s.Prev = in.Prev
		d := sum.Followers - in.Prev.Followers
		sum.FollowersDelta = &d
		s.Deltas = deltas(*in.Prev, *sum)
		if s.Coverage != "" {
			// Part of the week wasn't read, so totals can't be compared with
			// last week. Follower count is always complete.
			var keep []Delta
			for _, d := range s.Deltas {
				if d.Metric == "followers" {
					keep = append(keep, d)
				}
			}
			s.Deltas = keep
		}
	}

	user := in.Account.Username
	s.Top, s.Bottom = topBottom(originals, user, loc)
	s.TopReplies = topReplies(replies, user, loc)
	s.Formats = groupBy(originals, func(p model.Post) string { return string(p.Format) })
	s.Kinds = groupBy(append(append([]model.Post{}, originals...), replies...), func(p model.Post) string {
		if p.Kind == model.KindReply {
			return "reply"
		}
		return string(p.Kind)
	})
	s.Hours, s.BestHours = hourBuckets(originals, loc)
	s.Days = days(in.Window, originals, replies, loc)
	s.Heat = heat(in.Window, originals, loc)
	s.Posts = lite(originals, user)
	s.ReplyTargets = replyTargets(replies)
	s.Signals = computeSignals(originals, replies, *sum, s.Days)
	s.Notes = notes(s)
	return s
}

func deltas(prev, curr Summary) []Delta {
	mk := func(name string, p, c float64) Delta {
		d := Delta{Metric: name, Prev: p, Curr: c}
		if p != 0 {
			v := math.Round((c - p) / p * 100)
			d.Pct = &v
		}
		return d
	}
	return []Delta{
		mk("impressions", float64(prev.Impressions), float64(curr.Impressions)),
		mk("engagement_rate_pct", prev.EngagementRatePct, curr.EngagementRatePct),
		mk("profile_clicks", float64(prev.ProfileClicks), float64(curr.ProfileClicks)),
		mk("originals", float64(prev.Originals), float64(curr.Originals)),
		mk("replies", float64(prev.Replies), float64(curr.Replies)),
	}
}

func topBottom(originals []model.Post, user string, loc *time.Location) (top, bottom []PostStat) {
	sorted := append([]model.Post{}, originals...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Impressions != sorted[j].Impressions {
			return sorted[i].Impressions > sorted[j].Impressions
		}
		return sorted[i].EngagementRate() > sorted[j].EngagementRate()
	})
	n := len(sorted)
	k := 3
	if n < 6 {
		k = n / 2 // keep top and bottom from overlapping
	}
	if n == 1 {
		k = 1
	}
	for i := 0; i < k && i < n; i++ {
		top = append(top, toStat(sorted[i], user, loc))
	}
	if n >= 4 {
		for i := n - 1; i >= n-k && i >= k; i-- {
			bottom = append(bottom, toStat(sorted[i], user, loc))
		}
	}
	return top, bottom
}

func topReplies(replies []model.Post, user string, loc *time.Location) []PostStat {
	sorted := append([]model.Post{}, replies...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].ProfileClicks != sorted[j].ProfileClicks {
			return sorted[i].ProfileClicks > sorted[j].ProfileClicks
		}
		return sorted[i].Impressions > sorted[j].Impressions
	})
	var out []PostStat
	for i := 0; i < 3 && i < len(sorted); i++ {
		out = append(out, toStat(sorted[i], user, loc))
	}
	return out
}

func groupBy(posts []model.Post, key func(model.Post) string) []Group {
	type acc struct {
		n          int
		impr, engs int64
	}
	m := map[string]*acc{}
	var order []string
	for _, p := range posts {
		k := key(p)
		if m[k] == nil {
			m[k] = &acc{}
			order = append(order, k)
		}
		m[k].n++
		m[k].impr += p.Impressions
		m[k].engs += p.Engagements()
	}
	var out []Group
	for _, k := range order {
		a := m[k]
		out = append(out, Group{Name: k, Count: a.n, AvgImpressions: avg(a.impr, a.n),
			AvgERPct: pct(a.engs, a.impr), Enough: a.n >= MinSample})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].AvgImpressions > out[j].AvgImpressions })
	return out
}

var bucketLabels = []string{"12–4 AM", "4–8 AM", "8 AM–12 PM", "12–4 PM", "4–8 PM", "8 PM–12 AM"}

func hourBuckets(originals []model.Post, loc *time.Location) ([]Bucket, *Bucket) {
	var count [6]int
	var impr [6]int64
	for _, p := range originals {
		i := p.CreatedAt.In(loc).Hour() / 4
		count[i]++
		impr[i] += p.Impressions
	}
	out := make([]Bucket, 6)
	var best *Bucket
	for i := range out {
		out[i] = Bucket{Label: bucketLabels[i], StartHour: i * 4, Count: count[i], AvgImpressions: avg(impr[i], count[i])}
	}
	for i := range out {
		if out[i].Count >= 2 && (best == nil || out[i].AvgImpressions > best.AvgImpressions) {
			b := out[i]
			best = &b
		}
	}
	return out, best
}

func days(w model.Window, originals, replies []model.Post, loc *time.Location) []DayPoint {
	var out []DayPoint
	idx := map[string]int{}
	for d := w.Start.In(loc); d.Before(w.End); d = d.AddDate(0, 0, 1) {
		idx[d.Format("2006-01-02")] = len(out)
		out = append(out, DayPoint{Label: d.Format("Mon")})
	}
	for _, p := range originals {
		if i, ok := idx[p.CreatedAt.In(loc).Format("2006-01-02")]; ok {
			out[i].Posts++
			out[i].Impressions += p.Impressions
		}
	}
	for _, p := range replies {
		if i, ok := idx[p.CreatedAt.In(loc).Format("2006-01-02")]; ok {
			out[i].Replies++
			out[i].Impressions += p.Impressions
		}
	}
	return out
}

func heat(w model.Window, originals []model.Post, loc *time.Location) []HeatRow {
	var rows []HeatRow
	idx := map[string]int{}
	for d := w.Start.In(loc); d.Before(w.End); d = d.AddDate(0, 0, 1) {
		idx[d.Format("2006-01-02")] = len(rows)
		rows = append(rows, HeatRow{Day: d.Format("Mon")})
	}
	sum := make([][6]int64, len(rows))
	for _, p := range originals {
		t := p.CreatedAt.In(loc)
		i, ok := idx[t.Format("2006-01-02")]
		if !ok {
			continue
		}
		b := t.Hour() / 4
		rows[i].Cells[b].Count++
		sum[i][b] += p.Impressions
	}
	for i := range rows {
		for b := range rows[i].Cells {
			rows[i].Cells[b].AvgImpressions = avg(sum[i][b], rows[i].Cells[b].Count)
		}
	}
	return rows
}

func lite(originals []model.Post, user string) []PostLite {
	out := make([]PostLite, 0, len(originals))
	for _, p := range originals {
		t := []rune(strings.Join(strings.Fields(p.Text), " "))
		if len(t) > 160 {
			t = append(t[:160], '…')
		}
		out = append(out, PostLite{ID: p.ID, Text: string(t), Format: string(p.Format), Kind: string(p.Kind),
			Impressions: p.Impressions, URL: postURL(user, p.ID)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Impressions > out[j].Impressions })
	return out
}

func replyTargets(replies []model.Post) []ReplyTarget {
	m := map[string]*ReplyTarget{}
	for _, p := range replies {
		name := p.InReplyToUsername
		if name == "" {
			name = "unknown"
		}
		t := m[strings.ToLower(name)]
		if t == nil {
			t = &ReplyTarget{Username: name}
			m[strings.ToLower(name)] = t
		}
		t.Replies++
		t.Impressions += p.Impressions
		t.ProfileClicks += p.ProfileClicks
	}
	var out []ReplyTarget
	for _, t := range m {
		out = append(out, *t)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ProfileClicks != out[j].ProfileClicks {
			return out[i].ProfileClicks > out[j].ProfileClicks
		}
		if out[i].Impressions != out[j].Impressions {
			return out[i].Impressions > out[j].Impressions
		}
		return out[i].Username < out[j].Username
	})
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

// coverage describes the time span a capped report really covers.
func coverage(originals, replies []model.Post, origCapped, repCapped bool, w model.Window, loc *time.Location) string {
	if !origCapped && !repCapped {
		return ""
	}
	earliest := func(ps []model.Post) time.Time {
		var t time.Time
		for _, p := range ps {
			if t.IsZero() || p.CreatedAt.Before(t) {
				t = p.CreatedAt
			}
		}
		return t
	}
	from := func(ps []model.Post, capped bool) string {
		if !capped || len(ps) == 0 {
			return "from " + w.Start.In(loc).Format("Jan 2")
		}
		return "from " + earliest(ps).In(loc).Format("Jan 2, 3 PM")
	}
	part := func(label string, ps []model.Post, capped bool, noun string) string {
		s := label + " " + from(ps, capped)
		if capped {
			s += fmt.Sprintf(" (your latest %d %s)", len(ps), noun)
		}
		return s
	}
	return part("Posts", originals, origCapped, "posts") + " · " + part("replies", replies, repCapped, "replies")
}

func notes(s Stats) []string {
	var n []string
	if s.Summary.Originals < 4 {
		n = append(n, "Fewer than 4 original posts this week, so comparisons are limited.")
	}
	if !s.Summary.PrivateMetrics && s.Summary.Originals+s.Summary.Replies > 0 {
		n = append(n, "Some posts came back without private metrics (profile and link clicks), so those totals may be incomplete.")
	}
	if s.OriginalsCapped {
		n = append(n, "You posted more than your plan covers, so only your most recent posts were analysed.")
	}
	if s.RepliesCapped {
		n = append(n, "Your plan's reply limit was reached, so only your most recent replies were analysed.")
	}
	return n
}

// BlockLabel names a 4-hour block 0..5, e.g. 2 -> "8 AM–12 PM".
func BlockLabel(i int) string {
	if i < 0 || i >= len(bucketLabels) {
		return ""
	}
	return bucketLabels[i]
}
