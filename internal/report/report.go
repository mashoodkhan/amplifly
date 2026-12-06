// Package report assembles and renders the weekly report page.
package report

import (
	"amplifly/internal/algo"
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"strings"
	"time"

	"amplifly/internal/campaign"
	"amplifly/internal/insights"
	"amplifly/internal/model"
	"amplifly/internal/numfmt"
	"amplifly/internal/plans"
	"amplifly/internal/stats"
	"amplifly/internal/tone"
)

// Report is one generated weekly report, stored as-is so it never changes later.
type Report struct {
	ID          string             `json:"id"` // unguessable, used in /r/{id}
	UserID      string             `json:"user_id"`
	Username    string             `json:"username"`
	Name        string             `json:"name"`
	AvatarURL   string             `json:"avatar_url,omitempty"`
	WindowKey   string             `json:"window_key"`
	WindowLabel string             `json:"window_label"`
	Partial     bool               `json:"partial"`
	FreeTier    bool               `json:"free_tier,omitempty"` // made on the Free plan (no AI)
	Timezone    string             `json:"timezone"`
	GeneratedAt time.Time          `json:"generated_at"`
	Stats       stats.Stats        `json:"stats"`
	Tone        tone.Result        `json:"tone"`
	Insights    insights.Insights  `json:"insights"`
	XPostReads  int64              `json:"x_post_reads"`
	XCostUSD    float64            `json:"x_cost_usd"`
	Shared      bool               `json:"shared"`
	Sample      bool               `json:"sample"` // demo data, shown with a banner
	Competitors []stats.Competitor `json:"competitors,omitempty"`
	// Kind is "" for weekly and signup reports, "midweek" for the Tuesday check.
	Kind    string         `json:"kind,omitempty"`
	Midweek *stats.Midweek `json:"midweek,omitempty"`
	// Algo is the X algorithm section (Creator and Agency).
	Algo *algo.Brief `json:"algo,omitempty"`
}

//go:embed template.html
var pageHTML string

var funcs = template.FuncMap{
	"compact": numfmt.Compact,
	"int":     numfmt.Int,
	"pct":     numfmt.Pct,
	"fmtName": func(s string) string {
		switch s {
		case "text":
			return "Text"
		case "image":
			return "Image"
		case "video":
			return "Video"
		case "link":
			return "Link"
		case "poll":
			return "Poll"
		case "post":
			return "Single posts"
		case "thread":
			return "Threads"
		case "quote":
			return "Quotes"
		case "reply":
			return "Replies"
		}
		return s
	},
	"plural": func(n int, one, many string) string {
		if n == 1 {
			return one
		}
		return many
	},
	"short": func(s string, n int) string {
		s = strings.Join(strings.Fields(s), " ")
		r := []rune(s)
		if len(r) <= n {
			return s
		}
		return string(r[:n]) + "…"
	},
	"delta": deltaBadge,
	// clip shortens text but keeps line breaks (post text is shown pre-wrap)
	"clip": func(s string, n int) string {
		r := []rune(strings.TrimSpace(s))
		if len(r) <= n {
			return string(r)
		}
		return string(r[:n]) + "…"
	},
	"add":        func(a, b int) int { return a + b },
	"heatlv":     heatLevel,
	"blk":        func(i int) string { return shortBlocks[i] },
	"blocklabel": stats.BlockLabel,
	"upper":      strings.ToUpper,
	"minus":      func(a, b int) int { return a - b },
	"odd":        func(i int) bool { return i%2 == 1 },
	// barw is value as a % of max for bar widths, at least 2 so tiny values still show.
	"barw": func(v, max int64) int {
		if max <= 0 || v <= 0 {
			return 0
		}
		w := int(float64(v) / float64(max) * 100)
		if w < 2 {
			w = 2
		}
		if w > 100 {
			w = 100
		}
		return w
	},
	"pctw": func(p float64) int {
		if p < 0 {
			return 0
		}
		if p > 100 {
			return 100
		}
		return int(p + .5)
	},
	"seq": func(n int) []int {
		out := make([]int, n)
		for i := range out {
			out[i] = i
		}
		return out
	},
	// dec formats a rate with at most one decimal: 3.0 -> "3", 3.24 -> "3.2"
	"dec": func(f float64) string {
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.1f", f), "0"), ".")
	},
}

