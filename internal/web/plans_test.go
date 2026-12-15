package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"amplifly/internal/credits"
	"amplifly/internal/store"
)

func TestCampaignWorkspaceAndTrackingLink(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	do := func(method, path string, form url.Values, user string) *http.Response {
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		req, _ := http.NewRequest(method, app.URL+path, body)
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", "http://app.test")
		}
		if user != "" {
			req.AddCookie(testSession(s, user))
		}
		req.Header.Set("User-Agent", "Mozilla/5.0")
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	resp := do("POST", "/app/plans", url.Values{"name": {"Ledgerly launch"}, "product": {"Ledgerly"}, "link": {"ledgerly.com"}, "budget": {"$1,000"}}, "42")
	loc := resp.Header.Get("Location")
	if !strings.HasPrefix(loc, "/p/") {
		t.Fatalf("create: %d %s", resp.StatusCode, loc)
	}
	do("POST", loc+"/add", url.Values{"handle": {"@devguy"}}, "42")
	do("POST", loc+"/c/devguy", url.Values{"status": {"agreed"}, "fee": {"400"}, "post_url": {"https://x.com/devguy/status/1234567890"}}, "42")
	ps := s.Store.(store.Plans)
	p, _, _ := ps.GetPlan(strings.TrimPrefix(loc, "/p/"))
	if len(p.Creators) != 1 || p.Creators[0].Status != "posted" || p.Creators[0].Fee != 400 || p.Budget != 1000 {
		t.Fatalf("plan: %+v", p)
	}
	code := p.Creators[0].Code

	// Not paid yet: tracking link stays off.
	if r := do("GET", "/go/"+code, nil, ""); r.StatusCode != http.StatusNotFound {
		t.Fatalf("untrusted tracking link worked: %d", r.StatusCode)
	}
	s.Store.(store.Credits).UpdateCredits("42", func(l *credits.Ledger) error { l.AddPurchase("g1", "pay_1", 5, p.CreatedAt); return nil })
	r := do("GET", "/go/"+code, nil, "")
	if r.StatusCode != http.StatusFound || !strings.Contains(r.Header.Get("Location"), "utm_content=devguy") {
		t.Fatalf("click: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	p, _, _ = ps.GetPlan(p.ID)
	if p.Creators[0].Clicks != 1 {
		t.Fatalf("clicks %d", p.Creators[0].Clicks)
	}
	// Someone else can't see or edit it.
	other, _, _ := s.Store.GetUser("42")
	other.ID, other.Username = "77", "other"
	s.Store.UpsertUser(other)
	if r := do("GET", loc, nil, "77"); r.StatusCode != http.StatusNotFound {
		t.Fatalf("other user saw plan: %d", r.StatusCode)
	}
	// Measure prefill.
	r = do("GET", "/app/campaigns?plan="+p.ID, nil, "42")
	b, _ := io.ReadAll(r.Body)
	if !strings.Contains(string(b), "https://x.com/devguy/status/1234567890 $400") {
		t.Fatal("campaign report not prefilled")
	}
	// Delete drops the tracking link.
	do("POST", loc+"/delete", url.Values{}, "42")
	if r := do("GET", "/go/"+code, nil, ""); r.StatusCode != http.StatusNotFound {
		t.Fatal("tracking link survived delete")
	}
}
