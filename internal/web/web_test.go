package web

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"amplifly/internal/billing"
	"amplifly/internal/config"
	"amplifly/internal/crypto"
	"amplifly/internal/model"
	"amplifly/internal/plans"
	"amplifly/internal/store"
	"amplifly/internal/xapi"
)

var whsec = "whsec_" + base64.StdEncoding.EncodeToString([]byte("test-signing-key-0123456789abcdef"))

type fakeDodo struct {
	mu    sync.Mutex
	calls []string
	body  map[string]any
}

func (f *fakeDodo) server() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, r.Method+" "+r.URL.Path)
		f.body = nil
		json.NewDecoder(r.Body).Decode(&f.body)
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/checkouts":
			fmt.Fprint(w, `{"session_id":"cks_1","checkout_url":"https://checkout.example/cks_1"}`)
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/subscriptions/"):
			fmt.Fprint(w, `{}`)
		case strings.HasSuffix(r.URL.Path, "/customer-portal/session"):
			fmt.Fprint(w, `{"link":"https://portal.example/x"}`)
		default:
			http.NotFound(w, r)
		}
	}))
}

func setup(t *testing.T) (*Server, *httptest.Server, *fakeDodo, func()) {
	t.Helper()
	st, err := store.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	box, _ := crypto.NewBox(make([]byte, 32))
	fd := &fakeDodo{}
	ds := fd.server()
	revokes := 0
	xs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/revoke" {
			revokes++
			w.WriteHeader(http.StatusOK)
		}
	}))
	oldRevoke := xapi.RevokeURL
	xapi.RevokeURL = xs.URL + "/revoke"

	cfg := config.Config{BaseURL: "http://app.test", SessionSecret: "s", SupportEmail: "help@app.test", XClientID: "cid",
		ProductName: "Test", DodoWebhookSecret: whsec, DodoAPIKey: "dodo_test_x",
		DodoProducts:   map[string]string{"pdt_c_m": "creator", "pdt_p_m": "agency"},
		DodoProductFor: map[string]string{"creator:month": "pdt_c_m", "agency:month": "pdt_p_m"}}
	bc := billing.New("dodo_test_x", "test_mode")
	bc.BaseURL = ds.URL
	s := &Server{Cfg: cfg, Store: st, Box: box, OAuth: &xapi.OAuth{ClientID: "cid"}, Billing: bc,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	app := httptest.NewServer(s.Routes())

	acc, _ := box.Seal("access")
	ref, _ := box.Seal("refresh")
	st.UpsertUser(model.User{ID: "42", Username: "tester", Plan: "free", Timezone: "UTC", AccessTokenEnc: acc, RefreshTokenEnc: ref})
	return s, app, fd, func() { app.Close(); ds.Close(); xs.Close(); xapi.RevokeURL = oldRevoke }
}

func testSession(s *Server, id string) *http.Cookie {
	val := crypto.Sign(s.Cfg.SessionSecret, fmt.Sprintf("%s|%d", id, time.Now().Add(time.Hour).Unix()))
	return &http.Cookie{Name: "xr_session", Value: val}
}

