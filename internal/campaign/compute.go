package campaign

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"amplifly/internal/numfmt"
	"amplifly/internal/xapi"
)

// Verdicts for "book again?".
const (
	VerdictBook  = "book"  // book again
	VerdictMaybe = "maybe" // worth another try, with changes
	VerdictSkip  = "skip"  // don't rebook at this price
)

// Row is one campaign post and how it did.
type Row struct {
	PostID    string    `json:"post_id"`
	URL       string    `json:"url"`
	AuthorID  string    `json:"author_id"`
	Username  string    `json:"username"`
	Name      string    `json:"name"`
	Followers int64     `json:"followers"`
	PostedAt  time.Time `json:"posted_at"`
	Text      string    `json:"text"`

	Views       int64 `json:"views"`
	Likes       int64 `json:"likes"`
	Reposts     int64 `json:"reposts"`
	Replies     int64 `json:"replies"`
	Quotes      int64 `json:"quotes"`
	Bookmarks   int64 `json:"bookmarks"`
	Engagements int64 `json:"engagements"`

	EngRate      float64 `json:"eng_rate"`       // % of views
	ShareOfViews float64 `json:"share_of_views"` // % of campaign views

	Fee        float64 `json:"fee,omitempty"`
	HasFee     bool    `json:"has_fee,omitempty"`
	CPM        float64 `json:"cpm,omitempty"` // fee per 1,000 views
	HasCPM     bool    `json:"has_cpm,omitempty"`
	CostPerEng float64 `json:"cost_per_eng,omitempty"`

	UsualViews       int64   `json:"usual_views,omitempty"` // median views of their earlier posts
	UsualPosts       int     `json:"usual_posts,omitempty"` // how many earlier posts that median is from
	HasUsual         bool    `json:"has_usual,omitempty"`   //
	VsUsual          float64 `json:"vs_usual,omitempty"`    // this post's views / usual views
	ViewsPerFollower float64 `json:"views_per_follower"`    // % of followers

	Verdict      string   `json:"verdict"`
	Reasons      []string `json:"reasons"`
	FairPrice    float64  `json:"fair_price,omitempty"`
	HasFairPrice bool     `json:"has_fair_price,omitempty"`
}

// Count is a label and how often it came up.
type Count struct {
	Label string `json:"label"`
	N     int    `json:"n"`
}

// Reactions summarises what people wrote in replies and quote posts.
type Reactions struct {
	Read       int     `json:"read"`    // comments read
	Replies    int     `json:"replies"` // of which replies
	Quotes     int     `json:"quotes"`  // of which quote posts
	Classified bool    `json:"classified"`
	Positive   int     `json:"positive"`
	Neutral    int     `json:"neutral"`
	Negative   int     `json:"negative"`
	Buying     int     `json:"buying"` // "trying it", "signed up", "where can I get this"
	Questions  []Count `json:"questions,omitempty"`
	OldPosts   int     `json:"old_posts"` // posts over 7 days old: replies not readable
}

// Result is the finished campaign report.
type Result struct {
	Rows        []Row     `json:"rows"`
	Missing     []string  `json:"missing,omitempty"` // post links that could not be read
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	TotalViews  int64     `json:"total_views"`
	TotalEng    int64     `json:"total_eng"`
	EngRate     float64   `json:"eng_rate"`
	TotalFees   float64   `json:"total_fees"`
	FeesFor     int       `json:"fees_for"` // posts with a fee
	CPM         float64   `json:"cpm"`      // fees / views of the posts with fees, per 1,000
	HasCPM      bool      `json:"has_cpm"`
	TopTwoShare float64   `json:"top_two_share"` // % of views from the two biggest posts
	Reactions   Reactions `json:"reactions"`
	Headline    string    `json:"headline"`
	NextSteps   []string  `json:"next_steps"`

	XPostReads int64   `json:"x_post_reads"`
	XUserReads int64   `json:"x_user_reads"`
	CostUSD    float64 `json:"cost_usd"`
}

// Input is everything fetched for a campaign, ready to compute.
type Input struct {
	Entries []Entry
	Posts   []xapi.PublicPost
	Authors map[string]xapi.Author
	// Usual maps an author id to the views of their earlier original posts.
	Usual map[string][]int64
}

