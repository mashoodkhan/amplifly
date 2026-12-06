package web

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSecurityHeadersAndAdminOnlyFromServer(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	s.Cfg.AdminToken = "tok"
	resp, err := http.Get(app.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal("missing CSP")
	}
	req, _ := http.NewRequest(http.MethodPost, app.URL+"/admin/plan?user=42&plan=creator", nil)
	req.Header.Set("X-Admin-Token", "tok")
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("admin through proxy: %d", resp.StatusCode)
	}
}

func TestLogoutRevokesOldCookies(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	old := testSession(s, "42") // 2-part legacy cookie
	cookie := func() *http.Cookie { return old }
	get := func() int {
		c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		req, _ := http.NewRequest(http.MethodGet, app.URL+"/app", nil)
		req.AddCookie(cookie())
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode
	}
	if get() != http.StatusOK {
		t.Fatal("cookie should work before logout")
	}
	req, _ := http.NewRequest(http.MethodPost, app.URL+"/logout", nil)
	req.Header.Set("Origin", "http://app.test")
	req.AddCookie(old)
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if _, err := c.Do(req); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	if get() == http.StatusOK {
		t.Fatal("old cookie still works after logout")
	}
}
