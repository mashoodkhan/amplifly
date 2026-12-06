package web

import (
	"amplifly/internal/plans"
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"amplifly/internal/campaign"
	"amplifly/internal/model"
	"amplifly/internal/report"
	"amplifly/internal/sample"
	"amplifly/internal/store"
	"amplifly/internal/xapi"
)

func getPage(t *testing.T, u string, cookies ...*http.Cookie) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := noRedirect().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp.StatusCode, string(b)
}

const twoLinks = "https://x.com/alice/status/1866000000000000001 $600\nhttps://x.com/bob/status/1866000000000000002 $300"

// fakeRun finishes a campaign with fixed numbers, like the real runner would.
func fakeRun(cs store.Campaigns, done chan string) func(context.Context, string) error {
	return func(_ context.Context, id string) error {
		c, _, _ := cs.GetCampaign(id)
		at := time.Now().Add(-24 * time.Hour)
		res := campaign.Compute(campaign.Input{Entries: c.Entries,
			Posts: []xapi.PublicPost{
				{ID: "1866000000000000001", AuthorID: "a", CreatedAt: at, Impressions: 60000, Likes: 900},
				{ID: "1866000000000000002", AuthorID: "b", CreatedAt: at, Impressions: 3000, Likes: 10}},
			Authors: map[string]xapi.Author{"a": {Username: "alice", Followers: 9000}, "b": {Username: "bob", Followers: 50000}},
			Usual:   map[string][]int64{"a": {50000, 50000, 50000, 50000, 50000}, "b": {20000, 20000, 20000, 20000, 20000}}})
		campaign.Finish(&res)
		c.Result, c.Status, c.FinishedAt = &res, campaign.StatusDone, time.Now()
		err := cs.SaveCampaign(c)
		done <- id
		return err
	}
}

func TestCampaignsNeedPlan(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	code, body := getPage(t, app.URL+"/app/campaigns", testSession(s, "42"))
	if code != 200 || !strings.Contains(body, "Pay per post, or get posts every month") {
		t.Fatalf("free user page: %d", code)
	}
	resp := postForm(t, noRedirect(), app.URL+"/app/campaigns", url.Values{"name": {"x"}, "links": {twoLinks}}, testSession(s, "42"))
	resp.Body.Close()
	cs := s.Store.(store.Campaigns)
	if list, _ := cs.ListCampaigns("42"); len(list) != 0 {
		t.Fatal("free user created a campaign")
	}
}

func TestCampaignFlow(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	cs := s.Store.(store.Campaigns)
	u, _, _ := s.Store.GetUser("42")
	plans.All["test20"] = plans.Limits{Name: "Test20", WeeklyReports: true, CampaignPosts: 20, WhiteLabel: true}
	defer delete(plans.All, "test20")
	u.Plan = "test20"
	s.Store.UpsertUser(u)
	ran := make(chan string, 4)
	s.CampaignRun = fakeRun(cs, ran)
	sess := testSession(s, "42")

	// Bad line and too many posts are refused with a clear message.
	resp := postForm(t, noRedirect(), app.URL+"/app/campaigns", url.Values{"links": {twoLinks + "\nnot a link"}}, sess)
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "not a link") {
		t.Fatalf("bad line not reported: %s", b)
	}

	resp = postForm(t, noRedirect(), app.URL+"/app/campaigns", url.Values{"name": {"Launch"}, "brand": {"Ledgerly"}, "links": {twoLinks}}, sess)
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, "/c/c") {
		t.Fatalf("create: %d %s", resp.StatusCode, loc)
	}
	id := strings.TrimPrefix(loc, "/c/")
	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Fatal("campaign never ran")
	}

	code, body := getPage(t, app.URL+loc, sess)
	if code != 200 || !strings.Contains(body, "Creator scorecard") || !strings.Contains(body, "@alice") || !strings.Contains(body, "Turn on sharing") {
		t.Fatalf("owner view: %d", code)
	}
	// Private: strangers get 404.
	if code, _ := getPage(t, app.URL+loc); code != 404 {
		t.Fatalf("anonymous saw a private campaign: %d", code)
	}
	resp = postForm(t, noRedirect(), app.URL+loc+"/share", nil, sess)
	resp.Body.Close()
	if code, body := getPage(t, app.URL+loc); code != 200 || strings.Contains(body, "Turn off sharing") {
		t.Fatalf("shared view: %d (owner bar leaked: %v)", code, strings.Contains(body, "sharing"))
	}

	// Monthly limit: 2 of 20 used; 19 more posts is refused.
	if used := cs.CampaignPostsSince("42", monthStart(time.Now())); used != 2 {
		t.Fatalf("used %d", used)
	}
	var many []string
	for i := 0; i < 19; i++ {
		many = append(many, fmt.Sprintf("https://x.com/z/status/%d", 1866000000000000100+i))
	}
	resp = postForm(t, noRedirect(), app.URL+"/app/campaigns", url.Values{"links": {strings.Join(many, "\n")}}, sess)
	b, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "Not enough posts left") {
		t.Fatalf("limit not enforced: %s", b)
	}

	// Another user can't share or delete it.
	s.Store.UpsertUser(model.User{ID: "77", Username: "other", Plan: "agency", Timezone: "UTC"})
	resp = postForm(t, noRedirect(), app.URL+loc+"/delete", nil, testSession(s, "77"))
	resp.Body.Close()
	if _, ok, _ := cs.GetCampaign(id); !ok || resp.StatusCode != 404 {
		t.Fatalf("other user deleted it: %d", resp.StatusCode)
	}
	resp = postForm(t, noRedirect(), app.URL+loc+"/delete", nil, sess)
	resp.Body.Close()
	if _, ok, _ := cs.GetCampaign(id); ok {
		t.Fatal("owner couldn't delete")
	}
}

