package web

import (
	"html/template"
	"net/http"
	"time"

	"amplifly/internal/model"
	"amplifly/internal/plans"
	"amplifly/internal/store"
)

type linkedView struct {
	User    model.User
	Reports []store.ReportMeta
}

// Shared look for all site pages (the report page has its own template).
const baseCSS = `
:root{--text:#0f1419;--sub:#536471;--line:#eff3f4;--accent:#1d9bf0;--bg:#f7f9f9;--good:#00a36c;--bad:#e0245e}
*{box-sizing:border-box}body{margin:0;font:16px/1.55 -apple-system,"Segoe UI",Roboto,Helvetica,Arial,sans-serif;color:var(--text);background:var(--bg)}
a{color:var(--accent);text-decoration:none}.w{max-width:960px;margin:0 auto;padding:0 20px}
nav{display:flex;justify-content:space-between;align-items:center;padding:18px 0}
.logo{font-weight:800;letter-spacing:-.02em;font-size:18px;color:var(--text)}
.btn{display:inline-block;white-space:nowrap;background:var(--text);color:#fff;padding:11px 20px;border-radius:999px;font-weight:650;border:0;cursor:pointer;font:inherit;font-weight:650}
.btn.ghost{background:#fff;color:var(--text);border:1px solid #cfd9de}.btn.small{padding:7px 14px;font-size:14px}
.card{background:#fff;border:1px solid var(--line);border-radius:18px;padding:22px}
.sub{color:var(--sub)}h1{font-size:48px;line-height:1.05;letter-spacing:-.035em;margin:24px 0 14px}
h2{font-size:30px;letter-spacing:-.02em;margin:0 0 10px}h3{margin:0 0 6px;font-size:18px}
section{padding:44px 0}.grid{display:grid;gap:16px}.g3{grid-template-columns:repeat(3,1fr)}.g4{grid-template-columns:repeat(4,1fr)}
@media(max-width:820px){.g3,.g4{grid-template-columns:1fr}h1{font-size:36px}}
.price{font-size:36px;font-weight:800;letter-spacing:-.03em}.price small{font-size:15px;color:var(--sub);font-weight:500}
ul.ticks{list-style:none;padding:0;margin:14px 0}ul.ticks li{padding:4px 0 4px 24px;position:relative;font-size:15px}
ul.ticks li:before{content:"✓";position:absolute;left:0;color:var(--good);font-weight:700}
ul.ticks li.no{color:var(--sub)}ul.ticks li.no:before{content:"–";color:var(--sub)}
.pop{border:2px solid var(--text)}.tag{display:inline-block;font-size:12px;font-weight:700;background:var(--text);color:#fff;border-radius:999px;padding:2px 10px;margin-bottom:8px}
footer{padding:30px 0 50px;color:var(--sub);font-size:14px;border-top:1px solid var(--line);margin-top:30px}
footer a{color:var(--sub);margin-right:16px}.legal{max-width:760px}.legal h2{font-size:22px;margin-top:28px}.legal p,.legal li{color:#2b3238}
.notice{background:#fff4e5;border:1px solid #ffd8a8;color:#7a4a00;padding:12px 16px;border-radius:12px;margin:14px 0}
input,select{width:100%;padding:10px 12px;border:1px solid #cfd9de;border-radius:10px;font:inherit}label{display:block;font-size:13px;color:var(--sub);margin:12px 0 4px}
`

type planCard struct {
	Key, Name     string
	Monthly, Year int
	L             plans.Limits
	Popular       bool
}

func planCards() []planCard {
	var out []planCard
	for _, k := range plans.Order {
		p := plans.PriceUSD[k]
		out = append(out, planCard{Key: k, Name: plans.Get(k).Name, Monthly: p[0], Year: p[1], L: plans.Get(k), Popular: k == "creator"})
	}
	return out
}

func agencyCard() planCard {
	p := plans.PriceUSD["agency"]
	return planCard{Key: "agency", Name: plans.Get("agency").Name, Monthly: p[0], Year: p[1], L: plans.Get("agency")}
}

type pageData struct {
	Product, Support, LegalName, Country string
	Updated                              string
	User                                 *model.User
	Plans                                []planCard
	Agency                               planCard
	Free                                 plans.Limits
	Notice                               string
	Billing                              bool
	Year                                 int
}