func median(xs []int64) int64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]int64(nil), xs...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

func medianF(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

func money(f float64) string {
	if f >= 100 || f == math.Trunc(f) {
		return "$" + numfmt.Int(int64(math.Round(f)))
	}
	return fmt.Sprintf("$%.2f", f)
}

func pct(f float64) string { return numfmt.Pct(f) }

// VsUsualText says how a post did against the creator's usual views:
// "2.4x" above 1.15x, otherwise a whole percentage like "85%".
func VsUsualText(r float64) string {
	if r >= 1.15 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", r), ".0") + "x"
	}
	return fmt.Sprintf("%.0f%%", r*100)
}

// Compute turns the fetched data into the report numbers. Pure: no I/O.
func Compute(in Input) Result {
	var res Result
	byID := map[string]xapi.PublicPost{}
	for _, p := range in.Posts {
		byID[p.ID] = p
	}
	var feeViews int64
	for _, e := range in.Entries {
		p, ok := byID[e.PostID]
		if !ok {
			res.Missing = append(res.Missing, e.URL)
			continue
		}
		a := in.Authors[p.AuthorID]
		r := Row{PostID: p.ID, URL: e.URL, AuthorID: p.AuthorID, Username: a.Username, Name: a.Name,
			Followers: a.Followers, PostedAt: p.CreatedAt, Text: p.Text,
			Views: p.Impressions, Likes: p.Likes, Reposts: p.Reposts, Replies: p.Replies, Quotes: p.Quotes,
			Bookmarks: p.Bookmarks, Engagements: p.Engagements(), Fee: e.Fee, HasFee: e.HasFee}
		if r.Username != "" {
			r.URL = "https://x.com/" + r.Username + "/status/" + r.PostID
		}
		if r.Views > 0 {
			r.EngRate = float64(r.Engagements) / float64(r.Views) * 100
		}
		if r.Followers > 0 {
			r.ViewsPerFollower = float64(r.Views) / float64(r.Followers) * 100
		}
		if r.HasFee && r.Views > 0 {
			r.CPM, r.HasCPM = r.Fee/float64(r.Views)*1000, true
		}
		if r.HasFee && r.Engagements > 0 {
			r.CostPerEng = r.Fee / float64(r.Engagements)
		}
		if usual := in.Usual[p.AuthorID]; len(usual) >= MinBaseline {
			r.UsualViews, r.UsualPosts, r.HasUsual = median(usual), len(usual), true
			if r.UsualViews > 0 {
				r.VsUsual = float64(r.Views) / float64(r.UsualViews)
			}
		}
		res.TotalViews += r.Views
		res.TotalEng += r.Engagements
		if r.HasFee {
			res.TotalFees += r.Fee
			res.FeesFor++
			feeViews += r.Views
		}
		if res.Start.IsZero() || r.PostedAt.Before(res.Start) {
			res.Start = r.PostedAt
		}
		if r.PostedAt.After(res.End) {
			res.End = r.PostedAt
		}
		res.Rows = append(res.Rows, r)
	}
	if res.TotalViews > 0 {
		res.EngRate = float64(res.TotalEng) / float64(res.TotalViews) * 100
	}
	if res.FeesFor > 0 && feeViews > 0 {
		res.CPM, res.HasCPM = res.TotalFees/float64(feeViews)*1000, true
	}
	// Biggest posts first.
	sort.SliceStable(res.Rows, func(i, j int) bool { return res.Rows[i].Views > res.Rows[j].Views })
	var engRates []float64
	for i := range res.Rows {
		r := &res.Rows[i]
		if res.TotalViews > 0 {
			r.ShareOfViews = float64(r.Views) / float64(res.TotalViews) * 100
		}
		if r.Views > 0 {
			engRates = append(engRates, r.EngRate)
		}
	}
	if len(res.Rows) >= 2 && res.TotalViews > 0 {
		res.TopTwoShare = res.Rows[0].ShareOfViews + res.Rows[1].ShareOfViews
	}
	medEng := medianF(engRates)
	for i := range res.Rows {
		judge(&res.Rows[i], res, medEng, len(res.Rows))
	}
	return res
}

