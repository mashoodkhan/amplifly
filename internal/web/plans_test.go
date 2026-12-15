package web

import (
	"amplifly/internal/brief"
	"amplifly/internal/finder"
	"context"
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

type lookupFinder struct{ fakeFinder }

func (lookupFinder) Tweets(_ context.Context, ids []string) ([]finder.Post, error) {
	var out []finder.Post
	for _, id := range ids {
		if id == "1234567890" {
			out = append(out, finder.Post{ID: id, Text: "Ledgerly does my books now", Views: 9000, Likes: 120})
		}
	}
	return out, nil
}

func TestCheckPostsAndScorecards(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	s.Finder = lookupFinder{}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	do := func(method, path string, form url.Values) *http.Response {
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		req, _ := http.NewRequest(method, app.URL+path, body)
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", "http://app.test")
		}
		req.AddCookie(testSession(s, "42"))
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	loc := do("POST", "/app/plans", url.Values{"name": {"Launch"}}).Header.Get("Location")
	do("POST", loc+"/add", url.Values{"handle": {"devguy"}})
	do("POST", loc+"/c/devguy", url.Values{"status": {"agreed"}, "fee": {"90"}, "post_url": {"https://x.com/devguy/status/1234567890"}})
	if r := do("POST", loc+"/check", url.Values{}); !strings.HasSuffix(r.Header.Get("Location"), "checked=1") {
		t.Fatalf("check: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	if r := do("POST", loc+"/check", url.Values{}); !strings.HasSuffix(r.Header.Get("Location"), "checked=wait") {
		t.Fatalf("second check not rate limited: %s", r.Header.Get("Location"))
	}
	b, _ := io.ReadAll(do("GET", loc, nil).Body)
	page := string(b)
	for _, want := range []string{"9,000 views", "without #ad", "$10.00"} {
		if !strings.Contains(page, want) {
			t.Errorf("plan page missing %q", want)
		}
	}
	b, _ = io.ReadAll(do("GET", "/app/scorecards", nil).Body)
	if !strings.Contains(string(b), "@devguy") || !strings.Contains(string(b), "Not enough data") && !strings.Contains(string(b), "Book again") && !strings.Contains(string(b), "Maybe") {
		t.Fatalf("scorecards page: %s", b)
	}
}

type fakeBriefs struct{}

func (fakeBriefs) Write(_ context.Context, in brief.Input) (brief.Output, error) {
	return brief.Output{Brief: "Key messages\n- " + in.Product, Angles: map[string]string{"devguy": "Show your monthly close"}}, nil
}

func TestAIBrief(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	s.Briefs = fakeBriefs{}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	post := func(path string, form url.Values) *http.Response {
		req, _ := http.NewRequest("POST", app.URL+path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "http://app.test")
		req.AddCookie(testSession(s, "42"))
		r, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	loc := post("/app/plans", url.Values{"name": {"L"}}).Header.Get("Location")
	if r := post(loc+"/ai", url.Values{}); !strings.HasSuffix(r.Header.Get("Location"), "ai=empty") {
		t.Fatalf("empty: %s", r.Header.Get("Location"))
	}
	post(loc+"/brief", url.Values{"name": {"L"}, "product": {"Ledgerly"}})
	post(loc+"/add", url.Values{"handle": {"devguy"}})
	if r := post(loc+"/ai", url.Values{}); !strings.HasSuffix(r.Header.Get("Location"), "ai=1") {
		t.Fatalf("ai: %s", r.Header.Get("Location"))
	}
	p, _, _ := s.Store.(store.Plans).GetPlan(strings.TrimPrefix(loc, "/p/"))
	if p.Brief != "Key messages\n- Ledgerly" || p.Creators[0].Angle != "Show your monthly close" || !strings.Contains(p.OutreachDM(p.Creators[0]), "monthly close") {
		t.Fatalf("plan: %+v", p)
	}
}

func (fakeBriefs) SuggestKeywords(_ context.Context, p string) ([]string, error) {
	return []string{"ai code review", "coderabbit", "cursor", "claude code", "pull request"}, nil
}