func (s *Server) data(r *http.Request) pageData {
	d := pageData{Product: s.Cfg.ProductName, Support: s.Cfg.SupportEmail, LegalName: s.Cfg.LegalName,
		Country: s.Cfg.LegalCountry, Updated: "November 29, 2026", Plans: planCards(), Agency: agencyCard(), Free: plans.Get("free"),
		Billing: s.Cfg.BillingEnabled(), Year: time.Now().Year()}
	if u, ok := s.currentUser(r); ok {
		d.User = &u
	}
	return d
}

const layoutTop = `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{block "title" .}}{{.Product}}{{end}}</title><link rel="icon" href="/favicon.svg" type="image/svg+xml"><link rel="apple-touch-icon" href="/apple-touch-icon.png"><style>` + baseCSS + `</style></head><body><div class="w">
<nav><a class="logo" href="/" style="display:flex;align-items:center;gap:8px"><img src="/favicon.svg" alt="" width="28" height="28">{{.Product}}</a><div>{{if .User}}<a class="btn small ghost" href="/app">Your reports</a>{{else}}<a class="btn small ghost" href="/check" style="margin-right:6px">Check any account</a><a class="btn small ghost" href="/sample" style="margin-right:6px">Sample report</a><a class="btn small" href="/auth/x/login">Sign in with X</a>{{end}}</div></nav>`

const layoutBottom = `<footer><a href="/check">Free account checker</a><a href="/sample">Sample report</a><a href="/#pricing">Pricing</a><a href="/privacy">Privacy</a><a href="/terms">Terms</a><a href="mailto:{{.Support}}">Support</a>
<p>© {{.Year}} {{.LegalName}}. {{.Product}} is not affiliated with X Corp. or xAI.</p></footer></div>
<script>try{var tz=Intl.DateTimeFormat().resolvedOptions().timeZone;document.querySelectorAll('a[href^="/auth/x/login"]').forEach(function(a){a.href+=(a.href.indexOf('?')<0?'?':'&')+'tz='+encodeURIComponent(tz)})}catch(e){}</script>
</body></html>`

const pricingBlock = `
<div class="grid g4">
  <div class="card"><h3>Free</h3><div class="price">$0</div><p class="sub">See what it can do</p>
    <ul class="ticks"><li>One full report on your last 7 days</li><li>Top posts and why they worked</li><li>Charts and tone check</li><li>{{.Free.Ideas}} post ideas</li><li class="no">Weekly reports</li></ul>
    {{if not .User}}<a class="btn ghost" href="/auth/x/login">Get my free report</a>{{end}}</div>
  {{range .Plans}}
  <div class="card {{if .Popular}}pop{{end}}">{{if .Popular}}<span class="tag">Most popular</span>{{end}}<h3>{{.Name}}</h3>
    <div class="price">${{.Monthly}}<small>/month</small></div><p class="sub">or ${{.Year}}/year (2 months free)</p>
    <ul class="ticks">
      <li>Report every Friday</li>
      <li>Up to {{.L.OriginalCap}} posts + {{.L.ReplyCap}} replies analysed a week</li>
      <li>Week-over-week changes</li>
      <li {{if not .L.FullReplyStats}}class="no"{{end}}>Full reply analysis</li>
      <li {{if not .L.NicheTrends}}class="no"{{end}}>What's working in your niche</li>
      <li>Tone check + {{.L.Ideas}} post ideas</li>
      {{if .L.Competitors}}<li>Compare with {{.L.Competitors}} competitors every week</li>{{end}}
      {{if .L.MidWeekCheck}}<li>Tuesday check on your week so far</li>{{end}}
    </ul>
    {{if $.User}}{{if $.Billing}}<form method="post" action="/billing/checkout"><input type="hidden" name="plan" value="{{.Key}}">
      <button class="btn" name="interval" value="month">Choose {{.Name}}</button>
      <button class="btn ghost small" name="interval" value="year" style="margin-top:8px">Pay yearly</button></form>{{end}}
    {{else}}<a class="btn {{if not .Popular}}ghost{{end}}" href="/auth/x/login?plan={{.Key}}">Start with {{.Name}}</a>{{end}}
  </div>{{end}}
</div>
{{with .Agency}}<div class="card" style="margin-top:16px"><div class="grid g3" style="align-items:center">
  <div><span class="tag">For agencies and brands</span><h3>{{.Name}}</h3><div class="price">${{.Monthly}}<small>/month</small></div><p class="sub">or ${{.Year}}/year (2 months free)</p></div>
  <ul class="ticks" style="margin:0"><li>Up to {{.L.Accounts}} X accounts on one bill</li><li>A full report for every account, every Friday</li><li>Every report emailed to you, ready to forward</li><li>Share links for each client</li><li>Up to {{.L.OriginalCap}} posts + {{.L.ReplyCap}} replies per account a week</li></ul>
  <div>{{if $.User}}{{if and $.Billing (not $.User.OwnerID)}}<form method="post" action="/billing/checkout"><input type="hidden" name="plan" value="{{.Key}}">
      <button class="btn" name="interval" value="month">Choose {{.Name}}</button>
      <button class="btn ghost small" name="interval" value="year" style="margin-top:8px">Pay yearly</button></form>{{end}}
    {{else}}<a class="btn" href="/auth/x/login?plan={{.Key}}">Start with {{.Name}}</a>{{end}}</div>
</div></div>{{end}}`