func postWebhook(t *testing.T, app *httptest.Server, id string, payload map[string]any) int {
	t.Helper()
	body, _ := json.Marshal(payload)
	ts := fmt.Sprint(time.Now().Unix())
	req, _ := http.NewRequest(http.MethodPost, app.URL+"/webhooks/dodo", strings.NewReader(string(body)))
	req.Header.Set("webhook-id", id)
	req.Header.Set("webhook-timestamp", ts)
	req.Header.Set("webhook-signature", billing.Sign(whsec, id, ts, body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func subEvent(typ, status, product string, at time.Time) map[string]any {
	return map[string]any{"business_id": "bus_1", "type": typ, "timestamp": at.UTC().Format(time.RFC3339),
		"data": map[string]any{"payload_type": "Subscription", "subscription_id": "sub_1", "product_id": product,
			"status": status, "metadata": map[string]any{"user_id": "42"},
			"customer": map[string]any{"customer_id": "cus_1", "email": "t@example.com"}}}
}

func TestCheckoutSendsUserIDInMetadata(t *testing.T) {
	s, app, fd, done := setup(t)
	defer done()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	form := url.Values{"plan": {"creator"}, "interval": {"month"}}
	req, _ := http.NewRequest(http.MethodPost, app.URL+"/billing/checkout", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://app.test")
	req.AddCookie(testSession(s, "42"))
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if loc := resp.Header.Get("Location"); loc != "https://checkout.example/cks_1" {
		t.Fatalf("redirect = %q (status %d)", loc, resp.StatusCode)
	}
	cart := fd.body["product_cart"].([]any)[0].(map[string]any)
	meta := fd.body["metadata"].(map[string]any)
	if cart["product_id"] != "pdt_c_m" || meta["user_id"] != "42" {
		t.Fatalf("checkout body = %v", fd.body)
	}
}

func TestWebhookLifecycle(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	now := time.Now()
	plan := func() (string, model.User) {
		u, _, _ := s.Store.GetUser("42")
		return plans.Effective(u, time.Now()), u
	}

	// bad signature -> 401, plan unchanged
	req, _ := http.NewRequest(http.MethodPost, app.URL+"/webhooks/dodo", strings.NewReader(`{"type":"subscription.active"}`))
	req.Header.Set("webhook-id", "x")
	req.Header.Set("webhook-timestamp", fmt.Sprint(now.Unix()))
	req.Header.Set("webhook-signature", "v1,Zm9yZ2Vk")
	resp, _ := http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("forged webhook status = %d", resp.StatusCode)
	}

	if code := postWebhook(t, app, "m1", subEvent("subscription.active", "active", "pdt_c_m", now)); code != 200 {
		t.Fatalf("status %d", code)
	}
	if p, u := plan(); p != "creator" || u.DodoCustomerID != "cus_1" || u.Email != "t@example.com" {
		t.Fatalf("after active: plan=%s customer=%s email=%s", p, u.DodoCustomerID, u.Email)
	}
	// upgrade
	postWebhook(t, app, "m2", subEvent("subscription.plan_changed", "active", "pdt_p_m", now.Add(time.Minute)))
	if p, _ := plan(); p != "agency" {
		t.Fatalf("after upgrade: %s", p)
	}
	// an older event arriving late must not downgrade
	postWebhook(t, app, "m0", subEvent("subscription.on_hold", "on_hold", "pdt_c_m", now.Add(-time.Hour)))
	if p, _ := plan(); p != "agency" {
		t.Fatalf("out-of-order event changed plan to %s", p)
	}
	// payment fails -> on hold -> free
	postWebhook(t, app, "m3", subEvent("subscription.on_hold", "on_hold", "pdt_p_m", now.Add(2*time.Minute)))
	if p, _ := plan(); p != "free" {
		t.Fatalf("after on_hold: %s", p)
	}
}

func TestDeleteAccount(t *testing.T) {
	s, app, fd, done := setup(t)
	defer done()
	postWebhook(t, app, "m1", subEvent("subscription.active", "active", "pdt_c_m", time.Now()))

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	send := func(confirm string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, app.URL+"/app/delete", strings.NewReader(url.Values{"confirm": {confirm}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "http://app.test")
		req.AddCookie(testSession(s, "42"))
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	send("delete please") // wrong confirmation: nothing happens
	if _, ok, _ := s.Store.GetUser("42"); !ok {
		t.Fatal("deleted without typing DELETE")
	}
	resp := send("DELETE")
	if resp.Header.Get("Location") != "/?deleted=1" {
		t.Fatalf("redirect = %s", resp.Header.Get("Location"))
	}
	if _, ok, _ := s.Store.GetUser("42"); ok {
		t.Fatal("user still exists")
	}
	cancelled := false
	for _, c := range fd.calls {
		if c == "PATCH /subscriptions/sub_1" {
			cancelled = true
		}
	}
	if !cancelled || fd.body["status"] != "cancelled" {
		t.Fatalf("subscription not cancelled: calls=%v body=%v", fd.calls, fd.body)
	}
}

func TestPagesRender(t *testing.T) {
	_, app, _, done := setup(t)
	defer done()
	for _, p := range []string{"/", "/privacy", "/terms", "/sample"} {
		resp, err := http.Get(app.URL + p)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: %v %d", p, err, resp.StatusCode)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if p == "/" && (!strings.Contains(string(b), "$15") || !strings.Contains(string(b), "Recommended")) {
			t.Fatal("pricing missing from landing page")
		}
		if strings.Contains(string(b), "<no value>") {
			t.Fatalf("%s has an unfilled template value", p)
		}
	}
}

func TestOldSubscriptionCantDowngradeActiveOne(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	now := time.Now()
	postWebhook(t, app, "m1", subEvent("subscription.active", "active", "pdt_c_m", now))
	old := subEvent("subscription.failed", "failed", "pdt_c_m", now.Add(time.Second))
	old["data"].(map[string]any)["subscription_id"] = "sub_old"
	postWebhook(t, app, "m2", old)
	if u, _, _ := s.Store.GetUser("42"); u.Plan != "creator" || u.DodoSubscriptionID != "sub_1" {
		t.Fatalf("old failed subscription changed the plan: %s %s", u.Plan, u.DodoSubscriptionID)
	}
}
