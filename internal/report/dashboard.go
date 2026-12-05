package report

import (
	"fmt"
	"html/template"
	"sort"
	"strings"

	"amplifly/internal/insights"
	"amplifly/internal/stats"
)

// PlanRow is one suggested post for next week.
type PlanRow struct {
	Day, Time      string // "Tue", "8 AM–12 PM"; empty if there's no timing data yet
	Format, Topic  string
	Hook, Why      string
	FromText       string // the winning post this idea borrows its pattern from
	FromURL        string
	FromImpression int64
}

// dash is everything the dashboard layout adds on top of the stats.
type dash struct {
	Spark     template.HTML
	HeatMax   int64
	BestCell  string // "Tue 8 PM–12 AM"
	Plan      []PlanRow
	Topics    []insights.TopicStat
	TopicMax  int64
	FormatMax int64
	Formats   []stats.Group
	PostAvg   int64 // avg views per original post
	ReplyAvg  int64 // avg views per reply
	ReplyMax  int64
	PostShare int // % of views from original posts (rest from replies)
	Initial   string
	Tags      []string // niche + top topics, for the profile header
}

func buildDash(r *Report) dash {
	s := r.Stats
	d := dash{Spark: spark(s.Days), Topics: r.Insights.Topics, Formats: s.Formats,
		PostAvg: s.Summary.AvgOriginalImpressions, ReplyAvg: s.Signals.AvgPerReply}
	d.ReplyMax = max(d.PostAvg, d.ReplyAvg)
	if tot := s.Summary.OriginalImpressions + s.Summary.ReplyImpressions; tot > 0 {
		d.PostShare = int((s.Summary.OriginalImpressions*100 + tot/2) / tot)
	}
	if r := []rune(r.Name + r.Username); len(r) > 0 {
		d.Initial = strings.ToUpper(string(r[0]))
	}
	seen := map[string]bool{}
	add := func(t string) {
		if t != "" && !seen[strings.ToLower(t)] && len(d.Tags) < 4 {
			seen[strings.ToLower(t)] = true
			d.Tags = append(d.Tags, t)
		}
	}
	add(r.Insights.Niche)
	for _, t := range r.Insights.Topics {
		add(t.Name)
	}
	for _, t := range d.Topics {
		d.TopicMax = max(d.TopicMax, t.AvgImpressions)
	}
	for _, f := range d.Formats {
		d.FormatMax = max(d.FormatMax, f.AvgImpressions)
	}

	// Best day/time slots, best first, one per day.
	type slot struct {
		row, block int
		avg        int64
	}
	var slots []slot
	for i, row := range s.Heat {
		for b, c := range row.Cells {
			if c.Count > 0 {
				slots = append(slots, slot{i, b, c.AvgImpressions})
				d.HeatMax = max(d.HeatMax, c.AvgImpressions)
			}
		}
	}
	sort.SliceStable(slots, func(i, j int) bool { return slots[i].avg > slots[j].avg })
	if len(slots) > 0 {
		d.BestCell = s.Heat[slots[0].row].Day + " " + stats.BlockLabel(slots[0].block)
	}
	var picked []slot
	usedDay := map[int]bool{}
	for _, sl := range slots {
		if !usedDay[sl.row] {
			usedDay[sl.row] = true
			picked = append(picked, sl)
		}
	}
	// If there are fewer good days than ideas, reuse the best slots.
	for i := 0; len(picked) > 0 && len(picked) < len(r.Insights.Ideas); i++ {
		picked = append(picked, picked[i%len(picked)])
	}

	byID := map[string]stats.PostLite{}
	for _, p := range s.Posts {
		byID[p.ID] = p
	}
	type withOrder struct {
		row   PlanRow
		order int
	}
	var rows []withOrder
	for i, idea := range r.Insights.Ideas {
		if i >= 5 {
			break
		}
		pr := PlanRow{Format: idea.Format, Topic: idea.Topic, Hook: idea.Hook, Why: idea.Why}
		if p, ok := byID[idea.BasedOn]; ok {
			pr.FromText, pr.FromURL, pr.FromImpression = p.Text, p.URL, p.Impressions
		}
		order := 100 + i
		if i < len(picked) {
			pr.Day, pr.Time = s.Heat[picked[i].row].Day, stats.BlockLabel(picked[i].block)
			order = picked[i].row*10 + picked[i].block
		}
		rows = append(rows, withOrder{pr, order})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].order < rows[j].order })
	for _, w := range rows {
		d.Plan = append(d.Plan, w.row)
	}
	return d
}

// spark draws impressions per day as a small filled line.
func spark(days []stats.DayPoint) template.HTML {
	if len(days) < 2 {
		return ""
	}
	const w, h = 120.0, 34.0
	var top int64 = 1
	for _, d := range days {
		top = max(top, d.Impressions)
	}
	var pts []string
	for i, d := range days {
		x := float64(i) / float64(len(days)-1) * w
		y := h - 2 - float64(d.Impressions)/float64(top)*(h-6)
		pts = append(pts, fmt.Sprintf("%.1f,%.1f", x, y))
	}
	line := strings.Join(pts, " ")
	return template.HTML(fmt.Sprintf(`<svg class="spark" viewBox="0 0 %.0f %.0f" preserveAspectRatio="none" aria-hidden="true"><polygon points="0,%.0f %s %.0f,%.0f" fill="currentColor" opacity=".14"/><polyline points="%s" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" stroke-linecap="round" vector-effect="non-scaling-stroke"/></svg>`,
		w, h, h, line, w, h, line))
}

// heatLevel maps a cell's average to 0 (no posts) .. 4 (best).
func heatLevel(c stats.HeatCell, top int64) int {
	if c.Count == 0 || top <= 0 {
		return 0
	}
	f := float64(c.AvgImpressions) / float64(top)
	switch {
	case f >= .75:
		return 4
	case f >= .45:
		return 3
	case f >= .2:
		return 2
	default:
		return 1
	}
}

var shortBlocks = []string{"12a", "4a", "8a", "12p", "4p", "8p"}
