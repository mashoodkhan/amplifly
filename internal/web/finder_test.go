package web

import (
	"amplifly/internal/store"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"amplifly/internal/finder"
)

type fakeFinder struct{}

func (fakeFinder) Search(_ context.Context, q string, _ int) ([]finder.Post, error) {
	out := []finder.Post{{ID: "1", Views: 5000, Author: finder.Author{Handle: "devguy", Name: "Dev Guy", Followers: 20000}}}
	for i := 2; i <= 6; i++ {
		out = append(out, finder.Post{ID: fmt.Sprint(i), Views: 4000, Author: finder.Author{Handle: fmt.Sprintf("dev%d", i), Followers: 20000}})
	}
	return out, nil
}
func (fakeFinder) UserPosts(_ context.Context, h string) ([]finder.Post, error) {
	var out []finder.Post
	for i := 0; i < 8; i++ {
		out = append(out, finder.Post{ID: string(rune('a' + i)), URL: "https://x.com/devguy/status/1", Views: 8000, Likes: 200,
			Text: "shipping ai agents today", Created: time.Now().Add(-time.Duration(i+2) * 24 * time.Hour), Author: finder.Author{Handle: h, Followers: 20000}})
	}
	return out, nil
}

func TestFinderFreeThenCreditsAndOwnerOnly(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	s.Finder = fakeFinder{}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	post := func() *http.Response {
		req, _ := http.NewRequest(http.MethodPost, app.URL+"/app/finder", strings.NewReader(url.Values{"keywords": {"ai agents"}, "min": {"1000"}, "max": {"100000"}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "http://app.test")
		req.AddCookie(testSession(s, "42"))
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	resp := post()
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, "/f/") {
		t.Fatalf("first (free) shortlist: %d %s", resp.StatusCode, loc)
	}
	var body string
	for i := 0; i < 50; i++ {
		req, _ := http.NewRequest(http.MethodGet, app.URL+loc, nil)
		req.AddCookie(testSession(s, "42"))
		r, _ := c.Do(req)
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		if strings.Contains(body, "@devguy") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(body, "@devguy") || !strings.Contains(body, "$50–120") {
		t.Fatalf("shortlist page missing creator or price: %s", body[len(body)/2:])
	}
	// Second one needs a credit; user has none.
	if resp := post(); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("second shortlist without credits: %d", resp.StatusCode)
	}
	// Someone else can't see it.
	other, _, _ := s.Store.GetUser("42")
	other.ID, other.Username = "77", "other"
	s.Store.UpsertUser(other)
	req, _ := http.NewRequest(http.MethodGet, app.URL+loc, nil)
	req.AddCookie(testSession(s, "77"))
	if r, _ := c.Do(req); r.StatusCode != http.StatusNotFound {
		t.Fatalf("other user saw shortlist: %d", r.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodGet, app.URL+loc+".csv", nil)
	req.AddCookie(testSession(s, "42"))
	if r, _ := c.Do(req); r.Header.Get("Content-Type") != "text/csv; charset=utf-8" {
		t.Fatal("csv")
	}
}

func TestBrandLoginPlan(t *testing.T) {
	r := httptest.NewRequest("GET", "/auth/x/login?brand=1", nil)
	if got := loginPlan(r); got != "brand" {
		t.Fatalf("loginPlan = %q, want brand", got)
	}
}

func TestShortlistProgressOwnerOnly(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	ss := s.Store.(store.Shortlists)
	sl := &finder.Shortlist{ID: "sprog1", OwnerID: "42", Status: finder.StatusRunning, CreatedAt: time.Now()}
	ss.SaveShortlist(sl)
	finderProgress.Store(sl.ID, finder.Progress{Stage: "read", Done: 3, Total: 30, Seen: 120, Found: 2})
	defer finderProgress.Delete(sl.ID)
	get := func(user string) (int, string) {
		req, _ := http.NewRequest("GET", app.URL+"/f/sprog1/progress", nil)
		req.AddCookie(testSession(s, user))
		r, _ := http.DefaultClient.Do(req)
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	if code, body := get("42"); code != 200 || !strings.Contains(body, `"stage":"read"`) || !strings.Contains(body, `"Seen":120`) {
		t.Fatalf("progress: %d %s", code, body)
	}
	other, _, _ := s.Store.GetUser("42")
	other.ID = "77"
	s.Store.UpsertUser(other)
	if code, _ := get("77"); code != http.StatusNotFound {
		t.Fatalf("other user saw progress: %d", code)
	}
}

type tinyFinder struct{ fakeFinder }

func (tinyFinder) Search(_ context.Context, q string, _ int) ([]finder.Post, error) {
	return []finder.Post{{ID: "1", Views: 5000, Author: finder.Author{Handle: "devguy", Followers: 20000}}}, nil
}

func TestTooFewCreatorsRefunds(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	s.Finder = tinyFinder{}
	req, _ := http.NewRequest(http.MethodPost, app.URL+"/app/finder", strings.NewReader(url.Values{"keywords": {"ai agents"}, "size": {"50"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://app.test")
	req.AddCookie(testSession(s, "42"))
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, _ := c.Do(req)
	id := strings.TrimPrefix(r.Header.Get("Location"), "/f/")
	ss := s.Store.(store.Shortlists)
	for i := 0; i < 100; i++ {
		if sl, _, _ := ss.GetShortlist(id); sl != nil && sl.Status != finder.StatusRunning {
			if !sl.Refunded || sl.Request.Size != 50 {
				t.Fatalf("not refunded: %+v", sl)
			}
			u, _, _ := s.Store.GetUser("42")
			if u.FinderFreeUsed {
				t.Fatal("free search not given back")
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("shortlist never finished")
}
