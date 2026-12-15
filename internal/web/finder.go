package web

import (
	"amplifly/internal/plan"
	"context"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"amplifly/internal/credits"
	"amplifly/internal/finder"
	"amplifly/internal/model"
	"amplifly/internal/monid"
	"amplifly/internal/numfmt"
	"amplifly/internal/plans"
	"amplifly/internal/store"
)

func (s *Server) shortlistStore() (store.Shortlists, bool) {
	ss, ok := s.Store.(store.Shortlists)
	return ss, ok
}

var finderTmpl = template.Must(template.New("finder").Funcs(template.FuncMap{"compact": numfmt.Compact}).Parse(layoutTop + `
<section style="padding-top:10px">
{{with .Notice}}<div class="notice">{{.}}</div>{{end}}
<h2>Find creators</h2>
<p class="sub">Tell us your niche. We search X for people posting about it, read each one's recent posts and rank them by real views, engagement, how often they post and how well they fit, with warning signs and a fair price for a sponsored post.</p>
{{if not .On}}<div class="card" style="margin:16px 0"><p class="sub">Creator search isn't switched on yet. Email us if you need it.</p></div>
{{else if .Managed}}<div class="card" style="margin:16px 0"><p class="sub">This account is managed by an agency; creator searches are made from the agency account.</p></div>
{{else}}
<div class="card" style="margin:16px 0"><h3>New shortlist</h3>
<p class="sub">{{if .Free}}Your first shortlist is free.{{else}}Each shortlist takes {{.Cost}} credit. You have <b>{{.Balance}} credits</b>.{{end}} It takes about 2 minutes.</p>
<form method="post" action="/app/finder" onsubmit="var b=this.querySelector('button');b.disabled=true;b.innerHTML='<span class=&quot;spin&quot;></span> Starting the search…'">
<label for="fname">Name <span class="sub">(optional)</span></label><input id="fname" name="name" maxlength="80" placeholder="e.g. Ledgerly launch, AI devtools">
<label for="fkw">Keywords <span class="sub">(up to 5, one per line or comma-separated; short phrases work best)</span></label>
<textarea id="fkw" name="keywords" rows="3" required placeholder="ai coding agent&#10;cursor ide&#10;vibe coding"></textarea>
<div style="display:flex;gap:10px;flex-wrap:wrap">
<div style="flex:1;min-width:140px"><label for="fmin">Followers from</label><input id="fmin" name="min" inputmode="numeric" value="2000"></div>
<div style="flex:1;min-width:140px"><label for="fmax">to</label><input id="fmax" name="max" inputmode="numeric" value="250000"></div>
</div>
<label><input type="checkbox" name="en" value="1" checked style="width:auto"> English posts only</label>
<style>.spin{display:inline-block;width:14px;height:14px;border:2px solid rgba(255,255,255,.4);border-top-color:#fff;border-radius:50%;vertical-align:-2px;margin-right:6px;animation:fl-s .8s linear infinite}@keyframes fl-s{to{transform:rotate(360deg)}}</style>
<p><button class="btn"{{if not .CanRun}} disabled{{end}}>Find creators</button>{{if not .CanRun}} <a class="btn ghost small" href="/#credits">Buy credits</a>{{end}}</p></form></div>
{{end}}
<div class="card" style="margin:16px 0"><h3>Your shortlists</h3>
{{range .List}}<p><a href="/f/{{.ID}}"><b>{{if .Name}}{{.Name}}{{else}}Shortlist{{end}}</b></a> <span class="sub">{{.CreatedAt.Format "Jan 2"}} · {{if eq .Status "running"}}being made{{else if eq .Status "failed"}}failed{{else}}{{len .Creators}} creators{{end}}</span></p>
{{else}}<p class="sub">No shortlists yet.</p>{{end}}</div>
</section>` + layoutBottom))

func (s *Server) finderPage(w http.ResponseWriter, r *http.Request, u model.User) {
	view := struct {
		pageData
		On, Managed, Free, CanRun bool
		Balance, Cost             int
		List                      []*finder.Shortlist
	}{pageData: s.data(r), On: s.Finder != nil, Managed: u.OwnerID != "", Free: !u.FinderFreeUsed,
		Balance: s.creditBalance(u.ID), Cost: plans.CreditsFinder}
	view.CanRun = view.Free || view.Balance >= view.Cost
	if ss, ok := s.shortlistStore(); ok {
		view.List, _ = ss.ListShortlists(u.ID)
	}
	if r.URL.Query().Get("deleted") == "1" {
		view.Notice = "Shortlist deleted."
	}
	finderTmpl.Execute(w, view)
}

