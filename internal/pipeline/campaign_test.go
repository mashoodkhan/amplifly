package pipeline

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"amplifly/internal/campaign"
	"amplifly/internal/config"
	"amplifly/internal/grok"
	"amplifly/internal/store"
	"amplifly/internal/xapi"
)

// End to end with fake X and Grok servers: lookup, baselines, quotes,
// replies, comment labels, cost, saved result.
func TestRunCampaign(t *testing.T) {
	posted := time.Now().Add(-48 * time.Hour).UTC()
	xs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer app-bearer" {
			t.Errorf("wrong token on %s", r.URL.Path)
		}
		p := r.URL.Path
		switch {
		case p == "/tweets":
			json.NewEncoder(w).Encode(map[string]any{
				"data": []any{map[string]any{"id": "1866000000000000001", "author_id": "a", "conversation_id": "1866000000000000001",
					"created_at": posted.Format(time.RFC3339), "public_metrics": map[string]any{"impression_count": 30000, "like_count": 600, "reply_count": 40}}},
				"includes": map[string]any{"users": []any{map[string]any{"id": "a", "username": "alice", "public_metrics": map[string]any{"followers_count": 9000}}}}})
		case p == "/users/a/tweets":
			var data []any
			for i := 0; i < 6; i++ {
				data = append(data, map[string]any{"id": "b" + string(rune('0'+i)), "text": "earlier", "created_at": posted.Add(-time.Duration(i+1) * time.Hour).Format(time.RFC3339),
					"public_metrics": map[string]any{"impression_count": 10000}})
			}
			json.NewEncoder(w).Encode(map[string]any{"data": data})
		case strings.HasSuffix(p, "/quote_tweets"):
			json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"id": "q", "text": "this is great", "author_id": "z"}}})
		case p == "/tweets/search/recent":
			json.NewEncoder(w).Encode(map[string]any{"data": []any{
				map[string]any{"id": "r1", "text": "how much does it cost?", "author_id": "y"},
				map[string]any{"id": "r2", "text": "just signed up", "author_id": "x"}}})
		default:
			t.Errorf("unexpected X call %s", p)
			http.NotFound(w, r)
		}
	}))
	defer xs.Close()
	old := xapi.BaseURL
	xapi.BaseURL = xs.URL
	defer func() { xapi.BaseURL = old }()

	var grokCalls int32
	gs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&grokCalls, 1)
		out := `{"labels":[{"i":0,"s":"pos","buy":false,"q":""},{"i":1,"s":"neu","buy":false,"q":"pricing"},{"i":2,"s":"pos","buy":true,"q":""}]}`
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": out}}}})
	}))
	defer gs.Close()
	g := grok.New("k", "m")
	g.BaseURL = gs.URL

	st, _ := store.NewFileStore(t.TempDir())
	c := &campaign.Campaign{ID: "ctest", OwnerID: "42", Name: "Launch", Status: campaign.StatusRunning, CreatedAt: time.Now(),
		Entries: []campaign.Entry{{URL: "https://x.com/alice/status/1866000000000000001", PostID: "1866000000000000001", Fee: 300, HasFee: true}}}
	st.SaveCampaign(c)
	r := &Runner{Cfg: config.Config{XBearerToken: "app-bearer", XPostReadUSD: 0.005, XUserReadUSD: 0.01}, Store: st, Grok: g,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if err := r.RunCampaign(context.Background(), st, "ctest"); err != nil {
		t.Fatal(err)
	}
	got, _, _ := st.GetCampaign("ctest")
	res := got.Result
	if got.Status != campaign.StatusDone || res == nil || len(res.Rows) != 1 {
		t.Fatalf("status %s %+v", got.Status, res)
	}
	row := res.Rows[0]
	if row.Views != 30000 || row.UsualViews != 10000 || row.VsUsual != 3 || row.CPM != 10 {
		t.Fatalf("row: %+v", row)
	}
	re := res.Reactions
	if !re.Classified || re.Read != 3 || re.Buying != 1 || len(re.Questions) != 1 || re.Questions[0].Label != "pricing" || grokCalls != 1 {
		t.Fatalf("reactions: %+v (grok calls %d)", re, grokCalls)
	}
	// 1 post + 6 earlier posts + 1 quote + 2 replies = 10 post reads, 1 user read.
	if res.XPostReads != 10 || res.XUserReads != 1 || res.CostUSD < 0.0599 || res.CostUSD > 0.0601 {
		t.Fatalf("cost: %d posts, %d users, $%.4f", res.XPostReads, res.XUserReads, res.CostUSD)
	}
}

func TestRunCampaignFailureIsSaved(t *testing.T) {
	xs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer xs.Close()
	old := xapi.BaseURL
	xapi.BaseURL = xs.URL
	defer func() { xapi.BaseURL = old }()
	st, _ := store.NewFileStore(t.TempDir())
	st.SaveCampaign(&campaign.Campaign{ID: "cfail", OwnerID: "42", Status: campaign.StatusRunning, Entries: []campaign.Entry{{PostID: "1866000000000000001"}}})
	r := &Runner{Cfg: config.Config{XBearerToken: "b"}, Store: st}
	if err := r.RunCampaign(context.Background(), st, "cfail"); err == nil {
		t.Fatal("expected an error")
	}
	got, _, _ := st.GetCampaign("cfail")
	if got.Status != campaign.StatusFailed || got.Error == "" {
		t.Fatalf("failure not saved: %+v", got)
	}
	// Failed campaigns don't use up the month's allowance.
	if n := st.CampaignPostsSince("42", time.Time{}); n != 0 {
		t.Fatalf("failed campaign counted: %d", n)
	}
}
