package plan

import (
	"sort"
	"strconv"
	"strings"
)

// Scorecard is one creator's record across a brand's campaigns.
type Scorecard struct {
	Handle, Name, Avatar string
	Campaigns            int     // campaigns they were in (not dropped)
	Posts                int     // posts with live numbers
	Fees                 float64 // fees paid or agreed for those posts
	Views                int64
	CPM                  float64 // fees per 1,000 real views
	VsUsual              float64 // average of views / typical views
	Undisclosed          int
	Verdict              string // "Book again", "Maybe", "Don't rebook", "Not enough data"
	Why                  string
	LastCampaign         string
	LastPlanID           string
}

// Scorecards builds a record per creator from the owner's campaigns, best first.
func Scorecards(plans []*Plan) []Scorecard {
	by := map[string]*Scorecard{}
	vs := map[string][]float64{}
	var order []string
	// newest campaign last so LastCampaign ends up the most recent
	sorted := append([]*Plan(nil), plans...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].CreatedAt.Before(sorted[j].CreatedAt) })
	for _, p := range sorted {
		for _, c := range p.Creators {
			if c.Status == Dropped || c.Status == Shortlisted || c.Status == Contacted {
				continue
			}
			k := strings.ToLower(c.Handle)
			sc, ok := by[k]
			if !ok {
				sc = &Scorecard{Handle: c.Handle}
				by[k] = sc
				order = append(order, k)
			}
			if c.Name != "" {
				sc.Name = c.Name
			}
			if c.Avatar != "" {
				sc.Avatar = c.Avatar
			}
			sc.Campaigns++
			sc.LastCampaign, sc.LastPlanID = p.Name, p.ID
			if c.Live == nil || c.Live.Missing {
				continue
			}
			sc.Posts++
			sc.Fees += c.Fee
			sc.Views += c.Live.Views
			if !c.Live.Disclosed {
				sc.Undisclosed++
			}
			if r := c.VsUsual(); r > 0 {
				vs[k] = append(vs[k], r)
			}
		}
	}
	out := make([]Scorecard, 0, len(order))
	for _, k := range order {
		sc := by[k]
		if sc.Views > 0 && sc.Fees > 0 {
			sc.CPM = sc.Fees / float64(sc.Views) * 1000
		}
		if r := vs[k]; len(r) > 0 {
			var sum float64
			for _, x := range r {
				sum += x
			}
			sc.VsUsual = sum / float64(len(r))
		}
		sc.Verdict, sc.Why = verdict(*sc)
		out = append(out, *sc)
	}
	rank := map[string]int{"Book again": 0, "Maybe": 1, "Don't rebook": 2, "Not enough data": 3}
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].Verdict] != rank[out[j].Verdict] {
			return rank[out[i].Verdict] < rank[out[j].Verdict]
		}
		return out[i].Views > out[j].Views
	})
	return out
}

// GoodCPM is the cost per 1,000 views we count as a good deal on X; the
// finder's fair price uses $6–15.
const GoodCPM, HighCPM = 15.0, 30.0

func verdict(sc Scorecard) (string, string) {
	if sc.Posts == 0 {
		return "Not enough data", "No checked posts yet. Check posts on the campaign page after they go live."
	}
	switch {
	case sc.VsUsual >= 0.8 && (sc.CPM == 0 || sc.CPM <= GoodCPM):
		return "Book again", "Delivered their usual reach or more" + cpmText(sc)
	case sc.VsUsual > 0 && sc.VsUsual < 0.4, sc.CPM > HighCPM:
		why := "Sponsored post got well under their usual views"
		if sc.CPM > HighCPM {
			why = "Expensive for the views it got"
		}
		return "Don't rebook", why + cpmText(sc)
	default:
		return "Maybe", "Mixed result" + cpmText(sc) + ". Rebook at a lower fee."
	}
}

func cpmText(sc Scorecard) string {
	if sc.CPM == 0 {
		return ""
	}
	return " at $" + trim2(sc.CPM) + " per 1,000 views"
}

func trim2(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }
