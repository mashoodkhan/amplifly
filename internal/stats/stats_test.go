package stats

import (
	"testing"
	"time"

	"amplifly/internal/model"
)

func TestComputeCountsAndWindow(t *testing.T) {
	loc := time.UTC
	w := model.Window{Start: time.Date(2026, 11, 19, 0, 0, 0, 0, loc), End: time.Date(2026, 11, 26, 0, 0, 0, 0, loc)}
	at := func(d, h int) time.Time { return w.Start.AddDate(0, 0, d).Add(time.Duration(h) * time.Hour) }
	posts := []model.Post{
		{ID: "1", Kind: model.KindPost, Format: model.FormatImage, CreatedAt: at(0, 21), Impressions: 10000, Likes: 400, Bookmarks: 100, ProfileClicks: 50, HasPrivateMetrics: true},
		{ID: "2", Kind: model.KindPost, Format: model.FormatText, CreatedAt: at(1, 9), Impressions: 1000, Likes: 10, HasPrivateMetrics: true},
		{ID: "3", Kind: model.KindReply, Format: model.FormatText, CreatedAt: at(2, 12), Impressions: 500, Likes: 5, ProfileClicks: 7, InReplyToUsername: "a", HasPrivateMetrics: true},
		{ID: "4", Kind: model.KindReply, Format: model.FormatText, CreatedAt: at(2, 13), Impressions: 300, ProfileClicks: 1, InReplyToUsername: "b", HasPrivateMetrics: true},
		// outside window: must be ignored
		{ID: "5", Kind: model.KindPost, Format: model.FormatText, CreatedAt: w.End, Impressions: 99999, HasPrivateMetrics: true},
	}
	prev := &Summary{Impressions: 9000, Followers: 100}
	s := Compute(Input{Posts: posts, Account: model.Account{Username: "me", Followers: 110}, Window: w, Loc: loc, Prev: prev})

	if s.Summary.Impressions != 11800 {
		t.Fatalf("impressions = %d, want 11800", s.Summary.Impressions)
	}
	if s.Summary.Originals != 2 || s.Summary.Replies != 2 {
		t.Fatalf("originals=%d replies=%d", s.Summary.Originals, s.Summary.Replies)
	}
	if s.Summary.ReplyProfileClicks != 8 || s.Summary.ProfileClicks != 58 {
		t.Fatalf("profile clicks: replies=%d total=%d", s.Summary.ReplyProfileClicks, s.Summary.ProfileClicks)
	}
	if *s.Summary.FollowersDelta != 10 {
		t.Fatalf("followers delta = %d", *s.Summary.FollowersDelta)
	}
	if s.Deltas[0].Pct == nil || *s.Deltas[0].Pct != 31 { // (11800-9000)/9000 = 31.1%
		t.Fatalf("impressions delta = %v", s.Deltas[0].Pct)
	}
	if s.Top[0].ID != "1" {
		t.Fatalf("top post = %s", s.Top[0].ID)
	}
	if len(s.Bottom) != 0 {
		t.Fatalf("with 2 originals there should be no bottom list, got %d", len(s.Bottom))
	}
	if s.ReplyTargets[0].Username != "a" {
		t.Fatalf("best reply target = %s", s.ReplyTargets[0].Username)
	}
	for _, g := range s.Formats {
		if g.Enough {
			t.Fatalf("format %s marked as enough data with %d posts", g.Name, g.Count)
		}
	}
	if len(s.Notes) == 0 {
		t.Fatal("expected a low-sample note")
	}
}

func TestCompare(t *testing.T) {
	loc := time.UTC
	at := time.Date(2026, 11, 20, 10, 0, 0, 0, loc)
	posts := []model.Post{
		{ID: "1", Kind: model.KindPost, Format: model.FormatImage, CreatedAt: at, Impressions: 1000, Likes: 40, Reposts: 10},
		{ID: "2", Kind: model.KindPost, Format: model.FormatImage, CreatedAt: at, Impressions: 3000, Likes: 90},
		{ID: "3", Kind: model.KindThread, Format: model.FormatText, CreatedAt: at, Impressions: 2000, Likes: 10},
		{ID: "4", Kind: model.KindPost, Format: model.FormatImage, CreatedAt: at, Impressions: 2000, Likes: 10},
	}
	c := Compare(model.Account{Username: "rival", Followers: 900}, posts, false, loc)
	if c.Posts != 4 || c.Impressions != 8000 || c.AvgImpressions != 2000 {
		t.Fatalf("counts: %+v", c)
	}
	if c.ERPct != 2 { // 160 / 8000
		t.Fatalf("ER = %v", c.ERPct)
	}
	if c.Top == nil || c.Top.ID != "2" || c.Top.URL != "https://x.com/rival/status/2" {
		t.Fatalf("top = %+v", c.Top)
	}
	if c.BestFormat != "image" { // 3 image posts, only group with enough data
		t.Fatalf("best format = %q", c.BestFormat)
	}
	if e := Compare(model.Account{Username: "quiet"}, nil, false, loc); e.Posts != 0 || e.Top != nil || e.ERPct != 0 {
		t.Fatalf("empty: %+v", e)
	}
}