var landingTmpl = template.Must(template.New("landing").Parse(layoutTop + `
<section style="padding-top:20px">{{with .Notice}}<div class="notice">{{.}}</div>{{end}}<h1>Find out what's actually<br>working on your X account.</h1>
<p class="sub" style="font-size:20px;max-width:640px">Every Friday you get a report with your exact numbers, why your best posts worked, what to stop doing, and what to post next week.</p>
<p><a class="btn" href="/auth/x/login">Get my free report</a> <a class="btn ghost" href="/sample">See a sample</a></p>
<p class="sub" style="font-size:14px">Read-only access. We never post, like or follow anything for you.</p></section>

<section><div class="grid g3">
<div class="card"><h3>Exact numbers</h3><p class="sub">Impressions, engagement, profile clicks and follower change, straight from X, compared with last week.</p></div>
<div class="card"><h3>Why it worked</h3><p class="sub">Your top and bottom posts with the reasons, plus which formats and times work for you.</p></div>
<div class="card"><h3>Reply analysis</h3><p class="sub">See which accounts your replies actually bring people from, and which are a waste of time.</p></div>
<div class="card"><h3>Tone check</h3><p class="sub">Flags generic, copy-paste or AI-sounding replies that hurt how you come across.</p></div>
<div class="card"><h3>Next week's plan</h3><p class="sub">Clear do / stop lists and post ideas written for your account, not generic tips.</p></div>
<div class="card"><h3>Every Friday</h3><p class="sub">It arrives in your inbox automatically. No dashboards to check, nothing to remember.</p></div>
</div></section>

<section><div class="card"><h2>Accuracy first</h2><p class="sub" style="max-width:720px">Every number comes straight from the X API and is calculated by code. AI only writes the explanations, and a checker removes any sentence with a number that isn't in your real data. If something can't be verified, it doesn't go in your report.</p></div></section>

<section id="pricing"><h2>Pricing</h2><p class="sub">Cancel anytime. Prices in USD.</p>` + pricingBlock + `</section>

<section class="legal"><h2>Questions</h2>
<h3>Can it post or do anything on my account?</h3><p>No. We only ask X for read access to your posts and profile. We can't post, like, follow or send messages.</p>
<h3>How is this different from asking @grok?</h3><p>Grok gives a one-off public answer from public numbers. This is private, uses your private metrics like profile clicks, tracks you week over week, and checks every number.</p>
<h3>When does the report arrive?</h3><p>Fridays at 9 AM your time. It covers Thursday to Wednesday, so your newest posts have had time to settle.</p>
<h3>I manage several accounts. Is there a plan for that?</h3><p>Yes. Agency covers up to 5 X accounts (yours and 4 clients) on one bill. You send each client an invite link, they approve read-only access, and their report lands in your inbox every Friday.</p>
<h3>Can I delete my data?</h3><p>Yes, any time from your account page. It deletes your reports and data and disconnects X.</p>
</section>` + layoutBottom))

