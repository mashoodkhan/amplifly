package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"amplifly/internal/credits"
	"amplifly/internal/store"
)

func TestDraftApprovalFlow(t *testing.T) {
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
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	read := func(r *http.Response) string { b, _ := io.ReadAll(r.Body); return string(b) }

	loc := do("POST", "/app/plans", url.Values{"name": {"Launch"}, "brief": {"Say it's for founders"}, "link": {"https://ledgerly.com"}}, "42").Header.Get("Location")
	do("POST", loc+"/brief", url.Values{"name": {"Launch"}, "brief": {"Say it's for founders"}, "link": {"https://ledgerly.com"}}, "42")
	do("POST", loc+"/add", url.Values{"handle": {"devguy"}}, "42")
	// Unpaid accounts can't make public draft links.
	if r := do("POST", loc+"/c/devguy/draftlink", url.Values{}, "42"); r.StatusCode != http.StatusNotFound {
		t.Fatalf("unpaid draft link: %d", r.StatusCode)
	}
	s.Store.(store.Credits).UpdateCredits("42", func(l *credits.Ledger) error { l.AddPurchase("g1", "pay_1", 5, time.Now()); return nil })
	do("POST", loc+"/c/devguy/draftlink", url.Values{}, "42")
	p, _, _ := s.Store.(store.Plans).GetPlan(strings.TrimPrefix(loc, "/p/"))
	tok := p.Creators[0].DraftToken
	if len(tok) != 36 {
		t.Fatalf("token %q", tok)
	}
	page := read(do("GET", "/d/"+tok, nil, ""))
	if !strings.Contains(page, "Say it&#39;s for founders") || !strings.Contains(page, "/go/"+p.Creators[0].Code) {
		t.Fatalf("draft page missing brief or tracking link")
	}
	if r := do("GET", "/d/"+strings.Repeat("a", 36), nil, ""); r.StatusCode != http.StatusNotFound {
		t.Fatalf("bad token: %d", r.StatusCode)
	}
	// No cross-site posts.
	req, _ := http.NewRequest("POST", app.URL+"/d/"+tok, strings.NewReader("draft=x"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://evil.test")
	if r, _ := c.Do(req); r.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site draft: %d", r.StatusCode)
	}
	do("POST", "/d/"+tok, url.Values{"draft": {"<script>x</script> Ledgerly is great #ad"}}, "")
	ws := read(do("GET", loc, nil, "42"))
	if !strings.Contains(ws, "draft to review") || strings.Contains(ws, "<script>x</script>") {
		t.Fatal("workspace doesn't show the escaped draft")
	}
	do("POST", loc+"/c/devguy/review", url.Values{"decision": {"changes"}, "note": {"Mention the free trial"}}, "42")
	if pg := read(do("GET", "/d/"+tok, nil, "")); !strings.Contains(pg, "Mention the free trial") || !strings.Contains(pg, "asked for changes") {
		t.Fatal("creator doesn't see feedback")
	}
	// Removing the creator kills the link.
	do("POST", loc+"/c/devguy/remove", url.Values{}, "42")
	if r := do("GET", "/d/"+tok, nil, ""); r.StatusCode != http.StatusNotFound {
		t.Fatalf("removed creator's link still works: %d", r.StatusCode)
	}
}
