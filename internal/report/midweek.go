package report

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"

	"amplifly/internal/numfmt"
	"amplifly/internal/stats"
)

// MidweekLines writes the Tuesday check text from the numbers (no AI, so
// nothing to validate).
func MidweekLines(m stats.Midweek) (headline string, lines []string) {
	if m.Posts == 0 {
		headline = "No original posts yet this week."
	} else {
		headline = fmt.Sprintf("So far this week: %d %s and %s impressions.", m.Posts, plural(m.Posts, "post", "posts"), numfmt.Int(m.Impressions))
	}
	if m.HasPrev {
		switch {
		case m.Posts < m.PrevPostsSameDays:
			lines = append(lines, fmt.Sprintf("By this point last week you'd posted %d. You're %d behind that pace.", m.PrevPostsSameDays, m.PrevPostsSameDays-m.Posts))
		case m.Posts > m.PrevPostsSameDays:
			lines = append(lines, fmt.Sprintf("You're ahead of last week's pace: %d by this point last week.", m.PrevPostsSameDays))
		default:
			lines = append(lines, "Same number of posts as this point last week.")
		}
		if m.Posts > 0 && m.PrevAvgImpressions > 0 {
			lines = append(lines, fmt.Sprintf("Your posts are averaging %s impressions so far, vs %s per post last week. This week's newest posts are still growing.",
				numfmt.Int(m.AvgImpressions), numfmt.Int(m.PrevAvgImpressions)))
		}
	}
	if m.Posts == 0 || (m.HasPrev && m.Posts < m.PrevPostsSameDays) {
		lines = append(lines, "Two days left in this report's week. A post or two before Wednesday night keeps your numbers up.")
	} else {
		lines = append(lines, "Keep going: Friday's report covers through Wednesday night.")
	}
	return headline, lines
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

//go:embed midweek.html
var midweekHTML string

var midweekPage = template.Must(template.New("midweek").Funcs(funcs).Parse(midweekHTML))

func renderMidweek(r *Report, baseURL string, b brandView) ([]byte, error) {
	if r.Midweek == nil {
		return nil, fmt.Errorf("midweek report %s has no data", r.ID)
	}
	var buf bytes.Buffer
	err := midweekPage.Execute(&buf, struct {
		R       *Report
		M       stats.Midweek
		Lines   []string
		BaseURL string
		brandView
	}{r, *r.Midweek, r.Insights.Do, baseURL, b})
	return buf.Bytes(), err
}
