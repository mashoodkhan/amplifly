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
			Created: now.Add(-time.Duration(i) * 24 * time.Hour), Author: Author{Handle: h, Name: h, Followers: followers}})
	}
	return out
}

func TestRunRanksRealReachAboveBigFollowerCounts(t *testing.T) {
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	good := posts("good", 20000, 9000, 12000, 8000, 15000, 10000)
	inflated := posts("inflated", 200000, 300, 400, 250, 500, 350) // big account, tiny reach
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
	a := posts("a", 5000, 2000, 2500, 3000, 2200)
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
	if k := ParseKeywords("devops, Devops, kubernetes\nai agents,x,llm,rag,mcp,evals"); len(k) != 5 || k[2] != "ai agents" {
		t.Fatalf("%q", k)
	}
	if roundPrice(87) != 85 || roundPrice(143) != 140 || roundPrice(1234) != 1250 || roundPrice(1) != 5 {
		t.Fatal("rounding")
	}
}