func newShortlistID() string {
	b := make([]byte, 12)
	rand.Read(b)
	return "f" + hex.EncodeToString(b)
}

func formInt(r *http.Request, name string, def, lo, hi int) int {
	v, err := strconv.Atoi(strings.ReplaceAll(strings.TrimSpace(r.FormValue(name)), ",", ""))
	if err != nil {
		return def
	}
	return min(max(v, lo), hi)
}

func (s *Server) createShortlist(w http.ResponseWriter, r *http.Request, u model.User) {
	ss, ok := s.shortlistStore()
	if !ok || s.Finder == nil || u.OwnerID != "" {
		http.Redirect(w, r, "/app/finder", http.StatusSeeOther)
		return
	}
	kws := finder.ParseKeywords(r.FormValue("keywords"))
	if len(kws) == 0 {
		s.message(w, r, http.StatusBadRequest, "Add a keyword", "Type at least one keyword or short phrase about your niche, like \"ai coding agent\". Go back and try again.")
		return
	}
	req := finder.Request{Keywords: kws, MinFollowers: formInt(r, "min", 2000, 0, 50_000_000), MaxFollowers: formInt(r, "max", 250000, 0, 50_000_000)}
	if req.MaxFollowers > 0 && req.MaxFollowers < req.MinFollowers {
		req.MinFollowers, req.MaxFollowers = req.MaxFollowers, req.MinFollowers
	}
	if r.FormValue("en") == "1" {
		req.Lang = "en"
	}
	now := time.Now()
	sl := &finder.Shortlist{ID: newShortlistID(), OwnerID: u.ID, Name: clip(r.FormValue("name"), 80), Request: req,
		Status: finder.StatusRunning, CreatedAt: now.UTC()}

	// Pay: the account's first shortlist is free, then credits.
	s.campaignMu.Lock()
	var used map[string]int
	err := error(nil)
	fresh, ok2, _ := s.Store.GetUser(u.ID)
	if ok2 && !fresh.FinderFreeUsed {
		fresh.FinderFreeUsed = true
		err = s.Store.UpsertUser(fresh)
	} else if cr, ok := s.Store.(store.Credits); ok {
		err = cr.UpdateCredits(u.ID, func(led *credits.Ledger) error {
			var e error
			used, e = led.Spend(plans.CreditsFinder, now)
			return e
		})
		sl.Credits = credits.Total(used)
	} else {
		err = fmt.Errorf("credits unavailable")
	}
	if err == nil {
		if err = ss.SaveShortlist(sl); err != nil {
			s.refundShortlist(u.ID, used, sl.Credits == 0)
		}
	}
	s.campaignMu.Unlock()
	if err != nil {
		s.message(w, r, http.StatusBadRequest, "Not enough credits",
			fmt.Sprintf("A shortlist takes %d credit and you have %d. Buy credits on the pricing page.", plans.CreditsFinder, s.creditBalance(u.ID)))
		return
	}

	src := s.Finder
	var counter *monid.Client
	if ms, ok := src.(finder.MonidSource); ok && ms.C != nil {
		counter = monid.New(ms.C.Key) // own client, so this run's cost is its own
		counter.Base, counter.HTTP = ms.C.Base, ms.C.HTTP
		src = finder.MonidSource{C: counter}
	}
	go func(sl *finder.Shortlist, used map[string]int) {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
		defer cancel()
		defer finderProgress.Delete(sl.ID)
		req := sl.Request
		req.Progress = func(p finder.Progress) { finderProgress.Store(sl.ID, p) }
		creators, seen, err := finder.Run(ctx, src, req, time.Now())
		sl.Seen, sl.DoneAt = seen, time.Now().UTC()
		if counter != nil {
			sl.CostUSD = counter.Spent()
		}
		if err != nil {
			sl.Status, sl.Error = finder.StatusFailed, err.Error()
			s.campaignMu.Lock()
			s.refundShortlist(sl.OwnerID, used, sl.Credits == 0)
			s.campaignMu.Unlock()
			s.Log.Warn("finder run failed", "id", sl.ID, "err", err)
		} else {
			sl.Status, sl.Creators = finder.StatusDone, creators
			s.Log.Info("finder run done", "id", sl.ID, "creators", len(creators), "seen", seen, "cost_usd", fmt.Sprintf("%.4f", sl.CostUSD))
		}
		if err := ss.SaveShortlist(sl); err != nil {
			s.Log.Error("save shortlist", "id", sl.ID, "err", err)
		}
	}(sl, used)
	http.Redirect(w, r, "/f/"+sl.ID, http.StatusSeeOther)
}

