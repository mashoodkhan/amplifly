package campaign

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"amplifly/internal/model"
	"amplifly/internal/xapi"
)

func TestParseLinks(t *testing.T) {
	in := `https://x.com/alice/status/1866000000000000001 $600
twitter.com/bob/status/1866000000000000002?s=20  1,200
https://x.com/alice/status/1866000000000000001 $999
  1866000000000000003 , 80.50
https://mobile.twitter.com/carol/statuses/1866000000000000004
not a link
https://x.com/i/web/status/1866000000000000005 $0`
	es, bad := ParseLinks(in)
	if len(bad) != 1 || bad[0] != "not a link" {
		t.Fatalf("bad lines: %q", bad)
	}
	want := []struct {
		id  string
		fee float64
		has bool
	}{
		{"1866000000000000001", 600, true},
		{"1866000000000000002", 1200, true}, // ?s=20 is not the fee
		{"1866000000000000003", 80.5, true},
		{"1866000000000000004", 0, false},
		{"1866000000000000005", 0, true},
	}
	if len(es) != len(want) {
		t.Fatalf("got %d entries: %+v", len(es), es)
	}
	for i, w := range want {
		if es[i].PostID != w.id || es[i].Fee != w.fee || es[i].HasFee != w.has {
			t.Errorf("entry %d = %+v, want %+v", i, es[i], w)
		}
	}
	if !strings.HasPrefix(es[1].URL, "https://twitter.com/bob/status/") {
		t.Errorf("url not normalised: %s", es[1].URL)
	}
}

// Four creators: one great value, one fine, one that flopped vs their usual,
// one wildly expensive.
func campaignInput() Input {
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	mk := func(id, author string, views, likes, replies int64) xapi.PublicPost {
		return xapi.PublicPost{ID: id, AuthorID: author, ConversationID: id, CreatedAt: at, Impressions: views, Likes: likes, Replies: replies}
	}
	rep := func(v int64) []int64 { return []int64{v, v, v, v, v, v} }
	return Input{
		Entries: []Entry{
			{URL: "u1", PostID: "1", Fee: 600, HasFee: true},
			{URL: "u2", PostID: "2", Fee: 1200, HasFee: true},
			{URL: "u3", PostID: "3", Fee: 800, HasFee: true},
			{URL: "u4", PostID: "4", Fee: 600, HasFee: true},
			{URL: "u5", PostID: "5"}, // deleted post
		},
		Posts: []xapi.PublicPost{
			mk("1", "a", 180000, 3000, 400),
			mk("2", "b", 112000, 1300, 150),
			mk("3", "c", 9000, 20, 5),
			mk("4", "d", 12000, 200, 30),
		},
		Authors: map[string]xapi.Author{
			"a": {ID: "a", Username: "devsarah", Followers: 48000},
			"b": {ID: "b", Username: "aibuilder", Followers: 120000},
			"c": {ID: "c", Username: "growthguy", Followers: 85000},
			"d": {ID: "d", Username: "pricey", Followers: 20000},
		},
		Usual: map[string][]int64{"a": rep(120000), "b": rep(100000), "c": rep(40000), "d": rep(12000)},
	}
}

