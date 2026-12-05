package xapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCampaignReads(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/tweets":
			if q.Get("ids") != "11,22,33" || !strings.Contains(q.Get("expansions"), "author_id") {
				t.Errorf("lookup query: %v", q)
			}
			json.NewEncoder(w).Encode(map[string]any{
				"data": []any{
					map[string]any{"id": "11", "text": "launch", "author_id": "u1", "conversation_id": "11", "created_at": "2026-12-01T10:00:00Z",
						"public_metrics": map[string]any{"impression_count": 1000, "like_count": 50, "retweet_count": 5, "reply_count": 7, "quote_count": 2, "bookmark_count": 3}},
					map[string]any{"id": "22", "text": "b", "author_id": "u2", "conversation_id": "22", "created_at": "2026-12-02T10:00:00Z",
						"public_metrics": map[string]any{"impression_count": 10}},
				},
				"includes": map[string]any{"users": []any{
					map[string]any{"id": "u1", "username": "alice", "name": "Alice", "public_metrics": map[string]any{"followers_count": 500}},
					map[string]any{"id": "u2", "username": "bob", "name": "Bob", "public_metrics": map[string]any{"followers_count": 90}},
				}},
				"errors": []any{map[string]any{"value": "33", "title": "Not Found Error"}},
			})
		case r.URL.Path == "/tweets/11/quote_tweets":
			if q.Get("max_results") != "10" {
				t.Errorf("quote page size %s", q.Get("max_results"))
			}
			json.NewEncoder(w).Encode(map[string]any{"data": []any{
				map[string]any{"id": "q1", "text": "nice", "author_id": "x"}, map[string]any{"id": "q2", "text": "meh", "author_id": "y"}}})
		case r.URL.Path == "/tweets/search/recent":
			if q.Get("query") != "conversation_id:11 is:reply -is:retweet" {
				t.Errorf("search query %q", q.Get("query"))
			}
			json.NewEncoder(w).Encode(map[string]any{"data": []any{
				map[string]any{"id": "r1", "text": "thanks all", "author_id": "u1"}, // the author: skipped
				map[string]any{"id": "r2", "text": "does it work with stripe?", "author_id": "z"},
				map[string]any{"id": "r3", "text": "signed up", "author_id": "w"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	cost := &Cost{PostRate: 0.005, UserRate: 0.01}
	c := New("tok", cost)
	c.base = srv.URL
	ctx := context.Background()

	posts, authors, err := c.PostsByIDs(ctx, []string{"11", "22", "33"})
	if err != nil || len(posts) != 2 || authors["u1"].Followers != 500 || posts[0].Engagements() != 67 || posts[0].Impressions != 1000 {
		t.Fatalf("lookup: %+v %+v %v", posts, authors, err)
	}
	quotes, err := c.QuotePosts(ctx, "11", 5)
	if err != nil || len(quotes) != 2 {
		t.Fatalf("quotes: %+v %v", quotes, err)
	}
	replies, err := c.RecentReplies(ctx, "11", "u1", 30)
	if err != nil || len(replies) != 2 || replies[0].ID != "r2" {
		t.Fatalf("replies: %+v %v", replies, err)
	}
	// 2 posts + 2 quotes + 3 replies read (the author's own reply is still billed), 2 users.
	if cost.PostReads != 7 || cost.UserReads != 2 {
		t.Fatalf("cost: posts %d users %d", cost.PostReads, cost.UserReads)
	}
}
