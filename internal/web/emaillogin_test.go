package web

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"amplifly/internal/model"
)

type fakeMail struct {
	mu   sync.Mutex
	to   []string
	body []string
}

func (f *fakeMail) Send(_ context.Context, to, _, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.to, f.body = append(f.to, to), append(f.body, body)
	return nil
}

func (f *fakeMail) wait(t *testing.T, n int) string {
	t.Helper()
	for i := 0; i < 100; i++ {
		f.mu.Lock()
		if len(f.body) >= n {
			b := f.body[n-1]
			f.mu.Unlock()
			return b
		}
		f.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected %d emails", n)
	return ""
}

var tokenRe = regexp.MustCompile(`verify\?t=([A-Za-z0-9_-]+)`)

func noRedirect() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func postForm(t *testing.T, c *http.Client, u string, v url.Values, cookies ...*http.Cookie) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, u, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://app.test")
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func requestLink(t *testing.T, app string, fm *fakeMail, addr string, n int) string {
	t.Helper()
	resp := postForm(t, noRedirect(), app+"/auth/email", url.Values{"email": {addr}})
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "Check your inbox") {
		t.Fatalf("send page: %s", b)
	}
	m := tokenRe.FindStringSubmatch(fm.wait(t, n))
	if m == nil {
		t.Fatal("no link in email")
	}
	return m[1]
}

func cookieNamed(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name && c.Value != "" {
			return c
		}
	}
	return nil
}

func TestNormalizeEmail(t *testing.T) {
	for in, want := range map[string]string{
		"  You@Example.com ":               "you@example.com",
		"a@b":                              "",
		"not an email":                     "",
		"Name <a@example.com>":             "",
		"a@example.com\nBcc: x":            "",
		strings.Repeat("a", 250) + "@x.io": "",
	} {
		if got := normalizeEmail(in); got != want {
			t.Errorf("normalizeEmail(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEmailLoginExistingVerifiedUser(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	fm := &fakeMail{}
	s.Mail = fm
	u, _, _ := s.Store.GetUser("42")
	u.Email, u.EmailVerified = "me@example.com", true
	s.Store.UpsertUser(u)

	tok := requestLink(t, app.URL, fm, "ME@example.com", 1)

	// Opening the link (what mail scanners do) must not use it up or sign in.
	resp, _ := noRedirect().Get(app.URL + "/auth/email/verify?t=" + tok)
	if cookieNamed(resp, "xr_session") != nil {
		t.Fatal("GET signed in")
	}
	resp.Body.Close()

	resp = postForm(t, noRedirect(), app.URL+"/auth/email/verify", url.Values{"t": {tok}})
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/app" || cookieNamed(resp, "xr_session") == nil {
		t.Fatalf("not signed in: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	// Single use.
	resp = postForm(t, noRedirect(), app.URL+"/auth/email/verify", url.Values{"t": {tok}})
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || cookieNamed(resp, "xr_session") != nil {
		t.Fatalf("token reused: %d", resp.StatusCode)
	}
}

func TestEmailLoginUnverifiedAddressDoesNotSignIn(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	fm := &fakeMail{}
	s.Mail = fm
	u, _, _ := s.Store.GetUser("42")
	u.Email = "typed@example.com" // typed in settings, never verified
	s.Store.UpsertUser(u)

	tok := requestLink(t, app.URL, fm, "typed@example.com", 1)
	resp := postForm(t, noRedirect(), app.URL+"/auth/email/verify", url.Values{"t": {tok}})
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if cookieNamed(resp, "xr_session") != nil {
		t.Fatal("unverified address signed in")
	}
	if !strings.Contains(string(b), "Connect X") || cookieNamed(resp, emailIntentCookie) == nil {
		t.Fatalf("expected connect step: %s", b)
	}
	// The intent travels into the X login.
	req := httptestRequest(app.URL+"/auth/x/login", cookieNamed(resp, emailIntentCookie))
	r2, _ := noRedirect().Do(req)
	r2.Body.Close()
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	found := false
	for _, p := range s.pending {
		found = found || p.email == "typed@example.com"
	}
	if !found {
		t.Fatal("email intent not carried into X login")
	}
}

func httptestRequest(u string, c *http.Cookie) *http.Request {
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	if c != nil {
		req.AddCookie(c)
	}
	return req
}

func TestEmailLoginForgedIntentIgnored(t *testing.T) {
	s, _, _, done := setup(t)
	defer done()
	req := httptestRequest("http://app.test/", &http.Cookie{Name: emailIntentCookie, Value: "email|victim@example.com|9999999999.bad"})
	if got := s.emailIntent(req); got != "" {
		t.Fatalf("forged intent accepted: %q", got)
	}
}

func TestAttachVerifiedEmailMovesOwnership(t *testing.T) {
	s, _, _, done := setup(t)
	defer done()
	s.Store.UpsertUser(model.User{ID: "7", Username: "old", Plan: "free", Email: "x@example.com", EmailVerified: true})
	u, _, _ := s.Store.GetUser("42")
	s.attachVerifiedEmail(&u, "x@example.com")
	if !u.EmailVerified || u.Email != "x@example.com" {
		t.Fatal("not attached")
	}
	old, _, _ := s.Store.GetUser("7")
	if old.EmailVerified {
		t.Fatal("old account still verified for the same address")
	}
}

func TestEmailLoginLimitsAndSameAnswer(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	fm := &fakeMail{}
	s.Mail = fm
	for i := 1; i <= emailPerAddrHour; i++ {
		requestLink(t, app.URL, fm, "spam@example.com", i)
	}
	resp := postForm(t, noRedirect(), app.URL+"/auth/email", url.Values{"email": {"spam@example.com"}})
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "Check your inbox") {
		t.Fatal("limited request should look the same")
	}
	time.Sleep(50 * time.Millisecond)
	fm.mu.Lock()
	n := len(fm.to)
	fm.mu.Unlock()
	if n != emailPerAddrHour {
		t.Fatalf("sent %d emails, want %d", n, emailPerAddrHour)
	}
}

func TestEmailLoginNeedsSameOrigin(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	s.Mail = &fakeMail{}
	req, _ := http.NewRequest(http.MethodPost, app.URL+"/auth/email", strings.NewReader("email=a%40example.com"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://evil.example")
	resp, _ := http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site post allowed: %d", resp.StatusCode)
	}
}

func TestEmailLoginOffWithoutMailer(t *testing.T) {
	_, app, _, done := setup(t)
	defer done()
	resp, _ := http.Get(app.URL + "/login")
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(b), "Email me a sign-in link") || !strings.Contains(string(b), "Continue with X") {
		t.Fatal("email form shown without a mailer")
	}
}

func TestSettingsEmailChangeClearsVerification(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	u, _, _ := s.Store.GetUser("42")
	u.Email, u.EmailVerified = "me@example.com", true
	s.Store.UpsertUser(u)
	resp := postForm(t, noRedirect(), app.URL+"/app/settings", url.Values{"email": {"new@example.com"}, "timezone": {"UTC"}}, testSession(s, "42"))
	resp.Body.Close()
	u, _, _ = s.Store.GetUser("42")
	if u.Email != "new@example.com" || u.EmailVerified {
		t.Fatalf("got %q verified=%v", u.Email, u.EmailVerified)
	}
}