// refundShortlist gives back what a failed shortlist cost: its credits, or
// the free shortlist.
func (s *Server) refundShortlist(userID string, used map[string]int, wasFree bool) {
	now := time.Now()
	if wasFree {
		if u, ok, _ := s.Store.GetUser(userID); ok {
			u.FinderFreeUsed = false
			s.Store.UpsertUser(u)
		}
		return
	}
	if cr, ok := s.Store.(store.Credits); ok && len(used) > 0 {
		cr.UpdateCredits(userID, func(led *credits.Ledger) error { led.Refund(used, now); return nil })
	}
}

func (s *Server) ownShortlist(w http.ResponseWriter, r *http.Request, u model.User) (*finder.Shortlist, store.Shortlists, bool) {
	ss, ok := s.shortlistStore()
	if !ok {
		http.NotFound(w, r)
		return nil, nil, false
	}
	id := strings.TrimSuffix(r.PathValue("id"), ".csv")
	sl, ok, err := ss.GetShortlist(id)
	if err != nil || !ok || sl.OwnerID != u.ID {
		http.NotFound(w, r)
		return nil, nil, false
	}
	return sl, ss, true
}

func (s *Server) deleteShortlist(w http.ResponseWriter, r *http.Request, u model.User) {
	sl, ss, ok := s.ownShortlist(w, r, u)
	if !ok {
		return
	}
	if sl.Status == finder.StatusRunning && time.Since(sl.CreatedAt) < 10*time.Minute {
		s.message(w, r, http.StatusConflict, "Still being made", "Wait for the shortlist to finish, then delete it.")
		return
	}
	if err := ss.DeleteShortlist(sl.ID); err != nil {
		http.Error(w, "could not delete", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/app/finder?deleted=1", http.StatusSeeOther)
}

var shortlistTmpl = template.Must(template.New("shortlist").Funcs(template.FuncMap{
	"compact": numfmt.Compact,
	"join":    strings.Join,
	"int64":   func(i int) int64 { return int64(i) },
}).Parse(layoutTop + `
<section style="padding-top:10px">
<p class="sub"><a href="/app/finder">← Find creators</a></p>
<h2>{{if .S.Name}}{{.S.Name}}{{else}}Creator shortlist{{end}}</h2>
<p class="sub">Keywords: {{join .S.Request.Keywords ", "}} · followers {{compact (int64 .S.Request.MinFollowers)}}–{{compact (int64 .S.Request.MaxFollowers)}}{{if .S.Request.Lang}} · English{{end}}</p>
{{if eq .S.Status "running"}}` + finderLoading + `
{{else if eq .S.Status "failed"}}<div class="card" style="margin:16px 0"><p><b>This search didn't work.</b> {{.S.Error}}</p><p class="sub">Your credit was given back. Try broader keywords or a wider follower range.</p></div>
{{else}}
<p class="sub">We found {{.S.Seen}} accounts posting about this and ranked the best {{len .S.Creators}}. Views and engagement are from their latest original posts (not replies). Fair price = their typical views × ${{.CPMLow}}–{{.CPMHigh}} per 1,000 views; use it as a starting point to negotiate. <a href="/f/{{.S.ID}}.csv">Download CSV</a></p>
<form id="pickform" method="post" action="/f/{{.S.ID}}/plan" class="card" style="margin:12px 0;position:sticky;top:8px;z-index:5">
<b>Tick creators, then</b> <select name="plan" style="width:auto;display:inline-block;margin:0 6px"><option value="new">start a new campaign</option>{{range .Plans}}<option value="{{.ID}}">add to {{.Name}}</option>{{end}}</select>
<button class="btn small">Go</button></form>
{{range $i, $c := .S.Creators}}
<div class="card fc" style="margin:12px 0">
<label class="fpick"><input type="checkbox" name="pick" value="{{$c.Handle}}" form="pickform" style="width:auto"> Pick</label>
<div class="fhead">{{if $c.Avatar}}<img src="{{$c.Avatar}}" alt="" width="44" height="44">{{end}}
<div style="min-width:0;flex:1"><b>{{$c.Name}}</b> <a href="https://x.com/{{$c.Handle}}" rel="noopener" target="_blank">@{{$c.Handle}}</a>{{if $c.Verified}} <span class="sub">✓</span>{{end}}<br><span class="sub">{{compact $c.Followers}} followers</span></div>
<div class="fscore" title="Score out of 100">{{$c.Score}}</div></div>
{{if $c.Bio}}<p class="sub fbio">{{$c.Bio}}</p>{{end}}
<div class="fstats">
<div><b>{{compact $c.MedianViews}}</b><span>typical views</span></div>
<div><b>{{$c.EngRate}}%</b><span>engagement</span></div>
<div><b>{{$c.PerWeek}}</b><span>posts a week</span></div>
<div><b>{{$c.NichePosts}}</b><span>posts on your topic</span></div>
<div><b>${{$c.PriceLow}}–{{$c.PriceHigh}}</b><span>fair price</span></div>
</div>
{{if $c.Sponsored}}<p class="sub">{{$c.Sponsored}} recent sponsored post{{if gt $c.Sponsored 1}}s{{end}}, typical {{compact $c.SponsoredMedian}} views.</p>{{end}}
{{range $c.Flags}}<p class="fflag">⚠ {{.}}</p>{{end}}
{{if $c.BestPost}}<p class="sub"><a href="{{$c.BestPost}}" rel="noopener" target="_blank">Their best recent post</a> · {{compact $c.BestViews}} views</p>{{end}}
</div>
{{end}}
{{end}}
{{if ne .S.Status "running"}}<form method="post" action="/f/{{.S.ID}}/delete" style="margin:24px 0"><button class="btn ghost small">Delete shortlist</button></form>{{end}}
<style>.fhead{display:flex;gap:12px;align-items:center}.fhead img{border-radius:50%;flex:none}.fscore{font-size:26px;font-weight:800;min-width:48px;text-align:right}
.fbio{margin:8px 0 0;overflow-wrap:anywhere}.fstats{display:grid;grid-template-columns:repeat(5,minmax(0,1fr));gap:8px;margin:12px 0 4px}
.fstats div{background:#f6f7f9;border-radius:10px;padding:8px}.fstats b{display:block;font-size:16px}.fstats span{font-size:12px;color:#536471}
.fflag{color:#b54708;font-size:13.5px;margin:6px 0}.fc{overflow-wrap:anywhere;position:relative}.fpick{float:right;font-size:13px;font-weight:600;margin:0 0 6px 8px}
@media(max-width:600px){.fstats{grid-template-columns:repeat(2,minmax(0,1fr))}}</style>
</section>` + layoutBottom))

func (s *Server) viewShortlist(w http.ResponseWriter, r *http.Request, u model.User) {
	sl, _, ok := s.ownShortlist(w, r, u)
	if !ok {
		return
	}
	if strings.HasSuffix(r.PathValue("id"), ".csv") {
		s.shortlistCSV(w, sl)
		return
	}
	view := struct {
		pageData
		S               *finder.Shortlist
		CPMLow, CPMHigh int
		Plans           []*plan.Plan
	}{pageData: s.data(r), S: sl, CPMLow: int(finder.CPMLow), CPMHigh: int(finder.CPMHigh)}
	if ps, ok := s.planStore(); ok {
		view.Plans, _ = ps.ListPlans(u.ID)
	}
	if err := shortlistTmpl.Execute(w, view); err != nil {
		s.Log.Error("render shortlist", "id", sl.ID, "err", err)
	}
}

// finderProgress holds live progress of running shortlists (id -> finder.Progress).
var finderProgress sync.Map

// GET /f/{id}/progress: JSON for the loading page.
func (s *Server) shortlistProgress(w http.ResponseWriter, r *http.Request, u model.User) {
	sl, _, ok := s.ownShortlist(w, r, u)
	if !ok {
		return
	}
	out := struct {
		Status  string          `json:"status"`
		Elapsed int             `json:"elapsed"`
		P       finder.Progress `json:"p"`
	}{Status: sl.Status, Elapsed: int(time.Since(sl.CreatedAt).Seconds())}
	if v, ok := finderProgress.Load(sl.ID); ok {
		out.P = v.(finder.Progress)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(out)
}

func (s *Server) shortlistCSV(w http.ResponseWriter, sl *finder.Shortlist) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="creators-`+sl.ID+`.csv"`)
	cw := csv.NewWriter(w)
	cw.Write([]string{"handle", "name", "x_url", "followers", "typical_views", "engagement_pct", "reach_pct", "posts_per_week", "posts_on_topic", "score", "fair_price_low_usd", "fair_price_high_usd", "sponsored_posts", "warnings"})
	for _, c := range sl.Creators {
		cw.Write([]string{safeCell(c.Handle), safeCell(c.Name), "https://x.com/" + c.Handle, fmt.Sprint(c.Followers), fmt.Sprint(c.MedianViews),
			fmt.Sprint(c.EngRate), fmt.Sprint(c.ReachPct), fmt.Sprint(c.PerWeek), fmt.Sprint(c.NichePosts), fmt.Sprint(c.Score),
			fmt.Sprint(c.PriceLow), fmt.Sprint(c.PriceHigh), fmt.Sprint(c.Sponsored), safeCell(strings.Join(c.Flags, "; "))})
	}
	cw.Flush()
}

// safeCell stops spreadsheet formula injection from names people chose.
func safeCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}
