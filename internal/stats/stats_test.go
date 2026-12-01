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
