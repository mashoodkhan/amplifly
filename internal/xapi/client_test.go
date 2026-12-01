package xapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeTimeline serves nOrig originals and nRep replies, newest first, honouring
// max_results, exclude and pagination like the X API. It records every page size.
func fakeTimeline(t *testing.T, nOrig, nRep int, sizes *[]int) *httptest.Server {
	end := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	type tw struct {
		id    int
		reply bool
		at    time.Time
	}
	var all []tw
	for i := 0; i < nOrig+nRep; i++ {
		all = append(all, tw{id: 1000 + i, reply: i%(nOrig+nRep)%2 == 1 && i/2 < nRep, at: end.Add(-time.Duration(i+1) * time.Minute)})
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		size, _ := strconv.Atoi(q.Get("max_results"))
		if size < 5 || size > 100 {
			t.Errorf("invalid max_results %d", size)
		}
		*sizes = append(*sizes, size)
		start, _ := time.Parse(time.RFC3339, q.Get("start_time"))
		noReplies := strings.Contains(q.Get("exclude"), "replies")
		var list []tw
		for _, x := range all {
			if x.at.Before(start) || (noReplies && x.reply) {
				continue
			}
			list = append(list, x)
		}
		off, _ := strconv.Atoi(q.Get("pagination_token"))
		var data []any
		for i := off; i < len(list) && i < off+size; i++ {
			m := map[string]any{"id": fmt.Sprint(list[i].id), "text": "x", "created_at": list[i].at.Format(time.RFC3339),
				"public_metrics": map[string]any{"impression_count": 10}}
			if list[i].reply {
				m["in_reply_to_user_id"] = "7"
				m["referenced_tweets"] = []any{map[string]any{"type": "replied_to", "id": "1"}}
			}
			data = append(data, m)
		}
		meta := map[string]any{}
		if off+size < len(list) {
			meta["next_token"] = fmt.Sprint(off + size)
		}
		json.NewEncoder(w).Encode(map[string]any{"data": data, "meta": meta})
	}))
}

func TestFetchWindowCapsAndBudget(t *testing.T) {
	var sizes []int
	srv := fakeTimeline(t, 300, 300, &sizes)
	defer srv.Close()
	c := New("tok", nil)
	c.base = srv.URL

	opt := FetchOptions{
		Start:       time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC),
		End:         time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC),
		OriginalCap: 50, ReplyCap: 150, MaxPostReads: 210, // Creator plan
	}
	res, err := c.FetchWindow(context.Background(), "42", opt)
	if err != nil {
		t.Fatal(err)
	}
	orig, rep := 0, 0
	for _, p := range res.Posts {
		if p.Kind == "reply" {
			rep++
		} else {
			orig++
		}
	}
	if orig != 50 || !res.OriginalsCapped {
		t.Errorf("originals = %d capped=%v, want 50 capped", orig, res.OriginalsCapped)
	}
	if rep > 150 {
		t.Errorf("replies = %d, over the cap of 150", rep)
	}
	if res.PostReads > opt.MaxPostReads {
		t.Errorf("billable reads %d exceed budget %d", res.PostReads, opt.MaxPostReads)
	}
	// pages are requested newest-first, so all kept originals and replies cover the same recent span
	t.Logf("kept %d originals, %d replies, %d billable reads, page sizes %v", orig, rep, res.PostReads, sizes)
}

func TestFetchWindowStopsAtBudget(t *testing.T) {
	var sizes []int
	srv := fakeTimeline(t, 400, 400, &sizes)
	defer srv.Close()
	c := New("tok", nil)
	c.base = srv.URL
	res, err := c.FetchWindow(context.Background(), "42", FetchOptions{
		Start: time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC),
		MaxPostReads: 120, // no caps, only a budget
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.PostReads > 120 || !res.BudgetHit {
		t.Errorf("reads = %d budgetHit=%v, want <= 120 and hit", res.PostReads, res.BudgetHit)
	}
}
