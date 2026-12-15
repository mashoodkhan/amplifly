package finder

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

type fakeSrc struct {
	search map[string][]Post
	users  map[string][]Post
}

func (f fakeSrc) Search(_ context.Context, q string, _ int) ([]Post, error) {
	for k, v := range f.search {
		if strings.Contains(q, k) {
			return v, nil
		}
	}
	return nil, nil
}
func (f fakeSrc) UserPosts(_ context.Context, h string) ([]Post, error) { return f.users[h], nil }

func posts(h string, followers int64, views ...int64) []Post {
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	var out []Post
	for i, v := range views {
		out = append(out, Post{ID: fmt.Sprint(h, i), URL: "https://x.com/" + h + "/status/" + fmt.Sprint(i), Views: v, Likes: v / 50, Replies: v / 500,
			Text: "notes on ai agents and devops", Created: now.Add(-time.Duration(i+2) * 24 * time.Hour), Author: Author{Handle: h, Name: h, Followers: followers}})
	}
	return out
}

func TestRunRanksRealReachAboveBigFollowerCounts(t *testing.T) {
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	good := posts("good", 20000, 9000, 12000, 8000, 15000, 10000)
	inflated := posts("inflated", 200000, 600, 700, 650, 800, 750) // big account, tiny reach
	src := fakeSrc{
		search: map[string][]Post{"ai agents": append(good[:2:2], inflated[:2]...)},
		users:  map[string][]Post{"good": good, "inflated": inflated},
	}
	got, seen, err := Run(context.Background(), src, Request{Keywords: []string{"ai agents"}}, now)
	if err != nil || seen != 2 || len(got) != 2 {
		t.Fatalf("got %d creators, seen %d, err %v", len(got), seen, err)
	}
	if got[0].Handle != "good" {
		t.Fatalf("expected real reach first, got %s", got[0].Handle)
	}
	if got[0].MedianViews != 10000 || got[0].PriceLow != 60 || got[0].PriceHigh != 150 {
		t.Fatalf("median/price wrong: %+v", got[0])
	}
	if len(got[1].Flags) == 0 || !strings.Contains(got[1].Flags[0], "Low reach") {
		t.Fatalf("inflated account should be flagged: %v", got[1].Flags)
	}
}

func TestFollowerRangeAndAds(t *testing.T) {
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	a := posts("a", 5000, 2000, 2500, 3000, 2200, 2400)
	a[0].Text = "loving this tool #ad"
	a[0].Views = 400
	big := posts("big", 900000, 50000, 60000, 70000)
	src := fakeSrc{search: map[string][]Post{"devops": {a[1], big[0]}}, users: map[string][]Post{"a": a, "big": big}}
	got, _, err := Run(context.Background(), src, Request{Keywords: []string{"devops"}, MaxFollowers: 100000}, now)
	if err != nil || len(got) != 1 || got[0].Handle != "a" {
		t.Fatalf("range filter: %+v %v", got, err)
	}
	if got[0].Sponsored != 1 || got[0].SponsoredMedian != 400 {
		t.Fatalf("ads: %+v", got[0])
	}
	found := false
	for _, f := range got[0].Flags {
		found = found || strings.Contains(f, "sponsored posts")
	}
	if !found {
		t.Fatalf("weak sponsored posts should be flagged: %v", got[0].Flags)
	}
}

func TestQueryAndKeywords(t *testing.T) {
	if q := Query("ai agents", "en"); q != `"ai agents" -filter:replies -filter:retweets min_faves:10 lang:en` {
		t.Fatal(q)
	}
	if k := ParseKeywords("devops, Devops, kubernetes\nai agents,x,llm,rag,mcp,evals,a1,b2,c3"); len(k) != 8 || k[2] != "ai agents" {
		t.Fatalf("%q", k)
	}
	if roundPrice(87) != 85 || roundPrice(143) != 140 || roundPrice(1234) != 1250 || roundPrice(1) != 5 {
		t.Fatal("rounding")
	}
}

func TestFitSettleAndPrice(t *testing.T) {
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	if !Matches("Cursor is the best AI coding assistant", []string{"ai coding tools"}) || Matches("I love coding at night", []string{"ai coding tools"}) {
		t.Fatal("topic matching wrong")
	}
	if Matches("said it again", []string{"ai"}) || !Matches("new AI model out", []string{"ai"}) {
		t.Fatal("whole-word matching wrong")
	}
	// An account with one lucky post is only a marked close match.
	off := posts("off", 10000, 5000, 5000, 5000, 5000, 5000)
	for i := range off {
		off[i].Text = "career tips"
	}
	off[0].Text = "ai agents are wild"
	src := fakeSrc{search: map[string][]Post{"ai agents": {off[0]}}, users: map[string][]Post{"off": off}}
	if got, _, _ := Run(context.Background(), src, Request{Keywords: []string{"ai agents"}}, now); len(got) != 1 || !got[0].Close {
		t.Fatalf("close match not marked: %+v", got)
	}
	// A post from an hour ago doesn't drag typical views down.
	ps := posts("s", 10000, 2000, 2000, 2000, 2000, 2000)
	ps = append(ps, Post{ID: "new", Views: 10, Created: now.Add(-time.Hour), Author: ps[0].Author})
	c := Score(ps[0].Author, ps, now)
	if c.MedianViews != 2000 || c.PriceLow != 10 || c.PriceHigh != 30 {
		t.Fatalf("settle/price: %+v", c)
	}
	if roundPrice(0.5*6) == 0 {
		t.Fatal("price zero")
	}
}

func TestSizeAndCloseMatchesFillLast(t *testing.T) {
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	users := map[string][]Post{}
	var hits []Post
	for i := 0; i < 15; i++ {
		h := fmt.Sprintf("s%d", i)
		ps := posts(h, 10000, 3000, 3000, 3000, 3000, 3000)
		if i >= 10 { // last five: only one post on topic
			for j := 1; j < len(ps); j++ {
				ps[j].Text = "weekend photos"
			}
		}
		users[h] = ps
		hits = append(hits, ps[0])
	}
	src := fakeSrc{search: map[string][]Post{"ai agents": hits}, users: users}
	got, _, err := Run(context.Background(), src, Request{Keywords: []string{"ai agents"}, Size: 12}, now)
	if err != nil || len(got) != 12 {
		t.Fatalf("want 12, got %d (%v)", len(got), err)
	}
	for i, c := range got {
		if (i < 10) == c.Close {
			t.Fatalf("strong matches must come first: #%d close=%v", i, c.Close)
		}
	}
	if (Request{Size: 500}).Want() != MaxSize || (Request{}).Want() != ShortlistSize {
		t.Fatal("Want bounds")
	}
}
