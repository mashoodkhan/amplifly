package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"amplifly/internal/campaign"
	"amplifly/internal/credits"
	"amplifly/internal/launch"
	"amplifly/internal/model"
	"amplifly/internal/numfmt"
	"amplifly/internal/plans"
	"amplifly/internal/store"
)

// Quote limits offered on the form, cheapest first.
var launchSizes = []int{100, 200, 300, 500}

type launchSize struct{ Quotes, Credits int }

func (s *Server) launchStore() (store.Launches, bool) {
	ls, ok := s.Store.(store.Launches)
	return ls, ok
}

func (s *Server) creditBalance(id string) int {
	if cr, ok := s.Store.(store.Credits); ok {
		if l, err := cr.GetCredits(id); err == nil {
			return l.Balance(time.Now())
		}
	}
	return 0
}

var launchesTmpl = template.Must(template.New("launches").Funcs(template.FuncMap{"compact": numfmt.Compact}).Parse(layoutTop + `
<section style="padding-top:10px">
{{with .Notice}}<div class="notice">{{.}}</div>{{end}}
<h2>Launch reports</h2>
<p class="sub">Paste your launch post. We measure every quote of it: who quoted, how many views and engagements each quote brought, and how much reach the quotes added on top of your post.</p>
{{if .Managed}}<div class="card" style="margin:16px 0"><p class="sub">This account is managed by an agency; launch reports are made from the agency account.</p></div>
{{else}}
<div class="card" style="margin:16px 0"><h3>New launch report</h3>
<p class="sub">You have <b>{{.Balance}} credits</b>. A report reading up to {{.Base}} quotes takes {{.BaseCredits}} credits; if there are fewer quotes than you chose, the unused credits come back.</p>
<form method="post" action="/app/launches">
<label for="lname">Name <span class="sub">(optional)</span></label><input id="lname" name="name" maxlength="80" placeholder="e.g. Ledgerly v2 launch">
<label for="llink">Launch post link</label><input id="llink" name="link" required placeholder="https://x.com/yourbrand/status/1866...">
<label for="lmax">Read up to</label><select id="lmax" name="max">{{range .Sizes}}<option value="{{.Quotes}}">{{.Quotes}} quotes · {{.Credits}} credits</option>{{end}}</select>
<p><button class="btn"{{if lt .Balance .BaseCredits}} disabled{{end}}>Make the report</button>{{if lt .Balance .BaseCredits}} <a class="btn ghost small" href="/#credits">Buy credits</a>{{end}}</p></form></div>
{{end}}
<div class="card" style="margin:16px 0"><h3>Your launch reports</h3>
{{range .List}}<p><a href="/l/{{.ID}}"><b>{{if .Name}}{{.Name}}{{else}}Launch report{{end}}</b></a> <span class="sub">{{.CreatedAt.Format "Jan 2"}} · {{if eq .Status "running"}}being made{{else if eq .Status "failed"}}failed{{else}}{{.Totals.Quotes}} quotes, {{compact .Totals.Views}} views{{end}}</span></p>
{{else}}<p class="sub">No launch reports yet.</p>{{end}}</div>
</section>` + layoutBottom))

func (s *Server) launchesPage(w http.ResponseWriter, r *http.Request, u model.User) {
	view := struct {
		pageData
		Balance, Base, BaseCredits int
		Sizes                      []launchSize
		List                       []*launch.Launch
		Managed                    bool
	}{pageData: s.data(r), Balance: s.creditBalance(u.ID), Base: plans.LaunchBaseQuotes, BaseCredits: plans.CreditsLaunch, Managed: u.OwnerID != ""}
	for _, q := range launchSizes {
		view.Sizes = append(view.Sizes, launchSize{q, plans.LaunchCredits(q)})
	}
	if ls, ok := s.launchStore(); ok {
		view.List, _ = ls.ListLaunches(u.ID)
	}
	if r.URL.Query().Get("deleted") == "1" {
		view.Notice = "Launch report deleted."
	}
	launchesTmpl.Execute(w, view)
}

func newLaunchID() string {
	b := make([]byte, 12)
	rand.Read(b)
	return "l" + hex.EncodeToString(b)
}

