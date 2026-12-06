package web

import (
	"amplifly/internal/plans"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"amplifly/internal/model"
	"amplifly/internal/report"
	"amplifly/internal/store"
	"amplifly/internal/xapi"
)

// fakeXAuth answers the token exchange and /users/me as account `meID`.
func fakeXAuth(t *testing.T, meID, meName *string) func() {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "refresh_token": "rt", "expires_in": 7200, "token_type": "bearer"})
		case "/users/me":
			json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": *meID, "username": *meName, "name": *meName,
				"created_at": "2020-01-01T00:00:00Z", "public_metrics": map[string]any{"followers_count": 10}}})
		default:
			http.NotFound(w, r)
		}
	}))
	oldTok, oldBase := xapi.TokenURL, xapi.BaseURL
	xapi.TokenURL, xapi.BaseURL = srv.URL+"/token", srv.URL
	return func() { srv.Close(); xapi.TokenURL, xapi.BaseURL = oldTok, oldBase }
}

// signInViaInvite runs login?invite=… then the callback, like a browser would.
func signInViaInvite(t *testing.T, app *httptest.Server, invite string, cookie *http.Cookie) (*http.Response, string) {
	t.Helper()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(app.URL + "/auth/x/login?invite=" + url.QueryEscape(invite))
	if err != nil {
		t.Fatal(err)
	}
	loc, err := url.Parse(resp.Header.Get("Location"))
	if err != nil || loc.Query().Get("state") == "" {
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}
	req, _ := http.NewRequest(http.MethodGet, app.URL+"/auth/x/callback?code=c&state="+url.QueryEscape(loc.Query().Get("state")), nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, string(b)
}

func TestAgencyLinking(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	meID, meName := "77", "client_one"
	defer fakeXAuth(t, &meID, &meName)()
	now := time.Now()

	// Owner on Creator: invite is not active.
	owner, _, _ := s.Store.GetUser("42")
	owner.Plan = "creator"
	owner.Email = "agency@example.com"
	s.Store.UpsertUser(owner)
	if resp, body := signInViaInvite(t, app, s.inviteToken("42", now), nil); resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "agency mode") {
		t.Fatalf("creator owner: status %d", resp.StatusCode)
	}

	// Owner on Agency: client signs in through the link (not logged in to the app).
	owner.Plan = "agency"
	s.Store.UpsertUser(owner)
	resp, body := signInViaInvite(t, app, s.inviteToken("42", now), nil)
	if resp.StatusCode != 200 || !strings.Contains(body, "connected") {
		t.Fatalf("link: status %d body %.200s", resp.StatusCode, body)
	}
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookie && c.Value != "" {
			t.Fatal("linking must not sign the client in to the agency's dashboard")
		}
	}
	c, ok, _ := s.Store.GetUser("77")
	if !ok || c.OwnerID != "42" || c.Timezone != "UTC" {
		t.Fatalf("client not linked: %+v", c)
	}
	if p := store.PlanFor(s.Store, c, now); p != "agency" {
		t.Fatalf("client plan = %s", p)
	}

	// The agency can view the client's private report; a stranger can't.
	rep := &report.Report{ID: "rep77", UserID: "77", GeneratedAt: now}
	s.Store.SaveReport(rep)
	get := func(cookie *http.Cookie) int {
		req, _ := http.NewRequest(http.MethodGet, app.URL+"/r/rep77", nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		resp, _ := http.DefaultClient.Do(req)
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := get(testSession(s, "42")); code != 200 {
		t.Fatalf("agency can't see client report: %d", code)
	}
	s.Store.UpsertUser(model.User{ID: "99", Username: "stranger", Plan: "free"})
	if code := get(testSession(s, "99")); code != 404 {
		t.Fatalf("stranger saw client report: %d", code)
	}

	// Dashboard lists the client and an invite link.
	req, _ := http.NewRequest(http.MethodGet, app.URL+"/app", nil)
	req.AddCookie(testSession(s, "42"))
	dr, _ := http.DefaultClient.Do(req)
	db, _ := io.ReadAll(dr.Body)
	dr.Body.Close()
	if !strings.Contains(string(db), "@client_one") || !strings.Contains(string(db), "invite=") || strings.Contains(string(db), "<no value>") {
		t.Fatal("dashboard missing client list or invite link")
	}

	// The agency's own account can't be added under itself.
	meID, meName = "42", "tester"
	if resp, _ := signInViaInvite(t, app, s.inviteToken("42", now), nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("self link: %d", resp.StatusCode)
	}

	// Slots: fill every remaining client slot, then one more is refused.
	for i := 2; i <= plans.Get("agency").Accounts-1; i++ {
		id := fmt.Sprint(1000 + i)
		s.Store.UpsertUser(model.User{ID: id, Username: "c" + id, OwnerID: "42", Plan: "free", CreatedAt: now})
	}
	meID, meName = "81", "one_too_many"
	if resp, body := signInViaInvite(t, app, s.inviteToken("42", now), nil); resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "No free slots") {
		t.Fatalf("client over the limit: %d", resp.StatusCode)
	}
	// Re-linking an existing client (e.g. to refresh tokens) still works when full.
	meID, meName = "77", "client_one"
	if resp, _ := signInViaInvite(t, app, s.inviteToken("42", now), nil); resp.StatusCode != 200 {
		t.Fatalf("relink existing client: %d", resp.StatusCode)
	}

	// An expired invite is refused.
	if resp, body := signInViaInvite(t, app, s.inviteToken("42", now.Add(-8*24*time.Hour)), nil); resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, "expired") {
		t.Fatalf("expired invite: %d", resp.StatusCode)
	}

	// Downgrade: client reports pause (plan falls to free).
	owner.Plan = "creator"
	s.Store.UpsertUser(owner)
	if p := store.PlanFor(s.Store, c, now); p != "free" {
		t.Fatalf("after owner downgrade client plan = %s", p)
	}
	owner.Plan = "agency"
	s.Store.UpsertUser(owner)

	// Remove a client: data gone.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	rm, _ := http.NewRequest(http.MethodPost, app.URL+"/app/accounts/77/remove", nil)
	rm.Header.Set("Origin", "http://app.test")
	rm.AddCookie(testSession(s, "42"))
	rr, _ := client.Do(rm)
	if rr.StatusCode != http.StatusSeeOther {
		t.Fatalf("remove: %d", rr.StatusCode)
	}
	if _, ok, _ := s.Store.GetUser("77"); ok {
		t.Fatal("client still exists after remove")
	}
	if _, ok, _ := s.Store.GetReport("rep77"); ok {
		t.Fatal("client report still exists after remove")
	}
	// Someone else can't remove the agency's clients.
	rm2, _ := http.NewRequest(http.MethodPost, app.URL+"/app/accounts/78/remove", nil)
	rm2.Header.Set("Origin", "http://app.test")
	rm2.AddCookie(testSession(s, "99"))
	rr2, _ := client.Do(rm2)
	if rr2.StatusCode != http.StatusNotFound {
		t.Fatalf("stranger remove: %d", rr2.StatusCode)
	}

	// Deleting the agency account deletes its clients too.
	del, _ := http.NewRequest(http.MethodPost, app.URL+"/app/delete", strings.NewReader("confirm=DELETE"))
	del.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	del.Header.Set("Origin", "http://app.test")
	del.AddCookie(testSession(s, "42"))
	client.Do(del)
	if left := store.Linked(s.Store, "42"); len(left) != 0 {
		t.Fatalf("clients left after owner delete: %d", len(left))
	}
}

func TestParseHandles(t *testing.T) {
	got := parseHandles("@levelsio, swyx https://x.com/Rival_1 bad-handle!, @SWYX, tester, @fourth", 3, "Tester")
	want := []string{"levelsio", "swyx", "Rival_1"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", got, want)
	}
}
