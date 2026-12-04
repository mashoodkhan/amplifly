package web

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestWaitlistStoresDedupesAndPrints(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	s.Cfg.DataDir = t.TempDir()
	fm := &fakeMail{}
	s.Mail = fm

	post := func(v url.Values) string {
		resp := postForm(t, noRedirect(), app.URL+"/waitlist", v)
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return string(b)
	}
	if b := post(url.Values{"kind": {"brand"}, "email": {"Ops@Brand.com"}, "company": {"Brand\nCo"}, "note": {"launch"}}); !strings.Contains(b, "on the list") {
		t.Fatal(b)
	}
	post(url.Values{"kind": {"brand"}, "email": {"ops@brand.com"}})                           // duplicate
	post(url.Values{"kind": {"creator"}, "email": {"bot@spam.com"}, "website": {"http://x"}}) // honeypot
	post(url.Values{"kind": {"creator"}, "email": {"me@creator.com"}})

	all, err := readWaitlist(s.Cfg.DataDir)
	if err != nil || len(all) != 2 {
		t.Fatalf("entries: %+v %v", all, err)
	}
	if all[0].Company != "Brand Co" || all[0].Email != "ops@brand.com" {
		t.Fatalf("entry not cleaned: %+v", all[0])
	}
	fm.wait(t, 2) // one notification per new signup
	var out bytes.Buffer
	PrintWaitlist(s.Cfg.DataDir, &out)
	if !strings.Contains(out.String(), "ops@brand.com") || !strings.Contains(out.String(), "2 signup(s)") {
		t.Fatal(out.String())
	}
}

func TestWaitlistRateLimited(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	s.Cfg.DataDir = t.TempDir()
	for i := 0; i < 8; i++ {
		resp := postForm(t, noRedirect(), app.URL+"/waitlist", url.Values{"email": {string(rune('a'+i)) + "@x.com"}})
		resp.Body.Close()
	}
	all, _ := readWaitlist(s.Cfg.DataDir)
	if len(all) != 5 {
		t.Fatalf("stored %d, want 5 (per-IP hourly limit)", len(all))
	}
}

func TestPrelaunchLoginShowsComingSoon(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	s.Cfg.XClientID = "pending"
	resp, err := noRedirect().Get(app.URL + "/auth/x/login")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "Opening soon") {
		t.Fatalf("got %d: %.200s", resp.StatusCode, b)
	}
}