func TestComputeVerdictsAndPrices(t *testing.T) {
	res := Compute(campaignInput())
	Finish(&res)
	if len(res.Rows) != 4 || len(res.Missing) != 1 || res.Missing[0] != "u5" {
		t.Fatalf("rows %d missing %v", len(res.Rows), res.Missing)
	}
	if res.TotalViews != 313000 || res.TotalFees != 3200 || !res.HasCPM {
		t.Fatalf("totals: %+v", res)
	}
	if got := fmt.Sprintf("%.2f", res.CPM); got != "10.22" { // 3200 / 313,000 * 1000
		t.Fatalf("cpm %s", got)
	}
	by := map[string]Row{}
	for _, r := range res.Rows {
		by[r.Username] = r
	}
	if res.Rows[0].Username != "devsarah" {
		t.Fatalf("not sorted by views: %s first", res.Rows[0].Username)
	}
	cases := map[string]string{"devsarah": VerdictBook, "aibuilder": VerdictBook, "growthguy": VerdictSkip, "pricey": VerdictSkip}
	for u, want := range cases {
		if by[u].Verdict != want {
			t.Errorf("%s verdict %s, want %s (reasons %q)", u, by[u].Verdict, want, by[u].Reasons)
		}
	}
	g := by["growthguy"]
	if !g.HasUsual || g.UsualViews != 40000 || fmt.Sprintf("%.3f", g.VsUsual) != "0.225" {
		t.Fatalf("growthguy usual: %+v", g)
	}
	if !strings.Contains(strings.Join(g.Reasons, "|"), "only 22% of their usual 40k") {
		t.Errorf("growthguy reasons: %q", g.Reasons)
	}
	// Fair price = campaign CPM x usual views / 1000, to the nearest $10.
	if s := by["devsarah"]; !s.HasFairPrice || s.FairPrice != 1230 { // 10.22 * 120 = 1226.8
		t.Errorf("devsarah fair price %v", s.FairPrice)
	}
	if p := by["pricey"]; !strings.Contains(strings.Join(p.Reasons, "|"), "Expensive: $50 per 1,000 views, 4.9x") {
		t.Errorf("pricey reasons: %q", p.Reasons)
	}
	if !strings.HasPrefix(res.Headline, "4 posts reached 313,000 views for $3,200, $10.22 per 1,000 views.") ||
		!strings.Contains(res.Headline, "Two creators drove 93.3% of the views") || !strings.Contains(res.Headline, "2 creators underdelivered") {
		t.Errorf("headline: %s", res.Headline)
	}
	steps := strings.Join(res.NextSteps, "\n")
	for _, want := range []string{"Book @devsarah again: $3.33 per 1,000 views", "Don't rebook @growthguy at $800", "@devsarah is underpriced: you paid $600"} {
		if !strings.Contains(steps, want) {
			t.Errorf("missing step %q in:\n%s", want, steps)
		}
	}
}

func TestComputeWithoutFeesOrBaseline(t *testing.T) {
	in := campaignInput()
	for i := range in.Entries {
		in.Entries[i].HasFee, in.Entries[i].Fee = false, 0
	}
	in.Usual = map[string][]int64{"a": {1, 2}} // too few earlier posts
	res := Compute(in)
	Finish(&res)
	for _, r := range res.Rows {
		if r.HasCPM || r.HasFairPrice || r.HasUsual {
			t.Fatalf("invented a number: %+v", r)
		}
	}
	if !strings.Contains(strings.Join(res.NextSteps, " "), "Add what you paid") {
		t.Errorf("steps: %q", res.NextSteps)
	}
}

type fakeReader struct {
	in      Input
	replies int
	asked   []string
}

func (f *fakeReader) PostsByIDs(_ context.Context, ids []string) ([]xapi.PublicPost, map[string]xapi.Author, error) {
	return f.in.Posts, f.in.Authors, nil
}
func (f *fakeReader) QuotePosts(_ context.Context, id string, max int) ([]xapi.Comment, error) {
	return []xapi.Comment{{ID: "q" + id, Text: "quote about " + id}}, nil
}
func (f *fakeReader) RecentReplies(_ context.Context, conv, author string, max int) ([]xapi.Comment, error) {
	f.replies++
	return []xapi.Comment{{Text: "does it work with stripe?"}, {Text: "signed up!"}}, nil
}
func (f *fakeReader) PublicPosts(_ context.Context, userID string, start, end time.Time, max int) (xapi.PublicResult, error) {
	f.asked = append(f.asked, userID)
	var posts []model.Post
	for i, v := range f.in.Usual[userID] {
		posts = append(posts, model.Post{ID: fmt.Sprintf("%s-%d", userID, i), Impressions: v})
	}
	return xapi.PublicResult{Posts: posts}, nil
}

