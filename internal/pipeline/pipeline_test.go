package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"amplifly/internal/config"
	"amplifly/internal/crypto"
	"amplifly/internal/grok"
	"amplifly/internal/insights"
	"amplifly/internal/model"
	"amplifly/internal/plans"
	"amplifly/internal/report"
	"amplifly/internal/stats"
	"amplifly/internal/store"
	"amplifly/internal/window"
	"amplifly/internal/xapi"
)

const selfID = "42"

type ftweet struct {
	id, text, created, replyTo, kind, media string
	impr, likes, bm, profile                int64
}

// fakeX serves /users/me and /users/:id/tweets like the X API v2.
func fakeX(t *testing.T, w model.Window, calls *int32) *httptest.Server {
	at := func(d, h int) string {
		return w.Start.AddDate(0, 0, d).Add(time.Duration(h) * time.Hour).UTC().Format(time.RFC3339)
	}
	originals := []ftweet{
		{id: "100", text: "meme about prod", created: at(0, 15), kind: "post", media: "m1", impr: 20000, likes: 900, bm: 50, profile: 80},
		{id: "101", text: "thread on aws costs 🧵", created: at(1, 14), kind: "post", impr: 12000, likes: 300, bm: 200, profile: 40},
		{id: "102", text: "blog link", created: at(2, 8), kind: "post", impr: 800, likes: 4, profile: 1},
		{id: "103", text: "hot take on helm", created: at(3, 16), kind: "post", impr: 5000, likes: 120, profile: 9},
	}
	replies := []ftweet{
		{id: "200", text: "@big_acct conntrack limits, bumped nf_conntrack_max", created: at(4, 6), replyTo: "7", kind: "reply", impr: 3000, likes: 40, profile: 25},
		{id: "201", text: "@small great point!", created: at(4, 7), replyTo: "8", kind: "reply", impr: 90, likes: 1},
		{id: "202", text: "2/ step one: rightsizing", created: at(1, 14), replyTo: selfID, kind: "self", impr: 2000, likes: 20},
		{id: "203", text: "@small so true", created: at(5, 7), replyTo: "8", kind: "reply", impr: 70},
	}
	toJSON := func(f ftweet) map[string]any {
		m := map[string]any{
			"id": f.id, "text": f.text, "created_at": f.created, "conversation_id": f.id,
			"public_metrics":     map[string]any{"like_count": f.likes, "bookmark_count": f.bm, "retweet_count": 0, "reply_count": 0, "quote_count": 0, "impression_count": f.impr},
			"non_public_metrics": map[string]any{"impression_count": f.impr, "user_profile_clicks": f.profile, "url_link_clicks": 0},
		}
		if f.replyTo != "" {
			m["in_reply_to_user_id"] = f.replyTo
			m["referenced_tweets"] = []any{map[string]any{"type": "replied_to", "id": "999"}}
			if f.kind == "self" {
				m["conversation_id"] = "101"
			}
		}
		if f.media != "" {
			m["attachments"] = map[string]any{"media_keys": []string{f.media}}
		}
		if f.id == "102" {
			m["entities"] = map[string]any{"urls": []any{map[string]any{"expanded_url": "https://blog.example.com/x"}}}
		}
		return m
	}
	includes := map[string]any{
		"media": []any{map[string]any{"media_key": "m1", "type": "photo"}},
		"users": []any{map[string]any{"id": "7", "username": "big_acct"}, map[string]any{"id": "8", "username": "small"}},
	}

	return httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(calls, 1)
		if r.Header.Get("Authorization") != "Bearer access-1" {
			rw.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/users/me":
			json.NewEncoder(rw).Encode(map[string]any{"data": map[string]any{"id": selfID, "username": "tester", "name": "Tester",
				"public_metrics": map[string]any{"followers_count": 1500, "following_count": 300}}})
		case r.URL.Path == "/users/"+selfID+"/tweets":
			q := r.URL.Query()
			if !strings.Contains(q.Get("tweet.fields"), "non_public_metrics") {
				t.Errorf("non_public_metrics not requested")
			}
			var data []any
			meta := map[string]any{}
			if strings.Contains(q.Get("exclude"), "replies") {
				for _, o := range originals {
					data = append(data, toJSON(o))
				}
			} else if q.Get("pagination_token") == "" {
				// page 1: newest first -> replies, then the self-reply
				for _, o := range []ftweet{replies[3], replies[1], replies[0]} {
					data = append(data, toJSON(o))
				}
				meta["next_token"] = "p2"
			} else {
				for _, o := range append([]ftweet{replies[2]}, originals...) {
					data = append(data, toJSON(o))
				}
			}
			json.NewEncoder(rw).Encode(map[string]any{"data": data, "includes": includes, "meta": meta})
		default:
			http.NotFound(rw, r)
		}
	}))
}