// judge sets the verdict, its reasons and the fair price for one row.
//
//	skip:  views under 40% of their usual, or cost per 1,000 views over 2x the campaign's
//	book:  views at least 70% of usual (or unknown), cost per 1,000 views at most 1.25x
//	       the campaign's (or unknown), and engagement rate at least 70% of the campaign median
//	maybe: everything else
func judge(r *Row, res Result, medEng float64, n int) {
	reachBad := r.HasUsual && r.VsUsual < 0.4
	reachOK := !r.HasUsual || r.VsUsual >= 0.7
	costBad := r.HasCPM && res.HasCPM && res.FeesFor >= 2 && r.CPM > res.CPM*2
	costOK := !r.HasCPM || !res.HasCPM || res.FeesFor < 2 || r.CPM <= res.CPM*1.25
	engOK := n < 3 || medEng == 0 || r.EngRate >= medEng*0.7
	engBad := n >= 3 && medEng > 0 && r.EngRate < medEng*0.4

	switch {
	case r.Views == 0:
		r.Verdict = VerdictMaybe
		r.Reasons = append(r.Reasons, "X shows no views for this post yet")
	case reachBad || costBad:
		r.Verdict = VerdictSkip
	case reachOK && costOK && engOK:
		r.Verdict = VerdictBook
	default:
		r.Verdict = VerdictMaybe
	}

	if r.HasUsual {
		v := VsUsualText(r.VsUsual)
		switch {
		case r.VsUsual >= 1.2:
			r.Reasons = append(r.Reasons, fmt.Sprintf("%s views, %s their usual %s: above their normal reach",
				numfmt.Compact(r.Views), v, numfmt.Compact(r.UsualViews)))
		case r.VsUsual < 0.4:
			r.Reasons = append(r.Reasons, fmt.Sprintf("%s views, only %s of their usual %s: the post flopped or their reach isn't what it looks like",
				numfmt.Compact(r.Views), v, numfmt.Compact(r.UsualViews)))
		case r.VsUsual < 0.7:
			r.Reasons = append(r.Reasons, fmt.Sprintf("%s views, %s of their usual %s: below their normal reach",
				numfmt.Compact(r.Views), v, numfmt.Compact(r.UsualViews)))
		default:
			r.Reasons = append(r.Reasons, fmt.Sprintf("%s views, in line with their usual %s",
				numfmt.Compact(r.Views), numfmt.Compact(r.UsualViews)))
		}
	} else if r.Views > 0 {
		r.Reasons = append(r.Reasons, "Not enough earlier posts to compare with their usual reach")
	}
	if r.HasCPM && res.HasCPM && res.FeesFor >= 2 {
		ratio := r.CPM / res.CPM
		switch {
		case ratio <= 0.75:
			r.Reasons = append(r.Reasons, fmt.Sprintf("Good value: %s per 1,000 views vs the campaign's %s", money(r.CPM), money(res.CPM)))
		case ratio > 2:
			r.Reasons = append(r.Reasons, fmt.Sprintf("Expensive: %s per 1,000 views, %sx the campaign's %s",
				money(r.CPM), strings.TrimSuffix(fmt.Sprintf("%.1f", ratio), ".0"), money(res.CPM)))
		case ratio > 1.25:
			r.Reasons = append(r.Reasons, fmt.Sprintf("Above average cost: %s per 1,000 views vs the campaign's %s", money(r.CPM), money(res.CPM)))
		}
	}
	if engBad {
		r.Reasons = append(r.Reasons, fmt.Sprintf("Low interaction: %s of viewers engaged vs %s across the campaign", pct(r.EngRate), pct(medEng)))
	} else if n >= 3 && medEng > 0 && r.EngRate >= medEng*1.5 {
		r.Reasons = append(r.Reasons, fmt.Sprintf("Strong interaction: %s of viewers engaged vs %s across the campaign", pct(r.EngRate), pct(medEng)))
	}

	// Fair price: what their usual reach is worth at this campaign's average rate.
	if res.HasCPM && res.FeesFor >= 2 && r.HasUsual && r.UsualViews > 0 {
		fp := math.Round(res.CPM*float64(r.UsualViews)/1000/10) * 10
		if fp < 10 {
			fp = 10
		}
		r.FairPrice, r.HasFairPrice = fp, true
	}
}

