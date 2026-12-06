package web

import (
	"html/template"
	"net/http"
	"time"

	"amplifly/internal/algo"
	"amplifly/internal/model"
	"amplifly/internal/plans"
	"amplifly/internal/store"
)

var algoTmpl = template.Must(template.New("algo").Parse(layoutTop + `
<section style="padding-top:10px">
<h2>How X's algorithm works</h2>
<p class="sub">From X's public ranking code at <a href="{{.Repo}}" rel="noopener" target="_blank">github.com/xai-org/x-algorithm</a>. We check it twice a day{{if .Full}} and email you when X changes it{{end}}.{{if not .Checked.IsZero}} Last checked {{.Checked.Format "Jan 2, 3:04 PM"}} UTC.{{end}}</p>

{{if .Full}}
{{with .Latest}}<div class="card" style="margin:16px 0{{if $.LatestNew}};border-color:#5B4BD6{{end}}"><h3>{{if $.LatestNew}}New update{{else}}Latest update{{end}}: {{.Date}}</h3>{{range .Points}}<p>{{.}}</p>{{end}}<p class="sub"><a href="{{.Source}}" rel="noopener" target="_blank">X's release note</a></p></div>{{end}}
{{end}}

<div class="card" style="margin:16px 0"><h3>How X picks what people see</h3>
<ol class="ahow">{{range .How}}<li>{{.}}</li>{{end}}</ol></div>

<div class="card" style="margin:16px 0"><h3>What that means for you</h3>
{{range $i, $p := .Points}}<div class="arule"><b>{{$p.Title}}</b><p class="sub">{{$p.Body}}</p><p class="ado">{{$p.Do}}</p></div>{{end}}
{{if not .Full}}<div class="arule"><p><b>{{.Hidden}} more rules, every X algorithm update, and an email when X changes it</b> come with Creator and Agency.</p><p><a class="btn" href="/app?upgrade=creator">Get Creator, $15 a month</a></p></div>{{end}}
<p class="sub" style="margin-top:12px">Weights are X's public defaults. X's live service can use different values and runs experiments, so treat them as direction, not exact maths.</p>
</div>

{{if .Full}}
<div class="card" style="margin:16px 0"><h3>Every update</h3>
{{range .Updates}}<div class="arule"><b>{{.Date}}</b>{{range .Points}}<p class="sub">{{.}}</p>{{end}}</div>{{end}}
</div>
{{end}}
<style>ol.ahow{padding-left:20px;margin:8px 0 0}ol.ahow li{margin-bottom:8px}.arule{border-top:1px solid #e6e6e6;padding:12px 0}.arule:first-of-type{border-top:0}.arule p{margin:4px 0}.ado{color:#1A7F4B;font-weight:600}</style>
</section>` + layoutBottom))

func (s *Server) algorithmPage(w http.ResponseWriter, r *http.Request, u model.User) {
	now := time.Now()
	st := store.AlgoFor(s.Store)
	full := plans.Get(store.PlanFor(s.Store, u, now)).AlgoUpdates
	view := struct {
		pageData
		Full      bool
		Repo      string
		Checked   time.Time
		Latest    *algo.Update
		LatestNew bool
		How       []string
		Points    []algo.Point
		Hidden    int
		Updates   []algo.Update
	}{pageData: s.data(r), Full: full, Repo: algo.RepoURL, Checked: st.CheckedAt, How: algo.HowItWorks, Points: algo.Guide, Updates: st.Updates}
	if l, ok := st.Latest(); ok {
		view.Latest, view.LatestNew = &l, l.IsNew(now)
	}
	if !full {
		const free = 3
		view.Points, view.Hidden = algo.Guide[:free], len(algo.Guide)-free
	}
	algoTmpl.Execute(w, view)
}
