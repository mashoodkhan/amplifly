package report

import (
	"fmt"
	"html/template"
	"sort"
	"strings"
	"time"

	"amplifly/internal/insights"
	"amplifly/internal/stats"
)

// PlanRow is one suggested post for next week.
type PlanRow struct {
	Day, Time      string // "Tue", "8 AM–12 PM"; empty if there's no timing data yet
	Format, Topic  string
	Hook, Why      string
	Post           string // the full ready-to-post text
	FromText       string // the winning post this idea borrows its pattern from
	FromURL        string
	FromImpression int64
}

// DayPlan is one day's ready-to-post posts.
type DayPlan struct {
	Day   string
	Posts []PlanRow
}

// dash is everything the dashboard layout adds on top of the stats.
type dash struct {
	Spark     template.HTML
	HeatMax   int64
	BestCell  string // "Tue 8 PM–12 AM"
	Plan      []PlanRow
	Days      []DayPlan // Plan grouped by day, for the posts tab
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
	// Two posts a day: the two 4-hour blocks where posts did best overall
	// (weighted by how many posts were there), 8 AM and 8 PM blocks if unknown.
	var blockSum [6]int64
	var blockN [6]int
	for _, row := range s.Heat {
		for bl, c := range row.Cells {
			blockSum[bl] += c.AvgImpressions * int64(c.Count)
			blockN[bl] += c.Count
		}
	}
	var blocks []int
	for bl := 0; bl < 6; bl++ {
		if blockN[bl] > 0 {
			blocks = append(blocks, bl)
		}
	}
	sort.SliceStable(blocks, func(i, j int) bool {
		return blockSum[blocks[i]]/int64(blockN[blocks[i]]) > blockSum[blocks[j]]/int64(blockN[blocks[j]])
	})
	for _, def := range []int{2, 5, 3} {
		if len(blocks) >= 2 {
			break
		}
		if !containsInt(blocks, def) {
			blocks = append(blocks, def)
		}
	}
	blocks = blocks[:2]
	sort.Ints(blocks) // morning slot first
	// The plan covers the 7 days from the day the report arrives, so a
	// Friday report starts on Friday, not on the window's first day.
	start := r.GeneratedAt
	if start.IsZero() {
		start = time.Now()
	}
	days := make([]string, 7)
	for i := range days {
		days[i] = start.AddDate(0, 0, i).Weekday().String()[:3]
	}

	byID := map[string]stats.PostLite{}
	for _, p := range s.Posts {
		byID[p.ID] = p
	}
	for i, idea := range r.Insights.Ideas {
		if i >= 14 {
			break
		}
		pr := PlanRow{Format: idea.Format, Topic: idea.Topic, Hook: idea.Hook, Post: idea.Post, Why: idea.Why}
		if pr.Post == "" {
			pr.Post = idea.Hook
		}
		if p, ok := byID[idea.BasedOn]; ok {
			pr.FromText, pr.FromURL, pr.FromImpression = p.Text, p.URL, p.Impressions
		}
		pr.Day, pr.Time = days[(i/2)%len(days)], stats.BlockLabel(blocks[i%2])
		d.Plan = append(d.Plan, pr)
		if n := len(d.Days); n == 0 || d.Days[n-1].Day != pr.Day {
			d.Days = append(d.Days, DayPlan{Day: pr.Day})
		}
		d.Days[len(d.Days)-1].Posts = append(d.Days[len(d.Days)-1].Posts, pr)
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

func containsInt(xs []int, v int) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}