func (s *Server) createLaunch(w http.ResponseWriter, r *http.Request, u model.User) {
	ls, ok := s.launchStore()
	if !ok || u.OwnerID != "" {
		http.Redirect(w, r, "/app/launches", http.StatusSeeOther)
		return
	}
	entries, _ := campaign.ParseLinks(r.FormValue("link"))
	if len(entries) != 1 {
		s.message(w, r, http.StatusBadRequest, "Paste one post link", "Use the link to your launch post, like https://x.com/yourbrand/status/123... Go back and try again.")
		return
	}
	maxQ, _ := strconv.Atoi(r.FormValue("max"))
	if maxQ < plans.LaunchBaseQuotes || maxQ > plans.LaunchMaxQuotes {
		maxQ = plans.LaunchBaseQuotes
	}
	need := plans.LaunchCredits(maxQ)
	now := time.Now()
	l := &launch.Launch{ID: newLaunchID(), OwnerID: u.ID, Name: clip(r.FormValue("name"), 80), PostID: entries[0].PostID,
		MaxQuotes: maxQ, Status: launch.StatusRunning, CreatedAt: now.UTC()}

	s.campaignMu.Lock()
	cr, ok := s.Store.(store.Credits)
	err := fmt.Errorf("credits unavailable")
	if ok {
		err = cr.UpdateCredits(u.ID, func(led *credits.Ledger) error {
			used, e := led.Spend(need, now)
			l.CreditsUsed = used
			return e
		})
	}
	if err == nil {
		if err = ls.SaveLaunch(l); err != nil {
			store.RefundLaunchCredits(s.Store, l, need, now)
		}
	}
	s.campaignMu.Unlock()
	if err != nil {
		s.message(w, r, http.StatusBadRequest, "Not enough credits",
			fmt.Sprintf("Reading up to %d quotes takes %d credits and you have %d. Buy credits on the pricing page, or choose fewer quotes.", maxQ, need, s.creditBalance(u.ID)))
		return
	}
	run := s.LaunchRun
	if run == nil && s.Runner != nil {
		run = func(ctx context.Context, id string) error { return s.Runner.RunLaunch(ctx, ls, id) }
	}
	if run != nil {
		go func(id string) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			if err := run(ctx, id); err != nil {
				s.Log.Error("launch run", "id", id, "err", err)
			}
		}(l.ID)
	}
	http.Redirect(w, r, "/l/"+l.ID, http.StatusSeeOther)
}

func (s *Server) ownLaunch(w http.ResponseWriter, r *http.Request, u model.User) (*launch.Launch, store.Launches, bool) {
	ls, ok := s.launchStore()
	if !ok {
		http.NotFound(w, r)
		return nil, nil, false
	}
	l, ok, err := ls.GetLaunch(r.PathValue("id"))
	if err != nil || !ok || l.OwnerID != u.ID {
		http.NotFound(w, r)
		return nil, nil, false
	}
	return l, ls, true
}