var dashTmpl = template.Must(template.New("dash").Parse(layoutTop + `
<section style="padding-top:10px">
{{with .Notice}}<div class="notice">{{.}}</div>{{end}}
<h2>@{{.User.Username}}</h2>
<p class="sub">Plan: <b>{{.PlanName}}</b>{{if .EndsAt}} · ends {{.EndsAt}}{{end}} · Reports go out Fridays at {{.SendHour}}:00 ({{.User.Timezone}})</p>
{{if .UpgradeTo}}<div class="notice">You picked <b>{{.UpgradeTo}}</b>. <form method="post" action="/billing/checkout" style="display:inline"><input type="hidden" name="plan" value="{{.UpgradeKey}}"><button class="btn small" name="interval" value="month">Continue to checkout</button></form></div>{{end}}

<div class="card" style="margin:16px 0"><h3>Your reports</h3>
{{range .Reports}}<p><a href="/r/{{.ID}}"><b>{{if eq .Kind "midweek"}}Tuesday check · {{end}}{{.WindowLabel}}</b></a>{{if .Partial}} <span class="sub">(first report)</span>{{end}}<br><span class="sub">{{.Headline}}</span></p>
{{else}}{{if .User.FreeReportNote}}<p class="sub">{{.User.FreeReportNote}}</p>{{else}}<p class="sub">Your first report is being made. Refresh in a minute.</p>{{end}}{{end}}</div>

{{if .Agency}}<div class="card" style="margin:16px 0"><h3>Client accounts <span class="sub" style="font-weight:400">({{len .Linked}} of {{.Slots}})</span></h3>
{{if not .AgencyActive}}<div class="notice">Your plan no longer includes client accounts, so their weekly reports are paused. Choose Agency again to restart them.</div>{{end}}
{{range .Linked}}<div style="border-top:1px solid var(--line);padding:12px 0"><b>@{{.User.Username}}</b>
  {{range .Reports}}<br><a href="/r/{{.ID}}">{{if eq .Kind "midweek"}}Tuesday check · {{end}}{{.WindowLabel}}</a>{{if .Partial}} <span class="sub">(first report)</span>{{end}} <span class="sub">{{.Headline}}</span>{{else}}<br><span class="sub">First report is being made. Refresh in a minute.</span>{{end}}
  <form method="post" action="/app/accounts/{{.User.ID}}/remove" style="margin-top:6px" onsubmit="return confirm('Remove @{{.User.Username}} and delete its reports?')"><button class="btn ghost small">Remove</button></form></div>
{{else}}<p class="sub">No client accounts yet.</p>{{end}}
{{if and .AgencyActive (lt (len .Linked) .Slots)}}<label>Invite link (valid 7 days). Send it to your client, or open it yourself while signed in to X as the client account.</label>
<input readonly value="{{.InviteURL}}" onclick="this.select()">{{end}}
</div>{{end}}

<div class="card" style="margin:16px 0"><h3>Plan and billing</h3>
{{if .ManagedBy}}<p class="sub">This account is managed by @{{.ManagedBy}} on their Agency plan. Reports go to them.</p>
{{else if .Paid}}<p class="sub">You're on {{.PlanName}}.</p>{{if .User.DodoCustomerID}}<form method="post" action="/billing/portal"><button class="btn ghost">Manage billing, change or cancel plan</button></form>{{end}}
{{else}}<p class="sub">Get a report every Friday.</p>` + pricingBlock + `{{end}}</div>

<div class="card" style="margin:16px 0"><h3>Settings</h3><form method="post" action="/app/settings">
<label>Email for Friday reports</label><input name="email" type="email" value="{{.User.Email}}" placeholder="you@example.com">
<label>Your niche (used for trends)</label><input name="niche" value="{{.User.Niche}}" placeholder="e.g. devops, marketing, fitness">
{{if .CompetitorSlots}}<label>Competitors to compare with (up to {{.CompetitorSlots}}, e.g. @levelsio, @swyx)</label><input name="competitors" value="{{range $i, $c := .User.Competitors}}{{if $i}}, {{end}}@{{$c}}{{end}}" placeholder="@handle, @handle">{{end}}
<label>Timezone</label><input name="timezone" value="{{.User.Timezone}}">
<p><button class="btn">Save</button></p></form>
<form method="post" action="/logout"><button class="btn ghost small">Log out</button></form></div>

<div class="card" style="margin:16px 0;border-color:#ffd1dc"><h3>Delete account</h3>
<p class="sub">Deletes your reports and data, disconnects X{{if .Linked}}, removes your client accounts and their reports{{end}}{{if .Paid}}, and cancels your subscription immediately{{end}}. This can't be undone.</p>
<form method="post" action="/app/delete"><label>Type DELETE to confirm</label><input name="confirm" autocomplete="off">
<p><button class="btn" style="background:var(--bad)">Delete my account</button></p></form></div>
</section>` + layoutBottom))