var page = template.Must(template.New("report").Funcs(funcs).Parse(pageHTML))

// deltaBadge renders "▲ 32%" / "▼ 12%" against last week.
func deltaBadge(ds []stats.Delta, metric string) template.HTML {
	for _, d := range ds {
		if d.Metric != metric || d.Pct == nil {
			continue
		}
		v := *d.Pct
		switch {
		case v > 0:
			return template.HTML(fmt.Sprintf(`<span class="delta up">▲ %s%%</span>`, numfmt.Int(int64(v))))
		case v < 0:
			return template.HTML(fmt.Sprintf(`<span class="delta down">▼ %s%%</span>`, numfmt.Int(int64(-v))))
		default:
			return `<span class="delta flat">no change</span>`
		}
	}
	return ""
}

type view struct {
	R          *Report
	S          stats.Stats
	G          stats.Signals
	DailyChart template.HTML
	BestFormat *stats.Group        // best format with enough posts to compare, if any
	WorstFmt   *stats.Group        // weakest format with enough posts, if different
	TopTargets []stats.ReplyTarget // top reply targets, at most 3
	ScoreClass string
	BaseURL    string
	FDelta     int64
	HasFDelta  bool
	CompCap    int
	TopMax     int64 // best post's impressions, for post bars
	CompMax    int64 // largest avg impressions in the comparison, for bars
	dash
	brandView
}

// brandView is the white-label part of a page: empty means Amplifly branding.
type brandView struct {
	BrandName string
	LogoURL   template.URL
	Accent    template.CSS
}

func makeBrand(b *model.Brand) brandView {
	v := brandView{Accent: "#1D9BF0"}
	if b == nil || strings.TrimSpace(b.Name) == "" {
		return v
	}
	v.BrandName = b.Name
	if c := campaign.SafeColor(b.Color); c != "" {
		v.Accent = template.CSS(c)
	}
	if u, ok := campaign.SafeLogo(b.Logo); ok {
		v.LogoURL = u
	}
	return v
}

// Render returns the full HTML page for a report with Amplifly branding.
func Render(r *Report, baseURL string) ([]byte, error) { return RenderBranded(r, baseURL, nil) }

// RenderBranded renders with an agency's white-label brand (nil = Amplifly).
func RenderBranded(r *Report, baseURL string, brand *model.Brand) ([]byte, error) {
	if r.Kind == "midweek" {
		return renderMidweek(r, baseURL, makeBrand(brand))
	}
	s := r.Stats
	v := view{R: r, S: s, G: s.Signals, BaseURL: baseURL, CompCap: plans.CompetitorPostCap, brandView: makeBrand(brand), dash: buildDash(r)}
	if d := s.Summary.FollowersDelta; d != nil {
		v.FDelta, v.HasFDelta = *d, true
	}

	var daily []bar
	for _, d := range s.Days {
		daily = append(daily, bar{Label: d.Label, Value: d.Impressions})
	}
	v.DailyChart = VBars(daily, 640, 160)

	var enough []stats.Group // Formats is sorted best first
	for _, g := range s.Formats {
		if g.Enough {
			enough = append(enough, g)
		}
	}
	if len(enough) > 0 {
		v.BestFormat = &enough[0]
	}
	if len(enough) > 1 {
		v.WorstFmt = &enough[len(enough)-1]
	}
	if len(s.Top) > 0 {
		v.TopMax = s.Top[0].Impressions
	}
	v.CompMax = s.Summary.AvgOriginalImpressions
	for _, c := range r.Competitors {
		if c.AvgImpressions > v.CompMax {
			v.CompMax = c.AvgImpressions
		}
	}
	v.TopTargets = s.ReplyTargets
	if len(v.TopTargets) > 3 {
		v.TopTargets = v.TopTargets[:3]
	}

	switch {
	case r.Tone.Score >= 85:
		v.ScoreClass = "good"
	case r.Tone.Score >= 65:
		v.ScoreClass = "ok"
	default:
		v.ScoreClass = "bad"
	}

	var buf bytes.Buffer
	if err := page.Execute(&buf, v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
