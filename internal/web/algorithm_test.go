package web

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"amplifly/internal/algo"
)

func TestAlgorithmPage(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	get := func(path string) string {
		req, _ := http.NewRequest(http.MethodGet, app.URL+path, nil)
		req.AddCookie(testSession(s, "42"))
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: %v %v", path, err, resp.StatusCode)
		}
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	page := get("/app/algorithm")
	if !strings.Contains(page, algo.Guide[0].Title) || strings.Contains(page, algo.Guide[5].Title) || !strings.Contains(page, "Get Creator") {
		t.Fatal("free users should see a teaser")
	}
	if !strings.Contains(get("/app"), "X algorithm") {
		t.Fatal("dashboard card missing")
	}
	u, _, _ := s.Store.GetUser("42")
	u.Plan = "creator"
	s.Store.UpsertUser(u)
	page = get("/app/algorithm")
	if !strings.Contains(page, algo.Guide[len(algo.Guide)-2].Title) || !strings.Contains(page, "October 26th, 2026") || strings.Contains(page, "Get Creator") {
		t.Fatal("creator should see every rule and update")
	}
}