var privacyTmpl = template.Must(template.New("privacy").Parse(layoutTop + `<section class="legal">
<h1 style="font-size:36px">Privacy Policy</h1><p class="sub">Last updated: {{.Updated}}</p>
<p>{{.Product}} ("we", "us") is operated by {{.LegalName}}, {{.Country}}. This policy explains what we collect, why, and your choices. Contact: <a href="mailto:{{.Support}}">{{.Support}}</a>.</p>
<h2>What we collect</h2><ul>
<li><b>From X, with your permission (read-only):</b> your X user ID, username, display name, follower and following counts, account creation date, and your posts and replies from the period a report covers, with their metrics (impressions, likes, reposts, replies, bookmarks, profile clicks, link clicks).</li>
<li><b>Access tokens</b> X gives us so we can read this data. They are stored encrypted.</li>
<li><b>What you give us:</b> email address (optional, for report emails), timezone and niche.</li>
<li><b>Billing:</b> handled by Dodo Payments. We receive your customer and subscription IDs, plan and status, and the email you used at checkout. We never see or store your card details.</li>
<li><b>A session cookie</b> to keep you signed in. We don't use advertising or tracking cookies.</li></ul>
<h2>How we use it</h2><p>Only to make and deliver your reports, run your account and billing, prevent abuse, and provide support. We don't sell your data or use it for advertising.</p>
<h2>Who processes it for us</h2><ul>
<li><b>X Corp.</b> (X API): source of your data.</li>
<li><b>xAI</b> (Grok API): receives your report statistics and the text of selected posts to write the explanations and post ideas.</li>
<li><b>Dodo Payments:</b> payments, as Merchant of Record.</li>
<li><b>Resend:</b> sends report emails.</li>
<li><b>Our hosting provider:</b> stores the app's data.</li></ul>
<h2>Sharing</h2><p>Reports are private by default. If you turn on sharing for a report, anyone with its link can view it until you turn sharing off.</p>
<h2>How long we keep it</h2><p>Until you delete your account. Deleting your account removes your reports and data from our app immediately and disconnects X. Copies in backups are removed within 30 days. We may keep billing records where the law requires it.</p>
<h2>Your rights</h2><p>You can access, correct or delete your data at any time, from your account page or by emailing us. You can also revoke our access in your X settings under Connected apps.</p>
<h2>Security</h2><p>Tokens are encrypted at rest, connections use HTTPS, and access to production data is limited.</p>
<h2>Age</h2><p>The service isn't meant for anyone under 18.</p>
<h2>Changes</h2><p>If we change this policy, we'll update this page and the date above, and email you about important changes.</p>
</section>` + layoutBottom))

var termsTmpl = template.Must(template.New("terms").Parse(layoutTop + `<section class="legal">
<h1 style="font-size:36px">Terms of Service</h1><p class="sub">Last updated: {{.Updated}}</p>
<p>These terms are an agreement between you and {{.LegalName}} ({{.Country}}), who operates {{.Product}}. By using the service you agree to them.</p>
<h2>The service</h2><p>{{.Product}} reads your X account data with your permission and sends you reports with statistics, explanations and suggestions. It doesn't post or take any action on your X account.</p>
<h2>Your account</h2><p>You sign in with X and must be at least 18. You're responsible for activity under your account. Don't misuse the service, try to access other people's data, or overload or reverse-engineer it.</p>
<h2>Plans and billing</h2><p>Paid plans renew automatically each month or year until cancelled. Payments are processed by Dodo Payments, our Merchant of Record, which also handles taxes and invoices. You can cancel any time from your account page; your plan stays active until the end of the period you paid for. Plan limits are listed on our pricing page. We may change prices with at least 30 days' notice before your next renewal.</p>
<h2>Refunds</h2><p>If you're not happy, email us within 7 days of a payment and we'll refund it.</p>
<h2>Accuracy and advice</h2><p>Numbers come from the X API as X provides them. Explanations and post ideas are written with AI and checked against your data, but they're suggestions, not guarantees. We aren't responsible for results on X or for changes, outages or errors in the X API.</p>
<h2>Third parties</h2><p>The service depends on X, xAI, Dodo Payments and other providers. {{.Product}} is not affiliated with or endorsed by X Corp. or xAI.</p>
<h2>Ending the service</h2><p>You can delete your account at any time. We may suspend accounts that break these terms. If we shut down the service, we'll give notice and refund unused prepaid time.</p>
<h2>Liability</h2><p>The service is provided "as is". To the extent the law allows, our total liability is limited to the amount you paid us in the 3 months before the claim.</p>
<h2>Governing law</h2><p>These terms are governed by the laws of {{.Country}}.</p>
<h2>Contact</h2><p><a href="mailto:{{.Support}}">{{.Support}}</a></p>
</section>` + layoutBottom))

