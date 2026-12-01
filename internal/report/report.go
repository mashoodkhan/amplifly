// Package report assembles and renders the weekly report page.
package report

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"strings"
	"time"

	"amplifly/internal/insights"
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
	WindowKey   string             `json:"window_key"`
	WindowLabel string             `json:"window_label"`
	Partial     bool               `json:"partial"`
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
	"add": func(a, b int) int { return a + b },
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
	R           *Report
	S           stats.Stats
	DailyChart  template.HTML
	FormatChart template.HTML
	HourChart   template.HTML
	SplitChart  template.HTML
	ScoreClass  string
	BaseURL     string
	FDelta      int64
	HasFDelta   bool
	CompCap     int
}

// Render returns the full HTML page for a report.
func Render(r *Report, baseURL string) ([]byte, error) {
	if r.Kind == "midweek" {
		return renderMidweek(r, baseURL)
	}
	s := r.Stats
	v := view{R: r, S: s, BaseURL: baseURL, CompCap: plans.CompetitorPostCap}
	if d := s.Summary.FollowersDelta; d != nil {
		v.FDelta, v.HasFDelta = *d, true
	}

	var daily []bar
	for _, d := range s.Days {
		note := fmt.Sprintf("%d · %d", d.Posts, d.Replies)
		daily = append(daily, bar{Label: d.Label, Value: d.Impressions, Note: note})
	}
	v.DailyChart = VBars(daily, 640, 210)

	var formats []bar
	for _, g := range s.Formats {
		note := fmt.Sprintf("%d %s", g.Count, map[bool]string{true: "post", false: "posts"}[g.Count == 1])
		if !g.Enough {
			note += " · too few"
		}
		formats = append(formats, bar{Label: funcs["fmtName"].(func(string) string)(g.Name), Value: g.AvgImpressions, Note: note, Dim: !g.Enough})
	}
	v.FormatChart = HBars(formats, 640)

	var hours []bar
	for _, h := range s.Hours {
		hours = append(hours, bar{Label: h.Label, Value: h.AvgImpressions,
			Note: fmt.Sprintf("%d %s", h.Count, map[bool]string{true: "post", false: "posts"}[h.Count == 1]), Dim: h.Count < 2, Empty: h.Count == 0})
	}
	v.HourChart = VBars(hours, 640, 200)
	// "Posts" includes thread parts so the split matches reply_impression_share_pct.
	v.SplitChart = Split("Posts", s.Summary.Impressions-s.Summary.ReplyImpressions, "Replies", s.Summary.ReplyImpressions, 640)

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