func brandUpload(t *testing.T, app, name string, logo []byte, sess *http.Cookie) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mw.WriteField("brand_name", name)
	mw.WriteField("brand_color", "#ff5500")
	if logo != nil {
		fw, _ := mw.CreateFormFile("brand_logo", "logo.png")
		fw.Write(logo)
	}
	mw.Close()
	req, _ := http.NewRequest(http.MethodPost, app+"/app/brand", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", "http://app.test")
	req.AddCookie(sess)
	resp, err := noRedirect().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// A 1x1 PNG.
var tinyPNG = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0, 0x1f, 0x15, 0xc4, 0x89}

func TestWhiteLabel(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	cs := s.Store.(store.Campaigns)
	sess := testSession(s, "42")

	// Not on Agency: branding is refused.
	resp := brandUpload(t, app.URL, "Sarah Social", tinyPNG, sess)
	resp.Body.Close()
	if u, _, _ := s.Store.GetUser("42"); u.Brand != nil {
		t.Fatal("non-agency user saved a brand")
	}

	u, _, _ := s.Store.GetUser("42")
	u.Plan = "agency"
	s.Store.UpsertUser(u)
	// SVG (could carry script) is refused even if named .png.
	resp = brandUpload(t, app.URL, "Sarah Social", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), sess)
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "PNG or JPG") {
		t.Fatalf("svg accepted: %s", b)
	}
	resp = brandUpload(t, app.URL, "Sarah Social", tinyPNG, sess)
	resp.Body.Close()
	u, _, _ = s.Store.GetUser("42")
	if u.Brand == nil || u.Brand.Name != "Sarah Social" || u.Brand.Color != "#FF5500" || !strings.HasPrefix(u.Brand.Logo, "data:image/png;base64,") {
		t.Fatalf("brand not saved: %+v", u.Brand)
	}

	// Campaign report: agency branding, no Amplifly.
	c := &campaign.Campaign{ID: "cbrand1", OwnerID: "42", Name: "Launch", Status: campaign.StatusDone, Shared: true,
		Entries: []campaign.Entry{{PostID: "1"}}, Result: &campaign.Result{Headline: "ok"}, CreatedAt: time.Now()}
	cs.SaveCampaign(c)
	_, body := getPage(t, app.URL+"/c/cbrand1")
	if strings.Contains(body, "Amplifly") || !strings.Contains(body, `alt="Sarah Social"`) {
		t.Fatalf("campaign not white-labelled")
	}

	// A client account's weekly report shows the agency brand; the agency's own doesn't.
	s.Store.UpsertUser(model.User{ID: "900", Username: "client", OwnerID: "42", Timezone: "UTC"})
	for _, uid := range []string{"900", "42"} {
		rep := sampleReport(t, uid)
		rep.Shared = true
		s.Store.SaveReport(rep)
		_, body := getPage(t, app.URL+"/r/"+rep.ID)
		branded := strings.Contains(body, `alt="Sarah Social"`)
		if (uid == "900") != branded {
			t.Errorf("user %s report branded=%v", uid, branded)
		}
	}
	// Plan lapses: branding stops.
	u.Plan, u.PlanEndsAt = "agency", time.Now().Add(-time.Hour)
	s.Store.UpsertUser(u)
	if _, body := getPage(t, app.URL+"/c/cbrand1"); !strings.Contains(body, "Amplifly") {
		t.Fatal("brand still shown after the plan ended")
	}
}

func sampleReport(t *testing.T, userID string) *report.Report {
	t.Helper()
	r, err := sample.Report(time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	r.ID = "rep" + userID
	r.UserID = userID
	return r
}