func (s *Server) deleteLaunch(w http.ResponseWriter, r *http.Request, u model.User) {
	l, ls, ok := s.ownLaunch(w, r, u)
	if !ok {
		return
	}
	if l.Status == launch.StatusRunning {
		if time.Since(l.CreatedAt) < 10*time.Minute {
			s.message(w, r, http.StatusConflict, "Still being made", "Wait for the report to finish, then delete it.")
			return
		}
		store.RefundLaunchCredits(s.Store, l, credits.Total(l.CreditsUsed), time.Now()) // never finished
	}
	if err := ls.DeleteLaunch(l.ID); err != nil {
		http.Error(w, "could not delete", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/app/launches?deleted=1", http.StatusSeeOther)
}

func (s *Server) viewLaunch(w http.ResponseWriter, r *http.Request, u model.User) {
	l, _, ok := s.ownLaunch(w, r, u)
	if !ok {
		return
	}
	view := struct {
		L         *launch.Launch
		Brand     *model.Brand
		Accent    string
		BaseURL   string
		Refreshes bool
	}{L: l, Brand: s.brandFor(l.OwnerID), Accent: "#1D9BF0", BaseURL: s.Cfg.BaseURL,
		Refreshes: l.Status == launch.StatusRunning && time.Since(l.CreatedAt) < 10*time.Minute}
	if view.Brand != nil {
		if c := campaign.SafeColor(view.Brand.Color); c != "" {
			view.Accent = c
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := launchViewTmpl.Execute(w, view); err != nil {
		s.Log.Error("render launch", "id", l.ID, "err", err)
	}
}

var launchViewTmpl = template.Must(template.New("launchview").Funcs(template.FuncMap{
	"compact": numfmt.Compact,
	"dec":     func(f float64) string { return strconv.FormatFloat(f, 'f', 1, 64) },
	"short": func(s string, n int) string {
		s = strings.Join(strings.Fields(s), " ")
		if r := []rune(s); len(r) > n {
			return string(r[:n]) + "…"
		}
		return s
	},
	"inc": func(i int) int { return i + 1 },
	"pctOf": func(v, top int64) int64 {
		if top <= 0 {
			return 0
		}
		return v * 100 / top
	},
	"logo": func(b *model.Brand) template.URL {
		if b == nil {
			return ""
		}
		u, _ := campaign.SafeLogo(b.Logo)
		return u
	},
}).Parse(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
{{if .Refreshes}}<meta http-equiv="refresh" content="8">{{end}}
<title>{{if .L.Name}}{{.L.Name}}{{else}}Launch report{{end}} · {{if .Brand}}{{.Brand.Name}}{{else}}Amplifly{{end}}</title>
<style>
@font-face{font-family:"DM Sans";src:url(/fonts/dmsans.woff) format("woff");font-weight:100 1000;font-display:swap}
:root{--ink:#0F1419;--sub:#5B616E;--line:#E3E7EC;--paper:#F4F6F8;--sky:{{.Accent}}}
*{box-sizing:border-box}body{margin:0;background:var(--paper);color:var(--ink);font:15px/1.5 "DM Sans",-apple-system,Segoe UI,Roboto,Arial,sans-serif}
a{color:inherit}.wrap{max-width:1100px;margin:0 auto;padding:14px 14px 40px}
.top{display:flex;justify-content:space-between;align-items:center;margin-bottom:12px}.brand{font-weight:800;text-decoration:none;display:flex;gap:8px;align-items:center}
.btn{font:inherit;font-size:13px;font-weight:700;background:#fff;border:1.5px solid var(--ink);border-radius:9px;padding:6px 12px;cursor:pointer;text-decoration:none;color:var(--ink)}
.card{background:#fff;border:1px solid var(--line);border-radius:14px;padding:16px;margin-bottom:14px;box-shadow:0 10px 24px -16px rgba(15,20,25,.2)}
h1{font-size:22px;margin:0 0 4px}.sub{color:var(--sub);font-size:13px}
.orig{white-space:pre-wrap;font-size:14.5px;margin:8px 0}
.kpis{display:grid;grid-template-columns:repeat(4,1fr);gap:12px;margin-bottom:14px}
.kpi{background:#fff;border:1px solid var(--line);border-radius:14px;padding:12px 14px}.kpi .l{font-size:12px;color:var(--sub);font-weight:600}.kpi .v{font-size:26px;font-weight:800;line-height:1.15}.kpi .c{font-size:11.5px;color:var(--sub)}
table{width:100%;border-collapse:collapse;font-size:13.5px}th{text-align:left;font-size:11.5px;color:var(--sub);font-weight:600;padding:6px 6px;border-bottom:1px solid var(--line)}
td{padding:9px 6px;border-bottom:1px solid var(--line);vertical-align:top}td.n,th.n{text-align:right;white-space:nowrap}
.who b{display:block}.who span{font-size:12px;color:var(--sub)}.qt{font-size:12.5px;color:var(--sub);max-width:340px}
.bar{height:6px;background:#EEF1F4;border-radius:99px;overflow:hidden;margin-top:4px}.bar i{display:block;height:100%;background:var(--sky);border-radius:99px}
.notice{background:#fff;border:1px solid var(--line);border-left:3px solid var(--sky);border-radius:9px;padding:10px 12px;margin-bottom:12px}
@media(max-width:700px){.kpis{grid-template-columns:1fr 1fr}.qt,.hide-m{display:none}}
@media print{.btn,.noprint{display:none}body{background:#fff}.card{box-shadow:none}}
</style></head><body><div class="wrap">
<div class="top">{{if .Brand}}<span class="brand">{{with logo .Brand}}<img src="{{.}}" alt="" style="max-height:30px">{{end}}{{.Brand.Name}}</span>{{else}}<a class="brand" href="{{.BaseURL}}/app"><img src="/favicon.svg" alt="" width="22" height="22">Amplifly</a>{{end}}
<span class="noprint"><a class="btn" href="/app/launches">All launch reports</a> <button class="btn" onclick="window.print()">Download PDF</button></span></div>
<h1>{{if .L.Name}}{{.L.Name}}{{else}}Launch report{{end}}</h1>
{{if eq .L.Status "running"}}<div class="notice">Reading the quotes of your launch post. This page refreshes by itself; it usually takes under a minute.</div>
{{else if eq .L.Status "failed"}}<div class="notice">{{.L.Error}}</div>
{{else}}
{{with .L.Post}}<div class="card"><div class="sub">@{{.Username}} · {{.CreatedAt.Format "Jan 2, 2006"}} · <a href="{{.URL}}">open on X</a></div><div class="orig">{{short .Text 300}}</div>
<div class="sub"><b>{{compact .Views}}</b> views · <b>{{compact .Likes}}</b> likes · <b>{{compact .Reposts}}</b> reposts · <b>{{compact .Quotes}}</b> quotes · <b>{{compact .Bookmarks}}</b> saves</div></div>{{end}}
<div class="kpis">
<div class="kpi"><div class="l">Quotes measured</div><div class="v">{{.L.Totals.Quotes}}</div><div class="c">from {{.L.Totals.Accounts}} accounts</div></div>
<div class="kpi"><div class="l">Views from quotes</div><div class="v">{{compact .L.Totals.Views}}</div><div class="c">on top of your post's views</div></div>
<div class="kpi"><div class="l">Extra reach</div><div class="v">+{{dec .L.Totals.ExtraReach}}%</div><div class="c">quote views vs your post's views</div></div>
<div class="kpi"><div class="l">Engagements on quotes</div><div class="v">{{compact .L.Totals.Engagements}}</div><div class="c">likes, reposts, replies, quotes, saves</div></div>
</div>
{{if .L.MoreQuotes}}<div class="notice">There are more quotes than this report read ({{.L.MaxQuotes}}). Make another report with a higher limit to see them all.</div>{{end}}
<div class="card"><h3 style="margin:0 0 4px;font-size:15px">Who carried your launch</h3><p class="sub" style="margin:0 0 8px">Every quote, most views first{{if .L.Rows}} · the top quote brought {{dec .L.Totals.TopSharePct}}% of all quote views{{end}}</p>
{{if .L.Rows}}<table><tr><th>#</th><th>Account</th><th class="hide-m">Quote</th><th class="n">Views</th><th class="n">Engagements</th><th class="n hide-m">Likes</th><th class="n hide-m">Reposts</th><th class="n hide-m">Saves</th></tr>
{{$top := (index .L.Rows 0).Views}}{{range $i, $r := .L.Rows}}<tr><td>{{inc $i}}</td><td class="who"><b><a href="{{$r.URL}}">@{{$r.Username}}</a></b><span>{{compact $r.Followers}} followers</span></td>
<td class="qt hide-m">{{short $r.Text 120}}</td><td class="n"><b>{{compact $r.Views}}</b><div class="bar"><i style="width:{{pctOf $r.Views $top}}%"></i></div></td><td class="n">{{compact $r.Engagements}}</td><td class="n hide-m">{{compact $r.Likes}}</td><td class="n hide-m">{{compact $r.Reposts}}</td><td class="n hide-m">{{compact $r.Bookmarks}}</td></tr>{{end}}</table>
{{else}}<p class="sub">No quotes of this post yet.</p>{{end}}</div>
{{end}}
<p class="sub noprint" style="text-align:center">Public numbers from X, counted by code. <form method="post" action="/l/{{.L.ID}}/delete" style="display:inline" onsubmit="return confirm('Delete this launch report?')"><button class="btn" style="font-size:12px;padding:3px 9px">Delete</button></form></p>
</div></body></html>`))
