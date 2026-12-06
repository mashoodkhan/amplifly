package web

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"amplifly/internal/launch"
	"amplifly/internal/plans"
	"amplifly/internal/store"
)

func TestLaunchReportCreditsAndRefund(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	withPacks(s)
	ls := s.Store.(store.Launches)
	ran := make(chan string, 2)
	// Pretend X returned 30 quotes: 300-quote report paid 11 credits, needs 3.
	s.LaunchRun = func(ctx context.Context, id string) error {
		l, _, _ := ls.GetLaunch(id)
		l.Post = &launch.Post{Views: 1000}
		for i := 0; i < 30; i++ {
			l.Rows = append(l.Rows, launch.Row{Username: "u" + string(rune('a'+i%26)), Views: int64(100 + i)})
		}
		l.Finish()
		l.Status = launch.StatusDone
		extra := 0
		for _, v := range l.CreditsUsed {
			extra += v
		}
		extra -= plans.LaunchCredits(len(l.Rows))
		store.RefundLaunchCredits(s.Store, l, extra, time.Now())
		ls.SaveLaunch(l)
		ran <- id
		return nil
	}
	sess := testSession(s, "42")
	// No credits: refused.
	resp := postForm(t, noRedirect(), app.URL+"/app/launches", url.Values{"link": {"https://x.com/brand/status/1866000000000000001"}, "max": {"300"}}, sess)
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "Not enough credits") {
		t.Fatalf("launch without credits: %s", b)
	}
	postWebhook(t, app, "m1", payEvent("pay_1", "pdt_c50", ""))
	resp = postForm(t, noRedirect(), app.URL+"/app/launches", url.Values{"link": {"https://x.com/brand/status/1866000000000000001"}, "max": {"300"}}, sess)
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create: %d", resp.StatusCode)
	}
	<-ran
	if bal := balance(t, s, "42"); bal != 50-plans.CreditsLaunch {
		t.Fatalf("balance %d, want %d (unused credits back)", bal, 50-plans.CreditsLaunch)
	}
	list, _ := ls.ListLaunches("42")
	if len(list) != 1 || list[0].Totals.Quotes != 30 {
		t.Fatalf("list %+v", list)
	}
	if _, body := getPage(t, app.URL+"/l/"+list[0].ID, sess); !strings.Contains(body, "Who carried your launch") || !strings.Contains(body, "Quotes measured") {
		t.Fatal("launch page")
	}
	// Someone else can't see it.
	if code, _ := getPage(t, app.URL+"/l/"+list[0].ID, testSession(s, "43")); code == http.StatusOK {
		t.Fatalf("other user saw launch: %d", code)
	}
}

func TestLaunchCredits(t *testing.T) {
	for q, want := range map[int]int{0: 3, 100: 3, 101: 4, 125: 4, 200: 7, 500: 19} {
		if got := plans.LaunchCredits(q); got != want {
			t.Errorf("%d quotes: %d credits, want %d", q, got, want)
		}
	}
}