type fakeClassifier struct{}

func (fakeClassifier) Classify(_ context.Context, _ string, cs []string) ([]Label, error) {
	out := make([]Label, len(cs))
	for i, c := range cs {
		switch {
		case strings.Contains(c, "stripe"):
			out[i] = Label{Sentiment: "neu", Question: "Stripe support"}
		case strings.Contains(c, "signed up"):
			out[i] = Label{Sentiment: "pos", Buying: true}
		default:
			out[i] = Label{Sentiment: "pos"}
		}
	}
	return out, nil
}

func TestBuild(t *testing.T) {
	in := campaignInput()
	rd := &fakeReader{in: in}
	c := &Campaign{Entries: in.Entries, Brand: "Ledgerly"}
	now := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	res, err := Build(context.Background(), rd, fakeClassifier{}, c, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(rd.asked) != 4 || rd.replies != 4 {
		t.Fatalf("baseline asked %v, replies read %d", rd.asked, rd.replies)
	}
	re := res.Reactions
	if re.Read != 12 || re.Quotes != 4 || re.Replies != 8 || re.Buying != 4 || re.Positive != 8 || re.Neutral != 4 {
		t.Fatalf("reactions: %+v", re)
	}
	if len(re.Questions) != 1 || re.Questions[0].N != 4 || re.Questions[0].Label != "Stripe support" {
		t.Fatalf("questions: %+v", re.Questions)
	}
	if !strings.Contains(strings.Join(res.NextSteps, " "), `Answer "Stripe support"`) {
		t.Errorf("steps: %q", res.NextSteps)
	}

	// Posts older than 7 days: no reply reads, flagged.
	rd2 := &fakeReader{in: in}
	res2, _ := Build(context.Background(), rd2, nil, c, now.Add(10*24*time.Hour))
	if rd2.replies != 0 || res2.Reactions.OldPosts != 4 || res2.Reactions.Classified {
		t.Fatalf("old posts: replies %d, %+v", rd2.replies, res2.Reactions)
	}
}

func TestRender(t *testing.T) {
	in := campaignInput()
	res, _ := Build(context.Background(), &fakeReader{in: in}, fakeClassifier{}, &Campaign{Entries: in.Entries}, time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))
	c := &Campaign{Name: "Ledgerly launch", Brand: "Ledgerly", Entries: in.Entries, Status: StatusDone, Result: &res,
		FinishedAt: time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)}
	out, err := Render(c, nil, "https://amplifly.app")
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{"Ledgerly launch", "Creator scorecard", "@devsarah", "Don&#39;t rebook", "Stripe support", "Made with Amplifly", "$3,200", "22%"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	// White-label: agency name, colour and logo; no Amplifly anywhere.
	logo := "data:image/png;base64,iVBORw0KGgo="
	out, err = Render(c, &model.Brand{Name: "Sarah Social", Color: "#ff5500", Logo: logo}, "https://amplifly.app")
	if err != nil {
		t.Fatal(err)
	}
	s = string(out)
	if strings.Contains(s, "Amplifly") || !strings.Contains(s, `src="`+logo+`"`) || !strings.Contains(s, "--sky:#FF5500") {
		t.Errorf("white-label not applied")
	}
	// Hostile brand values are dropped, not rendered.
	out, _ = Render(c, &model.Brand{Name: "X", Color: "red;}</style><script>", Logo: "javascript:alert(1)"}, "")
	if s = string(out); strings.Contains(s, "<script>") || strings.Contains(s, "javascript:") {
		t.Errorf("unsafe brand values rendered")
	}
	// Running page refreshes itself.
	out, _ = Render(&Campaign{Name: "x", Status: StatusRunning, Entries: in.Entries}, nil, "")
	if !strings.Contains(string(out), `http-equiv="refresh"`) {
		t.Errorf("running page should refresh")
	}
}
