package web

import (
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"amplifly/internal/campaign"
	"amplifly/internal/finder"
	"amplifly/internal/model"
	"amplifly/internal/numfmt"
	"amplifly/internal/plan"
	"amplifly/internal/store"
)

func (s *Server) planStore() (store.Plans, bool) {
	ps, ok := s.Store.(store.Plans)
	return ps, ok
}

func (s *Server) savePlan(p *plan.Plan) error {
	ps, ok := s.planStore()
	if !ok {
		return errNoStore
	}
	p.UpdatedAt = time.Now().UTC()
	if err := ps.SavePlan(p); err != nil {
		return err
	}
	if tl, ok := s.Store.(store.TrackLinks); ok {
		for _, c := range p.Creators {
			if got, ok := tl.TrackPlan(c.Code); !ok || got != p.ID {
				if err := tl.SetTrack(c.Code, p.ID); err != nil {
					return err
				}
			}
			if c.DraftToken != "" {
				if got, ok := tl.TrackPlan(draftKey(c.DraftToken)); !ok || got != p.ID {
					if err := tl.SetTrack(draftKey(c.DraftToken), p.ID); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

type storeErr string

func (e storeErr) Error() string { return string(e) }

const errNoStore = storeErr("storage unavailable")

var plansTmpl = template.Must(template.New("plans").Parse(layoutTop + `
<section style="padding-top:10px">
{{with .Notice}}<div class="notice">{{.}}</div>{{end}}
<p class="sub"><a href="/app">← Dashboard</a></p>
<h2>Campaigns</h2>
<p class="sub">Plan a launch with creators on X: the brief, who you're talking to, what you agreed, a tracking link for each creator and their post once it's live. Then measure it.</p>
{{if .Managed}}<div class="card" style="margin:16px 0"><p class="sub">This account is managed by an agency; campaigns are run from the agency account.</p></div>{{else}}
<div class="card" style="margin:16px 0"><h3>New campaign</h3>
<p class="sub">Free. Start from scratch, or pick creators from a <a href="/app/finder">creator shortlist</a>.</p>
<form method="post" action="/app/plans">
<label for="pname">Campaign name</label><input id="pname" name="name" required maxlength="80" placeholder="e.g. Ledgerly launch">
<label for="pprod">What you're promoting</label><input id="pprod" name="product" maxlength="120" placeholder="e.g. Ledgerly, AI bookkeeping for founders">
<label for="plink">Link people should visit</label><input id="plink" name="link" maxlength="500" placeholder="https://ledgerly.com">
<div style="display:flex;gap:10px;flex-wrap:wrap">
<div style="flex:1;min-width:140px"><label for="pdate">Launch date</label><input id="pdate" name="launch_date" type="date"></div>
<div style="flex:1;min-width:140px"><label for="pbud">Creator budget (USD)</label><input id="pbud" name="budget" inputmode="decimal" placeholder="2000"></div>
</div>
<p><button class="btn">Create campaign</button></p></form></div>{{end}}
<div class="card" style="margin:16px 0"><h3>Your campaigns</h3>
{{range .List}}<p><a href="/p/{{.ID}}"><b>{{.Name}}</b></a> <span class="sub">{{len .Creators}} creators{{with .LaunchDate}} · launches {{.}}{{end}}</span>{{with .DraftsWaiting}} <span class="pill" style="background:#ffe7c2;font-size:12px;font-weight:700;padding:2px 9px;border-radius:999px">{{.}} draft{{if gt . 1}}s{{end}} to review</span>{{end}}</p>
{{else}}<p class="sub">No campaigns yet.</p>{{end}}</div>
</section>` + layoutBottom))

func (s *Server) plansPage(w http.ResponseWriter, r *http.Request, u model.User) {
	view := struct {
		pageData
		Managed bool
		List    []*plan.Plan
	}{pageData: s.data(r), Managed: u.OwnerID != ""}
	if ps, ok := s.planStore(); ok {
		view.List, _ = ps.ListPlans(u.ID)
	}
	if r.URL.Query().Get("deleted") == "1" {
		view.Notice = "Campaign deleted."
	}
	plansTmpl.Execute(w, view)
}

func parseMoney(v string) float64 {
	v = strings.NewReplacer("$", "", ",", "", " ", "").Replace(strings.TrimSpace(v))
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 || f > 10_000_000 {
		return 0
	}
	return float64(int(f*100+0.5)) / 100
}

func (s *Server) applyBrief(p *plan.Plan, r *http.Request) string {
	if n := clip(r.FormValue("name"), 80); n != "" {
		p.Name = n
	}
	p.Product = clip(r.FormValue("product"), 120)
	p.Goal = clip(r.FormValue("goal"), 200)
	p.Brief = clip(r.FormValue("brief"), 3000)
	p.LaunchDate = plan.CleanDate(r.FormValue("launch_date"))
	p.Budget = parseMoney(r.FormValue("budget"))
	link, err := plan.CleanLink(r.FormValue("link"))
	if err != nil {
		return err.Error()
	}
	p.Link = link
	return ""
}

func (s *Server) createPlan(w http.ResponseWriter, r *http.Request, u model.User) {
	if u.OwnerID != "" {
		http.Redirect(w, r, "/app/plans", http.StatusSeeOther)
		return
	}
	p := &plan.Plan{ID: plan.NewID(), OwnerID: u.ID, CreatedAt: time.Now().UTC()}
	if msg := s.applyBrief(p, r); msg != "" {
		s.message(w, r, http.StatusBadRequest, "Check the link", msg+". Go back and fix it.")
		return
	}
	if p.Name == "" {
		p.Name = "Campaign"
	}
	if err := s.savePlan(p); err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/p/"+p.ID, http.StatusSeeOther)
}

// fromShortlist starts a campaign (or adds to one) with the creators picked
// on a shortlist page.
func (s *Server) fromShortlist(w http.ResponseWriter, r *http.Request, u model.User) {
	sl, _, ok := s.ownShortlist(w, r, u)
	if !ok {
		return
	}
	r.ParseForm()
	picked := map[string]bool{}
	for _, h := range r.Form["pick"] {
		picked[strings.ToLower(h)] = true
	}
	if len(picked) == 0 {
		s.message(w, r, http.StatusBadRequest, "Pick creators", "Tick at least one creator to add to a campaign. Go back and try again.")
		return
	}
	s.campaignMu.Lock()
	defer s.campaignMu.Unlock()
	var p *plan.Plan
	if id := r.FormValue("plan"); id != "" && id != "new" {
		if ps, ok := s.planStore(); ok {
			if got, ok, _ := ps.GetPlan(id); ok && got.OwnerID == u.ID {
				p = got
			}
		}
	}
	if p == nil {
		name := sl.Name
		if name == "" {
			name = "Campaign: " + strings.Join(sl.Request.Keywords, ", ")
		}
		p = &plan.Plan{ID: plan.NewID(), OwnerID: u.ID, Name: clip(name, 80), CreatedAt: time.Now().UTC()}
	}
	added := 0
	for _, c := range sl.Creators {
		if !picked[strings.ToLower(c.Handle)] {
			continue
		}
		if err := p.Add(fromFinder(c)); err != nil {
			s.message(w, r, http.StatusBadRequest, "Too many creators", err.Error()+".")
			return
		}
		added++
	}
	if err := s.savePlan(p); err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/p/"+p.ID+"?added="+strconv.Itoa(added), http.StatusSeeOther)
}

func fromFinder(c finder.Creator) plan.Creator {
	return plan.Creator{Handle: c.Handle, Name: c.Name, Avatar: c.Avatar, Followers: c.Followers, MedianViews: c.MedianViews,
		Score: c.Score, PriceLow: c.PriceLow, PriceHigh: c.PriceHigh, Flags: c.Flags, Bio: c.Bio}
}

func (s *Server) ownPlan(w http.ResponseWriter, r *http.Request, u model.User) (*plan.Plan, bool) {
	ps, ok := s.planStore()
	if !ok {
		http.NotFound(w, r)
		return nil, false
	}
	p, ok, err := ps.GetPlan(r.PathValue("id"))
	if err != nil || !ok || p.OwnerID != u.ID {
		http.NotFound(w, r)
		return nil, false
	}
	return p, true
}

var planTmpl = template.Must(template.New("plan").Funcs(template.FuncMap{
	"compact": numfmt.Compact,
	"money":   func(f float64) string { return "$" + numfmt.Int(int64(f+0.5)) },
	"neg":     func(f float64) float64 { return -f },
	"cpm": func(fee float64, views int64) float64 {
		if views <= 0 {
			return 0
		}
		return fee / float64(views) * 1000
	},
}).Parse(layoutTop + `
<section style="padding-top:10px">
{{with .Notice}}<div class="notice">{{.}}</div>{{end}}
<p class="sub"><a href="/app/plans">← Campaigns</a></p>
<h2>{{.P.Name}}</h2>
<p class="sub">{{with .P.Product}}{{.}}{{end}}{{with .P.LaunchDate}} · launches {{.}}{{end}}</p>

<div class="pstats">
<div><b>{{.T.Creators}}</b><span>creators</span></div>
<div><b>{{.T.Agreed}}</b><span>agreed</span></div>
<div><b>{{money .T.Committed}}</b><span>committed{{if .P.Budget}} of {{money .P.Budget}}{{end}}</span></div>
<div><b>{{compact .T.ExpectedViews}}</b><span>expected views</span></div>
<div><b>{{if .T.CPM}}${{printf "%.2f" .T.CPM}}{{else}}–{{end}}</b><span>per 1,000 views</span></div>
<div><b>{{.T.Clicks}}</b><span>link clicks</span></div>
</div>
{{if .T.LivePosts}}<div class="pstats live">
<div><b>{{.T.LivePosts}}</b><span>posts live</span></div>
<div><b>{{compact .T.LiveViews}}</b><span>real views so far</span></div>
<div><b>{{if .T.LiveCPM}}${{printf "%.2f" .T.LiveCPM}}{{else}}–{{end}}</b><span>real cost per 1,000 views</span></div>
<div><b>{{.T.Undisclosed}}</b><span>without #ad</span></div>
</div>{{end}}
{{if .CanCheck}}<form method="post" action="/p/{{.P.ID}}/check" style="margin:6px 0 0"><button class="btn small">Check posts now</button> <span class="sub">{{with .Checked}}Last checked {{.}}.{{else}}Pulls live views and likes for every posted creator, and checks each post says it's an ad.{{end}}</span></form>{{end}}
{{if .T.Undisclosed}}<p class="fflag">⚠ {{.T.Undisclosed}} sponsored post{{if gt .T.Undisclosed 1}}s don't{{else}} doesn't{{end}} say it's paid (#ad, "sponsored" or X's paid-partnership label). Ask the creator to add it: undisclosed ads break X's rules and FTC/ASA guidelines. X's own label isn't visible to us, so check the post if they used it.</p>{{end}}
{{if .T.OverBudget}}<p class="fflag">⚠ Agreed fees are {{money (neg .T.Left)}} over budget.</p>{{end}}

<div class="card" style="margin:16px 0"><h3>Creators</h3>
{{if not .P.Creators}}<p class="sub">No creators yet. <a href="/app/finder">Find creators</a> and add them here, or add a handle below.</p>{{end}}
{{range $i, $c := .P.Creators}}
<details class="pc"{{if eq $.Open $c.Handle}} open{{end}}><summary>
<span class="pcname">{{if $c.Avatar}}<img src="{{$c.Avatar}}" alt="" width="32" height="32">{{end}}<b>@{{$c.Handle}}</b></span>
<span class="pill s-{{$c.Status}}">{{$c.Status}}</span>{{if eq $c.DraftStatus "submitted"}}<span class="pill d-submitted">draft to review</span>{{end}}
<span class="sub">{{with $c.Live}}{{if .Missing}}post not found{{else}}<b>{{compact .Views}} views</b>{{if $c.VsUsual}} ({{printf "%.1f" $c.VsUsual}}× usual){{end}}{{if not .Disclosed}} · ⚠ no #ad{{end}}{{end}} · {{else}}{{end}}{{if $c.MedianViews}}{{compact $c.MedianViews}} typical views{{end}}{{if $c.Fee}} · {{money $c.Fee}}{{else if $c.PriceHigh}} · fair ${{$c.PriceLow}}–{{$c.PriceHigh}}{{end}}{{if $c.Clicks}} · {{$c.Clicks}} clicks{{end}}</span>
</summary>
{{range $c.Flags}}<p class="fflag">⚠ {{.}}</p>{{end}}
{{with $c.Angle}}<p class="sub"><b>Post angle for them:</b> {{.}}</p>{{end}}
{{with $c.Live}}{{if not .Missing}}<p class="sub">Their post: {{compact .Views}} views · {{.Likes}} likes · {{.Replies}} replies · {{.Reposts}} reposts{{if .Quotes}} · {{.Quotes}} quotes{{end}}{{if $c.Fee}}{{if .Views}} · ${{printf "%.2f" (cpm $c.Fee .Views)}} per 1,000 views{{end}}{{end}}. <a href="{{$c.PostURL}}" rel="noopener" target="_blank">Open post</a></p>{{else}}<p class="fflag">⚠ We couldn't find their post. It may be deleted or the account is private.</p>{{end}}{{end}}
<form method="post" action="/p/{{$.P.ID}}/c/{{$c.Handle}}">
<div style="display:flex;gap:10px;flex-wrap:wrap">
<div style="flex:1;min-width:130px"><label>Status</label><select name="status">{{range $.Statuses}}<option value="{{.Key}}"{{if eq .Key $c.Status}} selected{{end}}>{{.Label}}</option>{{end}}</select></div>
<div style="flex:1;min-width:130px"><label>Agreed fee (USD)</label><input name="fee" inputmode="decimal" value="{{if $c.Fee}}{{$c.Fee}}{{end}}" placeholder="{{if $c.PriceHigh}}{{$c.PriceLow}}–{{$c.PriceHigh}}{{end}}"></div>
</div>
<label>Their post, once live</label><input name="post_url" maxlength="300" value="{{$c.PostURL}}" placeholder="https://x.com/{{$c.Handle}}/status/…">
<label>Notes</label><input name="note" maxlength="300" value="{{$c.Note}}">
<p><button class="btn small">Save</button></p></form>
{{if and $.P.Link (not $.CanTrack)}}<p class="sub">Tracking links switch on after your first purchase (any credit pack or plan).</p>{{else if $.P.Link}}<p class="sub">Tracking link for @{{$c.Handle}}: <code>{{$.Base}}/go/{{$c.Code}}</code> <button type="button" class="btn ghost small" data-copy="{{$.Base}}/go/{{$c.Code}}">Copy</button><br>Sends people to your link with utm_content={{$c.Handle}}, so your analytics show who brought each visit.</p>{{else}}<p class="sub">Add "Link people should visit" in the brief to get a tracking link per creator.</p>{{end}}
<div class="draftbox">
{{if $c.DraftStatus}}<p><b>Their draft</b> <span class="pill d-{{$c.DraftStatus}}">{{if eq $c.DraftStatus "submitted"}}waiting for you{{else if eq $c.DraftStatus "approved"}}approved{{else}}changes asked{{end}}</span></p>
<blockquote class="draft">{{$c.Draft}}</blockquote>
<form method="post" action="/p/{{$.P.ID}}/c/{{$c.Handle}}/review"><label>Feedback for @{{$c.Handle}} (optional)</label><input name="note" maxlength="500" value="{{$c.DraftNote}}">
<p><button class="btn small" name="decision" value="approved">Approve</button> <button class="btn ghost small" name="decision" value="changes">Ask for changes</button></p></form>
{{end}}
{{if $c.DraftToken}}<p class="sub">Draft link for @{{$c.Handle}}: <code>{{$.Base}}/d/{{$c.DraftToken}}</code> <button type="button" class="btn ghost small" data-copy="{{$.Base}}/d/{{$c.DraftToken}}">Copy</button><br>They see your brief and their tracking link, send their post draft, and see your feedback. No sign-up.</p>
{{else if $.CanTrack}}<form method="post" action="/p/{{$.P.ID}}/c/{{$c.Handle}}/draftlink"><p class="sub">Want to approve their post before it goes live? <button class="btn ghost small">Make a draft link</button></p></form>
{{else}}<p class="sub">Draft approval links switch on after your first purchase.</p>{{end}}
</div>
<p class="sub">Outreach message (edit, then send it yourself on X):</p>
<textarea rows="5" readonly class="dm">{{index $.DMs $i}}</textarea>
<p><button type="button" class="btn ghost small" data-copyfrom="dm{{$i}}">Copy message</button> <a class="btn ghost small" href="https://x.com/{{$c.Handle}}" rel="noopener" target="_blank">Open @{{$c.Handle}}</a></p>
<form method="post" action="/p/{{$.P.ID}}/c/{{$c.Handle}}/remove"><button class="btn ghost small">Remove from campaign</button></form>
</details>
{{end}}
<form method="post" action="/p/{{.P.ID}}/add" style="margin-top:12px;display:flex;gap:8px"><input name="handle" maxlength="16" placeholder="@handle" style="flex:1"><button class="btn small">Add creator</button></form>
</div>

<div class="card" style="margin:16px 0"><h3>Measure it</h3>
<p class="sub">{{if .T.Posted}}{{.T.Posted}} creator{{if gt .T.Posted 1}}s have{{else}} has{{end}} posted. Measure their posts' real views, replies and quotes against each creator's usual reach, and see who to book again. Run it within 7 days of posting.{{else}}Once creators post, paste their links above and mark them Posted. Then measure the results here.{{end}}</p>
{{if .HasLinks}}<p><a class="btn" href="/app/campaigns?plan={{.P.ID}}">Make the campaign report</a></p>{{end}}
</div>

<details class="card" style="margin:16px 0"{{if .OpenBrief}} open{{end}}><summary><b>Brief</b> <span class="sub">(edit)</span></summary>
{{if .CanAI}}<form method="post" action="/p/{{.P.ID}}/ai" style="margin:8px 0"><button class="btn ghost small">{{if .P.Brief}}Rewrite brief and creator angles with AI{{else}}Write brief and creator angles with AI{{end}}</button> <span class="sub">Uses only what you wrote above. It replaces the key messages below; edit anything after.</span></form>{{end}}
<form method="post" action="/p/{{.P.ID}}/brief">
<label>Campaign name</label><input name="name" required maxlength="80" value="{{.P.Name}}">
<label>What you're promoting</label><input name="product" maxlength="120" value="{{.P.Product}}">
<label>Link people should visit</label><input name="link" maxlength="500" value="{{.P.Link}}" placeholder="https://yourproduct.com">
<label>Goal</label><input name="goal" maxlength="200" value="{{.P.Goal}}" placeholder="e.g. 500 sign-ups in launch week">
<label>Key messages, do's and don'ts</label><textarea name="brief" rows="5" maxlength="3000">{{.P.Brief}}</textarea>
<div style="display:flex;gap:10px;flex-wrap:wrap">
<div style="flex:1;min-width:140px"><label>Launch date</label><input name="launch_date" type="date" value="{{.P.LaunchDate}}"></div>
<div style="flex:1;min-width:140px"><label>Creator budget (USD)</label><input name="budget" inputmode="decimal" value="{{if .P.Budget}}{{.P.Budget}}{{end}}"></div>
</div>
<p><button class="btn small">Save brief</button></p></form></details>

<form method="post" action="/p/{{.P.ID}}/delete" style="margin:24px 0" onsubmit="return confirm('Delete this campaign? Its tracking links stop working.')"><button class="btn ghost small">Delete campaign</button></form>
<style>.pstats{display:grid;grid-template-columns:repeat(6,minmax(0,1fr));gap:8px;margin:14px 0}.pstats div{background:#fff;border:1.5px solid var(--line);border-radius:12px;padding:10px}
.pstats.live{grid-template-columns:repeat(4,minmax(0,1fr))}.pstats.live div{background:#f2fbf5}
.pstats b{display:block;font-size:18px}.pstats span{font-size:12px;color:#536471}
.pc{border-top:1px solid var(--line);padding:10px 0}.pc summary{cursor:pointer;display:flex;gap:10px;align-items:center;flex-wrap:wrap;list-style:none}.pc summary::-webkit-details-marker{display:none}
.pcname{display:flex;gap:8px;align-items:center}.pcname img{border-radius:50%}
.pill{font-size:12px;font-weight:700;padding:2px 9px;border-radius:999px;background:#eef1f4}.s-contacted{background:#fff4d6}.s-agreed{background:#e3efff}.s-posted{background:#e6f6ec}.s-paid{background:#d9f2e3}.s-dropped{background:#f4e4e4;text-decoration:line-through}
.d-submitted{background:#ffe7c2}.d-approved{background:#d9f2e3}.d-changes{background:#f8dede}
.draftbox{border:1.5px dashed var(--line);border-radius:12px;padding:10px 12px;margin:10px 0}.draft{white-space:pre-wrap;margin:6px 0;padding:10px;background:#f7f9f9;border-radius:10px;font-size:14px}
.fflag{color:#b54708;font-size:13.5px;margin:6px 0}.dm{width:100%;font:inherit;font-size:13.5px}code{background:#f3f4f6;padding:2px 6px;border-radius:6px;overflow-wrap:anywhere}
@media(max-width:700px){.pstats{grid-template-columns:repeat(3,minmax(0,1fr))}.pstats.live{grid-template-columns:repeat(2,minmax(0,1fr))}}</style>
<script>
document.querySelectorAll('textarea.dm').forEach(function(t,i){t.id='dm'+i});
document.addEventListener('click',function(e){var b=e.target.closest('[data-copy],[data-copyfrom]');if(!b)return;
var v=b.dataset.copy||document.getElementById(b.dataset.copyfrom).value;navigator.clipboard.writeText(v).then(function(){var o=b.textContent;b.textContent='Copied';setTimeout(function(){b.textContent=o},1500)})});
</script>
</section>` + layoutBottom))

func (s *Server) viewPlan(w http.ResponseWriter, r *http.Request, u model.User) {
	p, ok := s.ownPlan(w, r, u)
	if !ok {
		return
	}
	view := struct {
		pageData
		P        *plan.Plan
		T        plan.Totals
		Statuses any
		DMs      []string
		Base     string
		Open     string
		HasLinks bool
		CanTrack bool
		CanCheck  bool
		Checked   string
		CanAI     bool
		OpenBrief bool
	}{pageData: s.data(r), P: p, CanTrack: s.canTrack(u.ID), T: p.Totals(), Statuses: plan.Statuses, Base: strings.TrimRight(s.Cfg.BaseURL, "/"),
		Open: r.URL.Query().Get("open"), HasLinks: p.PostLinks() != ""}
	for _, c := range p.Creators {
		view.DMs = append(view.DMs, p.OutreachDM(c))
	}
	if _, ok := s.Finder.(finder.PostLookup); ok && len(postIDs(p)) > 0 && u.OwnerID == "" {
		view.CanCheck = true
	}
	if !p.CheckedAt.IsZero() {
		view.Checked = humanAgo(time.Since(p.CheckedAt))
	}
	view.CanAI = s.Briefs != nil && u.OwnerID == ""
	switch r.URL.Query().Get("ai") {
	case "1":
		view.Notice, view.OpenBrief = "Brief written. Check it, edit anything, and save.", true
	case "wait":
		view.Notice = "You've used AI briefs a lot this hour. Try again later."
	case "empty":
		view.Notice, view.OpenBrief = "Add what you're promoting (and any notes) to the brief first, then try again.", true
	case "fail":
		view.Notice = "Couldn't write the brief right now. Try again in a minute."
	}
	switch r.URL.Query().Get("checked") {
	case "1":
		view.Notice = "Posts checked."
	case "wait":
		view.Notice = "Checked a few minutes ago. Try again in a little while."
	case "fail":
		view.Notice = "Couldn't check posts right now. Try again in a few minutes."
	}
	if n := r.URL.Query().Get("added"); n != "" {
		view.Notice = "Added " + n + " creators. Open one to copy their outreach message and tracking link."
	}
	if err := planTmpl.Execute(w, view); err != nil {
		s.Log.Error("render plan", "id", p.ID, "err", err)
	}
}

func (s *Server) updateBrief(w http.ResponseWriter, r *http.Request, u model.User) {
	s.campaignMu.Lock()
	defer s.campaignMu.Unlock()
	p, ok := s.ownPlan(w, r, u)
	if !ok {
		return
	}
	if msg := s.applyBrief(p, r); msg != "" {
		s.message(w, r, http.StatusBadRequest, "Check the link", msg+". Go back and fix it.")
		return
	}
	if err := s.savePlan(p); err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/p/"+p.ID, http.StatusSeeOther)
}

func (s *Server) addPlanCreator(w http.ResponseWriter, r *http.Request, u model.User) {
	s.campaignMu.Lock()
	defer s.campaignMu.Unlock()
	p, ok := s.ownPlan(w, r, u)
	if !ok {
		return
	}
	h := strings.TrimPrefix(strings.TrimSpace(r.FormValue("handle")), "@")
	if err := p.Add(plan.Creator{Handle: h}); err != nil {
		s.message(w, r, http.StatusBadRequest, "Couldn't add that creator", err.Error()+".")
		return
	}
	if err := s.savePlan(p); err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/p/"+p.ID+"?open="+url.QueryEscape(h), http.StatusSeeOther)
}

func (s *Server) updatePlanCreator(w http.ResponseWriter, r *http.Request, u model.User) {
	s.campaignMu.Lock()
	defer s.campaignMu.Unlock()
	p, ok := s.ownPlan(w, r, u)
	if !ok {
		return
	}
	i, ok := p.Find(r.PathValue("handle"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	c := &p.Creators[i]
	if st := r.FormValue("status"); plan.ValidStatus(st) {
		c.Status = st
	}
	c.Fee = parseMoney(r.FormValue("fee"))
	c.Note = clip(r.FormValue("note"), 300)
	if link := strings.TrimSpace(r.FormValue("post_url")); link == "" {
		c.PostURL = ""
	} else if entries, _ := campaign.ParseLinks(link); len(entries) == 1 {
		c.PostURL = "https://x.com/" + c.Handle + "/status/" + entries[0].PostID
		if c.Status == plan.Shortlisted || c.Status == plan.Contacted || c.Status == plan.Agreed {
			c.Status = plan.Posted
		}
	} else {
		s.message(w, r, http.StatusBadRequest, "Check the post link", "Paste the link to their post on X, like https://x.com/name/status/123… Go back and fix it.")
		return
	}
	if err := s.savePlan(p); err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/p/"+p.ID+"?open="+url.QueryEscape(c.Handle), http.StatusSeeOther)
}

func (s *Server) removePlanCreator(w http.ResponseWriter, r *http.Request, u model.User) {
	s.campaignMu.Lock()
	defer s.campaignMu.Unlock()
	p, ok := s.ownPlan(w, r, u)
	if !ok {
		return
	}
	i, ok := p.Find(r.PathValue("handle"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	codes := []string{p.Creators[i].Code}
	if t := p.Creators[i].DraftToken; t != "" {
		codes = append(codes, draftKey(t))
	}
	p.Creators = append(p.Creators[:i], p.Creators[i+1:]...)
	if err := s.savePlan(p); err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	if tl, ok := s.Store.(store.TrackLinks); ok {
		tl.DropTracks(codes)
	}
	http.Redirect(w, r, "/p/"+p.ID, http.StatusSeeOther)
}

func (s *Server) deletePlan(w http.ResponseWriter, r *http.Request, u model.User) {
	s.campaignMu.Lock()
	defer s.campaignMu.Unlock()
	p, ok := s.ownPlan(w, r, u)
	if !ok {
		return
	}
	ps, _ := s.planStore()
	var codes []string
	for _, c := range p.Creators {
		codes = append(codes, c.Code)
		if c.DraftToken != "" {
			codes = append(codes, draftKey(c.DraftToken))
		}
	}
	if tl, ok := s.Store.(store.TrackLinks); ok {
		tl.DropTracks(codes)
	}
	if err := ps.DeletePlan(p.ID); err != nil {
		http.Error(w, "could not delete", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/app/plans?deleted=1", http.StatusSeeOther)
}

// GET /go/{code}: a creator's tracking link. Counts the click (not bots or
// link previews) and sends the visitor to the brand's link with UTM tags.
func (s *Server) trackClick(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	tl, ok1 := s.Store.(store.TrackLinks)
	ps, ok2 := s.planStore()
	if !ok1 || !ok2 || len(code) > 12 {
		http.NotFound(w, r)
		return
	}
	id, ok := tl.TrackPlan(code)
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.campaignMu.Lock()
	defer s.campaignMu.Unlock()
	p, ok, err := ps.GetPlan(id)
	if err != nil || !ok || p.Link == "" || !s.canTrack(p.OwnerID) {
		http.NotFound(w, r)
		return
	}
	for i := range p.Creators {
		c := &p.Creators[i]
		if c.Code != code {
			continue
		}
		dest := p.Destination(*c)
		if !isBot(r.UserAgent()) && r.Method == http.MethodGet {
			c.Clicks++
			c.LastClick = time.Now().UTC()
			if err := ps.SavePlan(p); err != nil {
				s.Log.Error("count click", "plan", p.ID, "err", err)
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer-when-downgrade")
		http.Redirect(w, r, dest, http.StatusFound)
		return
	}
	http.NotFound(w, r)
}

func isBot(ua string) bool {
	ua = strings.ToLower(ua)
	if ua == "" {
		return true
	}
	for _, b := range []string{"bot", "crawler", "spider", "preview", "facebookexternalhit", "slackbot", "discord", "whatsapp", "telegram", "curl", "wget", "python", "go-http"} {
		if strings.Contains(ua, b) {
			return true
		}
	}
	return false
}

// canTrack: tracking links work only for accounts that have paid us at least
// once (a plan or credits), so the redirect can't be used to hide spam links.
func (s *Server) canTrack(ownerID string) bool {
	u, ok, err := s.Store.GetUser(ownerID)
	if err != nil || !ok {
		return false
	}
	if u.DodoSubscriptionID != "" || u.DodoCustomerID != "" || u.Plan == "agency" {
		return true
	}
	if cr, ok := s.Store.(store.Credits); ok {
		if led, err := cr.GetCredits(ownerID); err == nil && len(led.Grants) > 0 {
			return true
		}
	}
	return false
}