// Finish writes the headline and next steps from the numbers (no AI).
func Finish(res *Result) {
	n := len(res.Rows)
	if n == 0 {
		res.Headline = "None of these posts could be read. Check the links are public posts."
		return
	}
	h := fmt.Sprintf("%d %s reached %s views", n, plural(n, "post", "posts"), numfmt.Int(res.TotalViews))
	if res.HasCPM {
		h += fmt.Sprintf(" for %s, %s per 1,000 views", money(res.TotalFees), money(res.CPM))
	}
	h += "."
	if n >= 3 && res.TopTwoShare >= 60 {
		h += fmt.Sprintf(" Two creators drove %s of the views.", pct(res.TopTwoShare))
	}
	var skips []Row
	for _, r := range res.Rows {
		if r.Verdict == VerdictSkip {
			skips = append(skips, r)
		}
	}
	if len(skips) == 1 {
		h += fmt.Sprintf(" @%s underdelivered.", skips[0].Username)
	} else if len(skips) > 1 {
		h += fmt.Sprintf(" %d creators underdelivered.", len(skips))
	}
	res.Headline = h

	var steps []string
	// Best creator to book more of.
	var best *Row
	for i := range res.Rows {
		r := &res.Rows[i]
		if r.Verdict != VerdictBook {
			continue
		}
		if best == nil || (r.HasCPM && best.HasCPM && r.CPM < best.CPM) || (!best.HasCPM && r.VsUsual > best.VsUsual) {
			best = r
		}
	}
	if best != nil {
		s := fmt.Sprintf("Book @%s again", best.Username)
		if best.HasCPM {
			s += fmt.Sprintf(": %s per 1,000 views", money(best.CPM))
		} else {
			s += fmt.Sprintf(": %s views", numfmt.Compact(best.Views))
		}
		s += ", and look for more creators like them."
		steps = append(steps, s)
	}
	for _, r := range skips {
		s := fmt.Sprintf("Don't rebook @%s", r.Username)
		if r.HasFee {
			s += " at " + money(r.Fee)
		}
		if r.HasFairPrice {
			s += fmt.Sprintf(". Their usual reach is worth about %s at this campaign's rate", money(r.FairPrice))
		}
		steps = append(steps, s+".")
	}
	for _, r := range res.Rows {
		if r.Verdict != VerdictSkip && r.HasFee && r.HasFairPrice && r.FairPrice >= r.Fee*1.3 && r.Fee > 0 {
			steps = append(steps, fmt.Sprintf("@%s is underpriced: you paid %s, their usual reach is worth about %s at this campaign's rate. Lock in the next post early.",
				r.Username, money(r.Fee), money(r.FairPrice)))
		}
	}
	for _, r := range res.Rows {
		if r.Verdict != VerdictSkip && r.HasFee && r.HasFairPrice && r.FairPrice <= r.Fee*0.75 {
			steps = append(steps, fmt.Sprintf("Negotiate @%s down: you paid %s, their usual reach is worth about %s at this campaign's rate.",
				r.Username, money(r.Fee), money(r.FairPrice)))
		}
	}
	re := res.Reactions
	if len(re.Questions) > 0 && re.Questions[0].N >= 2 {
		steps = append(steps, fmt.Sprintf("Answer \"%s\" in the next round of posts: it came up %d times.", re.Questions[0].Label, re.Questions[0].N))
	}
	if re.Classified && re.Read >= 10 && re.Negative*5 > re.Read {
		steps = append(steps, fmt.Sprintf("%d of %d comments were negative. Read them before briefing the next creators.", re.Negative, re.Read))
	}
	if n >= 3 && res.TopTwoShare >= 60 && best != nil {
		steps = append(steps, "Most views came from two creators. Next time, put more of the budget there.")
	}
	if res.FeesFor == 0 {
		steps = append(steps, "Add what you paid each creator to see cost per 1,000 views, who was worth it and fair prices.")
	}
	res.NextSteps = steps
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