func TestComputeMidweek(t *testing.T) {
	at := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	posts := []model.Post{
		{ID: "a", Kind: model.KindPost, CreatedAt: at, Impressions: 3000, Likes: 60},
		{ID: "b", Kind: model.KindThread, CreatedAt: at, Impressions: 1000, Likes: 20},
		{ID: "c", Kind: model.KindReply, CreatedAt: at, Impressions: 9000},
	}
	prev := &Stats{Summary: Summary{AvgOriginalImpressions: 1500},
		Days: []DayPoint{{Posts: 1}, {Posts: 2}, {Posts: 0}, {Posts: 1}, {Posts: 1}, {Posts: 3}, {Posts: 1}}}
	m := ComputeMidweek(posts, model.Account{Username: "me"}, false, time.UTC, prev)
	if m.Posts != 2 || m.Impressions != 4000 || m.AvgImpressions != 2000 || m.ERPct != 2 {
		t.Fatalf("got %+v", m)
	}
	if m.Best == nil || m.Best.ID != "a" {
		t.Fatalf("best = %+v", m.Best)
	}
	if !m.HasPrev || m.PrevPostsSameDays != 5 || m.PrevAvgImpressions != 1500 {
		t.Fatalf("prev: %+v", m)
	}
	if n := ComputeMidweek(nil, model.Account{}, false, time.UTC, nil); n.HasPrev || n.Best != nil {
		t.Fatalf("empty: %+v", n)
	}
}

func TestSignals(t *testing.T) {
	loc := time.UTC
	w := model.Window{Start: time.Date(2026, 11, 19, 0, 0, 0, 0, loc), End: time.Date(2026, 11, 26, 0, 0, 0, 0, loc)}
	at := func(d int) time.Time { return w.Start.AddDate(0, 0, d).Add(10 * time.Hour) }
	posts := []model.Post{
		{ID: "a", Kind: model.KindPost, CreatedAt: at(0), Impressions: 6000, Bookmarks: 30, Reposts: 10, Quotes: 2, Replies: 12, ProfileClicks: 60, HasPrivateMetrics: true},
		{ID: "b", Kind: model.KindPost, CreatedAt: at(1), Impressions: 2000, Bookmarks: 2, Replies: 4, ProfileClicks: 6, HasPrivateMetrics: true},
		{ID: "c", Kind: model.KindPost, CreatedAt: at(1), Impressions: 2000, ProfileClicks: 4, HasPrivateMetrics: true},
		{ID: "r1", Kind: model.KindReply, CreatedAt: at(3), Impressions: 500, ProfileClicks: 10, InReplyToUserID: "9", HasPrivateMetrics: true},
		{ID: "r2", Kind: model.KindReply, CreatedAt: at(3), Impressions: 300, ProfileClicks: 2, InReplyToUserID: "9", HasPrivateMetrics: true},
	}
	prev := &Summary{Followers: 1000}
	st := Compute(Input{Posts: posts, Account: model.Account{Username: "me", Followers: 1054}, Window: w, Loc: loc, Prev: prev})
	g := st.Signals
	// average original = 10000/3 = 3333: only "a" beats it
	if g.HitPosts != 1 || g.HitRatePct != 33.3 || g.TopSharePct != 60 {
		t.Fatalf("hit/top: %+v", g)
	}
	if g.SavesPer1k != 3.2 || g.SharesPer1k != 1.2 || g.TalksPer1k != 1.6 { // 32, 12, 16 per 10k originals impressions
		t.Fatalf("rates: %+v", g)
	}
	if g.PostPull1k != 7 || g.ReplyPull1k != 15 || g.PullPer1k != 7.6 { // 70/10000, 12/800, 82/10800
		t.Fatalf("pull: %+v", g)
	}
	if !g.HasFollows || g.FollowsPer10 != 50 { // 54 / 10800 * 10000
		t.Fatalf("follows: %+v", g)
	}
	if g.AvgPerReply != 400 || g.RepliesPerPost != 8.3 { // 3333 / 400
		t.Fatalf("replies: %+v", g)
	}
	if g.ActiveDays != 3 || g.WindowDays != 7 {
		t.Fatalf("days: %+v", g)
	}
}

func TestCoverageWhenCapped(t *testing.T) {
	loc := time.UTC
	w := model.Window{Start: time.Date(2026, 11, 27, 0, 0, 0, 0, loc), End: time.Date(2026, 12, 4, 0, 0, 0, 0, loc)}
	posts := []model.Post{
		{ID: "1", Kind: model.KindPost, CreatedAt: time.Date(2026, 11, 28, 10, 0, 0, 0, loc), Impressions: 1000},
		{ID: "2", Kind: model.KindReply, CreatedAt: time.Date(2026, 12, 3, 14, 0, 0, 0, loc), Impressions: 50},
		{ID: "3", Kind: model.KindReply, CreatedAt: time.Date(2026, 12, 3, 18, 0, 0, 0, loc), Impressions: 50},
	}
	prev := &Summary{Impressions: 5000, Followers: 10}
	s := Compute(Input{Posts: posts, Window: w, Loc: loc, RepliesCapped: true, Prev: prev, Account: model.Account{Followers: 12}})
	want := "Posts from Nov 27 · replies from Dec 3, 2 PM (your latest 2 replies)"
	if s.Coverage != want {
		t.Fatalf("coverage %q, want %q", s.Coverage, want)
	}
	for _, d := range s.Deltas {
		if d.Metric != "followers" {
			t.Fatalf("partial week compared with last week: %s", d.Metric)
		}
	}
	if Compute(Input{Posts: posts, Window: w, Loc: loc}).Coverage != "" {
		t.Fatal("coverage set without a cap")
	}
}
