package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"amplifly/internal/xapi"
)

func TestCheckerOffByDefault(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	s.Cfg.XBearerToken = "app-token"
	resp := getNoFollow(t, app.URL+"/check?u=someone")
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("checker should be off by default, got %d", resp.StatusCode)
	}
	if _, body := getPage(t, app.URL+"/"); strings.Contains(body, `href="/check"`) {
		t.Fatal("checker link shown while it's off")
	}
}

func getNoFollow(t *testing.T, u string) *http.Response {
	t.Helper()
	resp, err := noRedirect().Get(u)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func TestChecker(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	s.Cfg.CheckerEnabled = true
	var calls int32
	recent := time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339)
	xs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if r.Header.Get("Authorization") != "Bearer app-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/users/by/username/nobody":
			json.NewEncoder(w).Encode(map[string]any{"errors": []any{map[string]any{"title": "Not Found Error"}}})
		case strings.HasPrefix(r.URL.Path, "/users/by/username/"):
			name := strings.TrimPrefix(r.URL.Path, "/users/by/username/")
			json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": "U1", "username": name, "public_metrics": map[string]any{"followers_count": 2400}}})
		case r.URL.Path == "/users/U1/tweets":
			if r.URL.Query().Get("max_results") != "20" {
				t.Errorf("max_results = %s", r.URL.Query().Get("max_results"))
			}
			json.NewEncoder(w).Encode(map[string]any{"data": []any{
				map[string]any{"id": "1", "text": "big one", "created_at": recent, "public_metrics": map[string]any{"impression_count": 9000, "like_count": 300}},
				map[string]any{"id": "2", "text": "small", "created_at": recent, "public_metrics": map[string]any{"impression_count": 1000, "like_count": 20}},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer xs.Close()
	old := xapi.BaseURL
	xapi.BaseURL = xs.URL
	defer func() { xapi.BaseURL = old }()

	get := func(q, ip string) (int, string) {
		req, _ := http.NewRequest(http.MethodGet, app.URL+"/check?u="+q, nil)
		req.Header.Set("X-Forwarded-For", ip)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if strings.Contains(string(b), "<no value>") {
			t.Fatal("unfilled template value")
		}
		return resp.StatusCode, string(b)
	}

	// No bearer token configured: page shows it's unavailable, X isn't called.
	if code, body := get("someone", "1.1.1.1"); code != 200 || !strings.Contains(body, "isn't available") || calls != 0 {
		t.Fatalf("off: %d calls=%d", code, calls)
	}
	s.Cfg.XBearerToken = "app-token"
	s.Cfg.CheckerPerIP, s.Cfg.CheckerDailyLimit = 2, 3

	code, body := get("%40Rival_1", "1.1.1.1")
	if code != 200 || !strings.Contains(body, "@Rival_1") || !strings.Contains(body, "5,000") || !strings.Contains(body, "big one") {
		t.Fatalf("check: %d %.300s", code, body)
	}
	before := calls
	if code, _ := get("rival_1", "9.9.9.9"); code != 200 || calls != before {
		t.Fatalf("cached handle should not call X again (calls %d -> %d)", before, calls)
	}
	if code, body := get("bad-handle!", "1.1.1.1"); code != 400 || !strings.Contains(body, "look like an X username") {
		t.Fatalf("invalid handle: %d", code)
	}
	if code, _ := get("nobody", "1.1.1.1"); code != 404 { // 2nd fresh check for this visitor
		t.Fatalf("missing account: %d", code)
	}
	if code, body := get("third", "1.1.1.1"); code != 429 || !strings.Contains(body, "free checks. Sign in") {
		t.Fatalf("per-visitor limit: %d", code)
	}
	if code, _ := get("third", "2.2.2.2"); code != 200 { // 3rd fresh check overall
		t.Fatalf("other visitor: %d", code)
	}
	if code, body := get("fourth", "3.3.3.3"); code != 429 || !strings.Contains(body, "limit for free checks") {
		t.Fatalf("daily limit: %d", code)
	}
}