func (s *Server) landing(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.currentUser(r); ok && r.URL.Query().Get("home") == "" {
		http.Redirect(w, r, "/app", http.StatusSeeOther)
		return
	}
	d := s.data(r)
	if r.URL.Query().Get("deleted") == "1" {
		d.Notice = "Your account and data have been deleted."
	}
	landingTmpl.Execute(w, d)
}

func (s *Server) privacy(w http.ResponseWriter, r *http.Request) { privacyTmpl.Execute(w, s.data(r)) }
func (s *Server) terms(w http.ResponseWriter, r *http.Request)   { termsTmpl.Execute(w, s.data(r)) }

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request, u model.User) {
	reps, _ := s.Store.ListReports(u.ID)
	now := time.Now()
	plan := store.PlanFor(s.Store, u, now)
	d := s.data(r)
	view := struct {
		pageData
		Reports               any
		SendHour              int
		PlanName              string
		Paid                  bool
		EndsAt                string
		UpgradeTo, UpgradeKey string
		ManagedBy             string
		Agency, AgencyActive  bool
		Linked                []linkedView
		Slots                 int
		InviteURL             string
		CompetitorSlots       int
	}{pageData: d, Reports: reps, SendHour: s.Cfg.SendHour, PlanName: plans.Get(plan).Name, Paid: plan != "free"}
	view.CompetitorSlots = plans.Get(plan).Competitors
	if u.OwnerID != "" {
		if o, ok, _ := s.Store.GetUser(u.OwnerID); ok {
			view.ManagedBy = o.Username
		}
	}
	linked := store.Linked(s.Store, u.ID)
	view.Slots = slotsFor(u, now)
	view.AgencyActive = view.Slots > 0
	view.Agency = view.AgencyActive || len(linked) > 0
	if view.Slots == 0 {
		view.Slots = plans.Get("agency").Accounts - 1
	}
	for _, l := range linked {
		lr, _ := s.Store.ListReports(l.ID)
		if len(lr) > 3 {
			lr = lr[:3]
		}
		view.Linked = append(view.Linked, linkedView{User: l, Reports: lr})
	}
	if view.AgencyActive {
		view.InviteURL = s.inviteURL(u.ID)
	}
	if plan != "free" && !u.PlanEndsAt.IsZero() {
		view.EndsAt = u.PlanEndsAt.Format("Jan 2, 2006")
	}
	if n := r.URL.Query().Get("linked"); n != "" {
		view.Notice = "@" + n + " was added. Its first report is being made now."
	} else if n := r.URL.Query().Get("removed"); n != "" {
		view.Notice = "@" + n + " was removed and its reports deleted."
	}
	switch r.URL.Query().Get("checkout") {
	case "done":
		view.Notice = "Thanks! Your payment is being confirmed. Your plan updates within a minute, so refresh shortly."
	case "error":
		view.Notice = "Checkout couldn't be started. Please try again, or email us."
	}
	if k := r.URL.Query().Get("upgrade"); plan == "free" && d.Billing && u.OwnerID == "" {
		if _, ok := plans.PriceUSD[k]; ok {
			view.UpgradeTo, view.UpgradeKey = plans.Get(k).Name, k
		}
	}
	dashTmpl.Execute(w, view)
}
