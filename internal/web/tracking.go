package web

import (
	"context"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"amplifly/internal/brief"
	"amplifly/internal/finder"
	"amplifly/internal/model"
	"amplifly/internal/numfmt"
	"amplifly/internal/plan"
)

// checkEvery limits how often one campaign's posts can be re-checked.
const checkEvery = 5 * time.Minute

func postIDs(p *plan.Plan) []string {
	var ids []string
	for _, c := range p.Creators {
		if c.Status == plan.Dropped {
			continue
		}
		if id := c.PostID(); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func humanAgo(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + " min ago"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d.Hours())) + " h ago"
	default:
		return strconv.Itoa(int(d.Hours()/24)) + " days ago"
	}
}

// checkPlanPosts pulls live numbers for every posted creator (one cheap
// public lookup for up to 100 posts) and checks each says it's an ad.
func (s *Server) checkPlanPosts(w http.ResponseWriter, r *http.Request, u model.User) {
	lk, ok := s.Finder.(finder.PostLookup)
	if !ok || u.OwnerID != "" {
		http.NotFound(w, r)
		return
	}
	p, ok := s.ownPlan(w, r, u)
	if !ok {
		return
	}
	if time.Since(p.CheckedAt) < checkEvery {
		http.Redirect(w, r, "/p/"+p.ID+"?checked=wait", http.StatusSeeOther)
		return
	}
	ids := postIDs(p)
	if len(ids) == 0 {
		http.Redirect(w, r, "/p/"+p.ID, http.StatusSeeOther)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	posts, err := lk.Tweets(ctx, ids)
	if err != nil {
		s.Log.Error("check plan posts", "plan", p.ID, "err", err)
		http.Redirect(w, r, "/p/"+p.ID+"?checked=fail", http.StatusSeeOther)
		return
	}
	s.campaignMu.Lock()
	defer s.campaignMu.Unlock()
	p, ok = s.ownPlan(w, r, u) // re-read under the lock
	if !ok {
		return
	}
	applyLive(p, posts, time.Now().UTC())
	if err := s.savePlan(p); err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/p/"+p.ID+"?checked=1", http.StatusSeeOther)
}

func applyLive(p *plan.Plan, posts []finder.Post, now time.Time) {
	byID := map[string]finder.Post{}
	for _, x := range posts {
		byID[x.ID] = x
	}
	for i := range p.Creators {
		c := &p.Creators[i]
		id := c.PostID()
		if id == "" || c.Status == plan.Dropped {
			continue
		}
		x, found := byID[id]
		live := &plan.Live{CheckedAt: now, Missing: !found}
		if found {
			live.Views, live.Likes, live.Reposts, live.Replies, live.Quotes = x.Views, x.Likes, x.Reposts, x.Replies, x.Quotes
			live.Disclosed = plan.HasDisclosure(x.Text)
			if c.Avatar == "" {
				c.Avatar = x.Author.Avatar
			}
			if c.Name == "" {
				c.Name = x.Author.Name
			}
		}
		c.Live = live
	}
	p.CheckedAt = now
}

var scorecardsTmpl = template.Must(template.New("scorecards").Funcs(template.FuncMap{
	"compact": numfmt.Compact,
	"money":   func(f float64) string { return "$" + numfmt.Int(int64(f+0.5)) },
}).Parse(layoutTop + `
<section style="padding-top:10px">
<p class="sub"><a href="/app">← Dashboard</a></p>
<h2>Creator scorecards</h2>
<p class="sub">Every creator you've worked with across your campaigns: what they cost, the real views their posts got, how that compares with their usual reach, and whether to book them again. Numbers come from "Check posts now" on each campaign.</p>
{{if not .Cards}}<div class="card" style="margin:16px 0"><p class="sub">No creators yet. Mark creators as Agreed or Posted in a <a href="/app/plans">campaign</a> and check their posts once they're live.</p></div>{{end}}
{{range .Cards}}
<div class="card sc" style="margin:12px 0">
<div class="schead"><span class="pcname">{{if .Avatar}}<img src="{{.Avatar}}" alt="" width="36" height="36">{{end}}<b>@{{.Handle}}</b>{{with .Name}} <span class="sub">{{.}}</span>{{end}}</span>
<span class="pill v-{{if eq .Verdict "Book again"}}yes{{else if eq .Verdict "Maybe"}}maybe{{else if eq .Verdict "Don't rebook"}}no{{else}}na{{end}}">{{.Verdict}}</span></div>
<p class="sub">{{.Why}}</p>
<div class="scstats"><div><b>{{.Campaigns}}</b><span>campaigns</span></div><div><b>{{.Posts}}</b><span>posts checked</span></div>
<div><b>{{if .Fees}}{{money .Fees}}{{else}}–{{end}}</b><span>fees</span></div><div><b>{{if .Views}}{{compact .Views}}{{else}}–{{end}}</b><span>real views</span></div>
<div><b>{{if .CPM}}${{printf "%.2f" .CPM}}{{else}}–{{end}}</b><span>per 1,000 views</span></div><div><b>{{if .VsUsual}}{{printf "%.1f" .VsUsual}}×{{else}}–{{end}}</b><span>vs their usual</span></div></div>
{{if .Undisclosed}}<p class="fflag">⚠ {{.Undisclosed}} post{{if gt .Undisclosed 1}}s{{end}} without #ad.</p>{{end}}
<p class="sub">Last campaign: <a href="/p/{{.LastPlanID}}">{{.LastCampaign}}</a></p>
</div>{{end}}
<style>.schead{display:flex;justify-content:space-between;gap:10px;align-items:center;flex-wrap:wrap}.pcname{display:flex;gap:8px;align-items:center}.pcname img{border-radius:50%}
.pill{font-size:12px;font-weight:700;padding:3px 10px;border-radius:999px;background:#eef1f4}.v-yes{background:#d9f2e3}.v-maybe{background:#fff4d6}.v-no{background:#f8dede}
.scstats{display:grid;grid-template-columns:repeat(6,minmax(0,1fr));gap:8px;margin:10px 0}.scstats div{border:1.5px solid var(--line);border-radius:10px;padding:8px}.scstats b{display:block}.scstats span{font-size:12px;color:#536471}
.fflag{color:#b54708;font-size:13.5px}@media(max-width:700px){.scstats{grid-template-columns:repeat(3,minmax(0,1fr))}}</style>
</section>` + layoutBottom))

func (s *Server) scorecardsPage(w http.ResponseWriter, r *http.Request, u model.User) {
	view := struct {
		pageData
		Cards []plan.Scorecard
	}{pageData: s.data(r)}
	if ps, ok := s.planStore(); ok {
		list, _ := ps.ListPlans(u.ID)
		view.Cards = plan.Scorecards(list)
	}
	if err := scorecardsTmpl.Execute(w, view); err != nil {
		s.Log.Error("render scorecards", "err", err)
	}
}

var aiHits = &hitLimiter{}

// writePlanBrief asks AI for a brief and one angle per creator, from what
// the brand already wrote. Limited per account per hour (it costs us).
func (s *Server) writePlanBrief(w http.ResponseWriter, r *http.Request, u model.User) {
	if s.Briefs == nil || u.OwnerID != "" {
		http.NotFound(w, r)
		return
	}
	p, ok := s.ownPlan(w, r, u)
	if !ok {
		return
	}
	if p.Product == "" && p.Brief == "" {
		http.Redirect(w, r, "/p/"+p.ID+"?ai=empty", http.StatusSeeOther)
		return
	}
	if !aiHits.allow(u.ID, 6, time.Now()) {
		http.Redirect(w, r, "/p/"+p.ID+"?ai=wait", http.StatusSeeOther)
		return
	}
	in := brief.Input{Product: p.Product, Link: p.Link, Goal: p.Goal, Notes: p.Brief}
	for _, c := range p.Creators {
		if c.Status != plan.Dropped {
			in.Creators = append(in.Creators, brief.Creator{Handle: c.Handle, Name: c.Name, Bio: c.Bio})
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	out, err := s.Briefs.Write(ctx, in)
	if err != nil {
		s.Log.Error("ai brief", "plan", p.ID, "err", err)
		http.Redirect(w, r, "/p/"+p.ID+"?ai=fail", http.StatusSeeOther)
		return
	}
	s.campaignMu.Lock()
	defer s.campaignMu.Unlock()
	if p, ok = s.ownPlan(w, r, u); !ok {
		return
	}
	p.Brief = out.Brief
	for i := range p.Creators {
		if a, ok := out.Angles[strings.ToLower(p.Creators[i].Handle)]; ok {
			p.Creators[i].Angle = a
		}
	}
	if err := s.savePlan(p); err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/p/"+p.ID+"?ai=1", http.StatusSeeOther)
}