// fakeGrok returns an invented number first, then a clean answer.
func fakeGrok(t *testing.T, calls *int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(calls, 1)
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "FACTS") {
			t.Errorf("facts not sent to grok")
		}
		var content string
		if n == 1 {
			content = `{"headline":"You got 99,999 impressions this week.","top":[{"id":"100","why":"Memes work."}],"bottom":[],"do":["Post more memes, they get 9x reach."],"dont":["Stop generic replies."],"ideas":[{"hook":"5 prod mistakes","format":"image","why":"Fits your memes."}],"reply_insight":"Replies helped."}`
		} else {
			content = `{"headline":"You got 42,960 impressions this week, mostly from one image meme.","top":[{"id":"100","why":"The meme got 20,000 impressions and 80 profile clicks."}],"bottom":[],"do":["Reply to @big_acct more: 25 profile clicks from one reply."],"dont":["Skip replies like great point, they got almost no reach."],"ideas":[{"hook":"5 prod mistakes I made","format":"image","why":"Same meme style as your top post."}],"reply_insight":"One specific reply brought 25 profile clicks."}`
		}
		json.NewEncoder(rw).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}},
			"usage":   map[string]any{"prompt_tokens": 1000, "completion_tokens": 200},
		})
	}))
}

func TestRunEndToEnd(t *testing.T) {
	loc := time.UTC
	w := window.Weekly(time.Date(2026, 11, 27, 9, 0, 0, 0, loc), loc)

	var xCalls, gCalls int32
	xs := fakeX(t, w, &xCalls)
	defer xs.Close()
	gs := fakeGrok(t, &gCalls)
	defer gs.Close()
	xapi.BaseURL = xs.URL

	key := make([]byte, 32)
	box, _ := crypto.NewBox(key)
	st, err := store.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	acc, _ := box.Seal("access-1")
	ref, _ := box.Seal("refresh-1")
	if err := st.UpsertUser(model.User{ID: selfID, Username: "tester", Timezone: "UTC", Plan: "starter",
		AccessTokenEnc: acc, RefreshTokenEnc: ref, TokenExpiry: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	g := grok.New("key", "test-model")
	g.BaseURL = gs.URL
	cfg := config.Config{XPostReadUSD: 0.005, XUserReadUSD: 0.01}
	r := &Runner{Cfg: cfg, Store: st, Box: box, OAuth: &xapi.OAuth{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Writer: &insights.Writer{Grok: g, MaxRetries: 2}}

	rep, err := r.Run(context.Background(), selfID, w)
	if err != nil {
		t.Fatal(err)
	}
	s := rep.Stats.Summary
	// originals 20000+12000+800+5000 = 37800; replies 3000+90+70 = 3160; thread part 2000
	if s.Originals != 4 || s.Threads != 1 || s.ThreadParts != 1 {
		t.Errorf("originals=%d threads=%d thread_parts=%d, want 4/1/1", s.Originals, s.Threads, s.ThreadParts)
	}
	if s.Replies != 3 || rep.Stats.RepliesCapped {
		t.Errorf("replies = %d capped=%v, want 3 and not capped", s.Replies, rep.Stats.RepliesCapped)
	}
	if s.Impressions != 37800+3160+2000 {
		t.Errorf("impressions = %d, want %d", s.Impressions, 37800+3160+2000)
	}
	if rep.Stats.Top[0].ID != "100" || rep.Stats.Top[0].Format != "image" {
		t.Errorf("top = %+v", rep.Stats.Top[0])
	}
	if rep.Insights.Source != "grok" {
		t.Errorf("insights source = %s", rep.Insights.Source)
	}
	if gCalls != 2 {
		t.Errorf("grok calls = %d, want 2 (retry after invented number)", gCalls)
	}
	if strings.Contains(rep.Insights.Headline, "99,999") {
		t.Errorf("invented number reached the report: %s", rep.Insights.Headline)
	}
	// billable reads: 4 originals + 3 replies + 1 thread part (originals repeated in pass 2 are not billed again)
	if rep.XPostReads != 8 {
		t.Errorf("post reads = %d, want 8", rep.XPostReads)
	}
	if got := fmt.Sprintf("%.3f", rep.XCostUSD); got != "0.050" {
		t.Errorf("cost = %s, want 0.050", got)
	}
	if _, err := r.Run(context.Background(), selfID, w); err == nil {
		t.Error("second run for the same window should be refused")
	}

	// Free plan: same numbers, but no AI calls at all.
	u, _, _ := st.GetUser(selfID)
	u.Plan = "free"
	st.UpsertUser(u)
	before := gCalls
	w2 := window.Weekly(time.Date(2026, 12, 4, 9, 0, 0, 0, loc), loc)
	free, err := r.Run(context.Background(), selfID, w2)
	if err != nil {
		t.Fatal(err)
	}
	if gCalls != before || free.Insights.Source != "rules" || !free.FreeTier {
		t.Errorf("free report used AI: calls %d -> %d, source %s, free %v", before, gCalls, free.Insights.Source, free.FreeTier)
	}
}

// testpro keeps the competitor and mid-week features covered while no plan
// on sale includes them.
func init() {
	plans.All["testpro"] = plans.Limits{Name: "TestPro", WeeklyReports: true, OriginalCap: 80, ReplyCap: 300, MaxPostReads: 390,
		NicheTrends: true, Ideas: 5, Competitors: 3, MidWeekCheck: true, WeekOverWeek: true, FullReplyStats: true}
}

func TestCompetitors(t *testing.T) {
	loc := time.UTC
	w := window.Weekly(time.Date(2026, 11, 27, 9, 0, 0, 0, loc), loc)
	in := w.Start.Add(26 * time.Hour).Format(time.RFC3339)
	tw := func(id string, impr, likes int) map[string]any {
		return map[string]any{"id": id, "text": "post " + id, "created_at": in, "conversation_id": id,
			"public_metrics": map[string]any{"impression_count": impr, "like_count": likes}}
	}
	var lookups []string
	xs := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/users/me":
			json.NewEncoder(rw).Encode(map[string]any{"data": map[string]any{"id": selfID, "username": "tester", "public_metrics": map[string]any{"followers_count": 10}}})
		case r.URL.Path == "/users/"+selfID+"/tweets":
			json.NewEncoder(rw).Encode(map[string]any{"meta": map[string]any{"result_count": 0}})
		case strings.HasPrefix(r.URL.Path, "/users/by/username/"):
			name := strings.TrimPrefix(r.URL.Path, "/users/by/username/")
			lookups = append(lookups, name)
			if name == "ghost" {
				json.NewEncoder(rw).Encode(map[string]any{"errors": []any{map[string]any{"title": "Not Found Error"}}})
				return
			}
			json.NewEncoder(rw).Encode(map[string]any{"data": map[string]any{"id": "R_" + name, "username": name, "public_metrics": map[string]any{"followers_count": 5000}}})
		case r.URL.Path == "/users/R_rival/tweets":
			if strings.Contains(r.URL.Query().Get("tweet.fields"), "non_public") {
				t.Error("asked for private metrics of someone else's posts")
			}
			json.NewEncoder(rw).Encode(map[string]any{"data": []any{tw("1", 4000, 100), tw("2", 1000, 10)}, "meta": map[string]any{"result_count": 2}})
		case strings.HasSuffix(r.URL.Path, "/tweets"):
			json.NewEncoder(rw).Encode(map[string]any{"meta": map[string]any{"result_count": 0}})
		default:
			http.NotFound(rw, r)
		}
	}))
	defer xs.Close()
	xapi.BaseURL = xs.URL

	box, _ := crypto.NewBox(make([]byte, 32))
	st, _ := store.NewFileStore(t.TempDir())
	acc, _ := box.Seal("access-1")
	st.UpsertUser(model.User{ID: selfID, Username: "tester", Timezone: "UTC", Plan: "testpro", AccessTokenEnc: acc,
		TokenExpiry: time.Now().Add(time.Hour), Competitors: []string{"rival", "ghost", "third", "fourth"}})
	r := &Runner{Cfg: config.Config{XPostReadUSD: 0.005, XUserReadUSD: 0.01}, Store: st, Box: box, OAuth: &xapi.OAuth{},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Writer: &insights.Writer{}}
	rep, err := r.Run(context.Background(), selfID, w)
	if err != nil {
		t.Fatal(err)
	}
	if len(lookups) != 3 || len(rep.Competitors) != 3 {
		t.Fatalf("Pro tracks 3 competitors, looked up %v, got %d", lookups, len(rep.Competitors))
	}
	c := rep.Competitors[0]
	if c.Username != "rival" || c.Posts != 2 || c.AvgImpressions != 2500 || c.Top == nil || c.Top.ID != "1" {
		t.Fatalf("rival = %+v", c)
	}
	if rep.Competitors[1].Error == "" {
		t.Fatal("missing account should show a note, not fail the report")
	}
	// cost: 2 competitor posts, 1 own profile + 3 competitor lookups (incl. the missing one)
	if rep.XPostReads != 2 || fmt.Sprintf("%.3f", rep.XCostUSD) != "0.050" {
		t.Fatalf("reads=%d cost=%.3f", rep.XPostReads, rep.XCostUSD)
	}
	html, err := report.Render(rep, "http://app.test")
	if err != nil || !strings.Contains(string(html), "How you compare") || !strings.Contains(string(html), "@rival") {
		t.Fatalf("comparison not rendered: %v", err)
	}

	// Creator doesn't include competitors: nothing fetched.
	u, _, _ := st.GetUser(selfID)
	u.Plan = "creator"
	st.UpsertUser(u)
	lookups = nil
	w2 := window.Weekly(time.Date(2026, 12, 4, 9, 0, 0, 0, loc), loc)
	rep2, err := r.Run(context.Background(), selfID, w2)
	if err != nil || len(rep2.Competitors) != 0 || len(lookups) != 0 {
		t.Fatalf("creator fetched competitors: %v %v", err, lookups)
	}
}

func TestRunMidweek(t *testing.T) {
	ist, _ := time.LoadLocation("Asia/Kolkata")
	w := window.Midweek(time.Date(2026, 12, 1, 9, 0, 0, 0, ist), ist)
	in := w.Start.Add(30 * time.Hour).Format(time.RFC3339)
	xs := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/me":
			json.NewEncoder(rw).Encode(map[string]any{"data": map[string]any{"id": selfID, "username": "tester"}})
		case "/users/" + selfID + "/tweets":
			if r.URL.Query().Get("exclude") != "replies,retweets" {
				t.Error("midweek should read original posts only")
			}
			json.NewEncoder(rw).Encode(map[string]any{"data": []any{
				map[string]any{"id": "m1", "text": "hello", "created_at": in, "public_metrics": map[string]any{"impression_count": 2500, "like_count": 50}},
				map[string]any{"id": "m2", "text": "again", "created_at": in, "public_metrics": map[string]any{"impression_count": 500, "like_count": 10}},
			}, "meta": map[string]any{"result_count": 2}})
		default:
			http.NotFound(rw, r)
		}
	}))
	defer xs.Close()
	xapi.BaseURL = xs.URL

	box, _ := crypto.NewBox(make([]byte, 32))
	st, _ := store.NewFileStore(t.TempDir())
	acc, _ := box.Seal("access-1")
	st.UpsertUser(model.User{ID: selfID, Username: "tester", Timezone: "Asia/Kolkata", Plan: "creator", AccessTokenEnc: acc, TokenExpiry: time.Now().Add(time.Hour)})
	// last Friday's report: 4 posts on Thu–Mon, 1,800 avg impressions per post
	last := &report.Report{ID: "last", UserID: selfID, WindowKey: "2026-11-19", GeneratedAt: time.Now().Add(-96 * time.Hour),
		Stats: stats.Stats{Summary: stats.Summary{AvgOriginalImpressions: 1800},
			Days: []stats.DayPoint{{Posts: 1}, {Posts: 1}, {Posts: 0}, {Posts: 1}, {Posts: 1}, {Posts: 2}, {Posts: 0}}}}
	st.SaveReport(last)
	r := &Runner{Cfg: config.Config{XPostReadUSD: 0.005, XUserReadUSD: 0.01}, Store: st, Box: box, OAuth: &xapi.OAuth{},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Writer: &insights.Writer{}}

	if _, err := r.RunMidweek(context.Background(), selfID, w); err == nil {
		t.Fatal("Creator plan got a midweek check")
	}
	u, _, _ := st.GetUser(selfID)
	u.Plan = "testpro"
	st.UpsertUser(u)
	rep, err := r.RunMidweek(context.Background(), selfID, w)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Kind != "midweek" || rep.Midweek.Posts != 2 || rep.Midweek.Impressions != 3000 {
		t.Fatalf("midweek = %+v", rep.Midweek)
	}
	if rep.Insights.Headline != "So far this week: 2 posts and 3,000 impressions." {
		t.Fatalf("headline = %q", rep.Insights.Headline)
	}
	joined := strings.Join(rep.Insights.Do, " | ")
	if !strings.Contains(joined, "you'd posted 4") || !strings.Contains(joined, "2 behind") || !strings.Contains(joined, "1,500 impressions so far, vs 1,800") {
		t.Fatalf("lines = %s", joined)
	}
	if got, _, _ := st.LastWeekly(selfID); got == nil || got.ID != "last" {
		t.Fatal("the Tuesday check must not count as last week's report")
	}
	html, err := report.Render(rep, "http://app.test")
	if err != nil || !strings.Contains(string(html), "Tuesday check") || strings.Contains(string(html), "<no value>") {
		t.Fatalf("render: %v", err)
	}
	if _, err := r.RunMidweek(context.Background(), selfID, w); err == nil {
		t.Fatal("second midweek check for the same week should be refused")
	}
}
