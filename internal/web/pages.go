package web

import (
	"amplifly/internal/algo"
	"fmt"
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

type rates struct{ Weekly, Launch, LaunchQuotes, Campaign, Accounts int }

var creditRates = rates{Weekly: plans.CreditsWeeklyReport, Launch: plans.CreditsLaunch, LaunchQuotes: plans.LaunchBaseQuotes,
	Campaign: plans.CreditsCampaignPost, Accounts: plans.Get("agency").Accounts - 1}

type pageData struct {
	Product, Support, LegalName, Country string
	Updated                              string
	User                                 *model.User
	Plans                                []planCard
	Agency                               planCard
	Free                                 plans.Limits
	Notice                               string
	Billing                              bool
	CheckerOn                            bool // free account checker is on
	Packs                                []plans.Pack
	Rates                                rates // pay-per-use prices in credits
	PacksOn                              bool  // credit packs can be bought
	Year                                 int
	BodyClass                            string
	TickerTimes                          []int // the ticker content is repeated twice for a seamless loop
}

func (s *Server) data(r *http.Request) pageData {
	d := pageData{Product: s.Cfg.ProductName, Support: s.Cfg.SupportEmail, LegalName: s.Cfg.LegalName,
		Country: s.Cfg.LegalCountry, Updated: "December 5, 2026", Plans: planCards(), Agency: agencyCard(), Free: plans.Get("free"),
		Billing: s.Cfg.BillingEnabled(), Packs: plans.Packs, Rates: creditRates, Year: time.Now().Year(),
		CheckerOn: s.Cfg.CheckerEnabled && s.Cfg.XBearerToken != ""}
	d.PacksOn = d.Billing && len(s.Cfg.DodoPackFor) == len(plans.Packs)
	if u, ok := s.currentUser(r); ok {
		d.User = &u
	}
	return d
}

var dashTmpl = template.Must(template.New("dash").Parse(layoutTop + `
<section style="padding-top:10px">
{{with .Notice}}<div class="notice">{{.}}</div>{{end}}
<h2 style="overflow-wrap:anywhere">@{{.User.Username}}</h2>
<p class="sub">Plan: <b>{{.PlanName}}</b>{{if .EndsAt}} · ends {{.EndsAt}}{{end}} · Reports go out Fridays at {{.SendHour}}:00 ({{.User.Timezone}})</p>
{{if .UpgradeTo}}<div class="notice">You picked <b>{{.UpgradeTo}}</b>. <form method="post" action="/billing/checkout" style="display:inline"><input type="hidden" name="plan" value="{{.UpgradeKey}}"><button class="btn small" name="interval" value="month">Continue to checkout</button></form></div>{{end}}

<div class="card" style="margin:16px 0"><h3>Your reports</h3>
{{range .Reports}}<p><a href="/r/{{.ID}}"><b>{{if eq .Kind "midweek"}}Tuesday check · {{end}}{{.WindowLabel}}</b></a>{{if .Partial}} <span class="sub">(first report)</span>{{end}}<br><span class="sub">{{.Headline}}</span></p>
{{else}}{{if .User.FreeReportNote}}<p class="sub">{{.User.FreeReportNote}}</p>{{else}}<p class="sub">Your first report is being made. Refresh in a minute.</p>{{end}}{{end}}</div>

<div class="card" style="margin:16px 0{{if and .AlgoFull .AlgoNew}};border-color:#5B4BD6{{end}}"><h3>X algorithm{{if and .AlgoFull .AlgoNew}} <span class="sub" style="font-weight:600;color:#5B4BD6">updated {{.AlgoLatest.Date}}</span>{{end}}</h3>
{{if .AlgoFull}}{{with .AlgoLatest}}<p class="sub">{{index .Points 0}}</p>{{end}}<p><a class="btn ghost small" href="/app/algorithm">How X ranks posts, and every update</a></p>
{{else}}<p class="sub">See how X decides who sees your posts. Creator and Agency get every rule, each update, and an email when X changes it.</p><p><a class="btn ghost small" href="/app/algorithm">How X ranks posts</a></p>{{end}}</div>

{{if not .ManagedBy}}<div class="card" style="margin:16px 0"><h3>Campaigns</h3>
<p class="sub">Find the right creators for a launch, with real views and a fair price for each. After launch, measure every quote and every creator post, and see who to book again. Your first creator search is free; the rest use credits.</p>
<p><a class="btn small" href="/app/finder">Find creators</a> <a class="btn ghost small" href="/app/plans">Your campaigns</a> <a class="btn ghost small" href="/app/scorecards">Creator scorecards</a> <a class="btn ghost small" href="/app/launches">Launch reports</a> <a class="btn ghost small" href="/app/campaigns">Campaign reports</a></p></div>{{end}}

{{if .Agency}}<div class="card" style="margin:16px 0"><h3>Client accounts <span class="sub" style="font-weight:400">({{len .Linked}} of {{.Slots}})</span></h3>
{{if not .AgencyActive}}<div class="notice">Agency mode is off, so client reports are paused. Switch it on again under Plan and billing.</div>{{else if lt .Credits .WeeklyCost}}<div class="notice">You have {{.Credits}} credits. Each account's weekly report takes {{.WeeklyCost}}, so reports will pause until you <a href="/#credits">buy credits</a>.</div>{{end}}
{{range .Linked}}<div style="border-top:1px solid var(--line);padding:12px 0"><b>@{{.User.Username}}</b>
  {{range .Reports}}<br><a href="/r/{{.ID}}">{{if eq .Kind "midweek"}}Tuesday check · {{end}}{{.WindowLabel}}</a>{{if .Partial}} <span class="sub">(first report)</span>{{end}} <span class="sub">{{.Headline}}</span>{{else}}<br><span class="sub">First report is being made. Refresh in a minute.</span>{{end}}
  <form method="post" action="/app/accounts/{{.User.ID}}/remove" style="margin-top:6px" onsubmit="return confirm('Remove @{{.User.Username}} and delete its reports?')"><button class="btn ghost small">Remove</button></form></div>
{{else}}<p class="sub">No client accounts yet.</p>{{end}}
{{if and .AgencyActive (lt (len .Linked) .Slots)}}<label>Invite link (valid 7 days). Send it to your client, or open it yourself while signed in to X as the client account.</label>
<input readonly value="{{.InviteURL}}" onclick="this.select()">{{end}}
</div>{{end}}

<div class="card" style="margin:16px 0"><h3>Plan and billing</h3>
{{if .ManagedBy}}<p class="sub">This account is managed by @{{.ManagedBy}} on their Agency plan. Reports go to them.</p>
{{else if .PayPerUse}}<p class="sub">Agency mode, pay as you go. <b>{{.Credits}} credits</b> left. Each account's weekly report takes {{.WeeklyCost}} credits, a launch report {{.Rates.Launch}}, a campaign post {{.Rates.Campaign}}.</p>
<p><a class="btn small" href="/#credits">Buy credits</a> <a class="btn ghost small" href="/app/campaigns">Campaign and launch reports</a></p>
<form method="post" action="/app/agency/stop" onsubmit="return confirm('Switch off agency mode? Client reports stop; your credits stay.')"><button class="btn ghost small">Switch off agency mode</button></form>
{{else if .Paid}}<p class="sub">You're on {{.PlanName}}.</p>
{{with .SwitchTo}}{{if $.User.DodoSubscriptionID}}<form method="post" action="/billing/change" style="margin-bottom:10px" onsubmit="return confirm('Switch to {{.Name}}? You pay or get credit for the difference for the rest of this billing period.')"><input type="hidden" name="plan" value="{{.Key}}"><button class="btn{{if .Up}}{{else}} ghost{{end}}">Switch to {{.Name}}, ${{.Monthly}} a month</button><p class="sub small" style="margin-top:6px">{{.Pitch}}</p></form>{{end}}{{end}}
{{if .User.DodoCustomerID}}<form method="post" action="/billing/portal"><button class="btn ghost">Manage billing or cancel</button></form>{{end}}
{{else}}<p class="sub">Get a report every Friday.</p>` + pricingBlock + `{{end}}</div>

<div class="card" style="margin:16px 0"><h3>Settings</h3><form method="post" action="/app/settings">
<label>Email for Friday reports{{if .User.EmailVerified}} (verified, you can sign in with it){{end}}</label><input name="email" type="email" value="{{.User.Email}}" placeholder="you@example.com">
<label>Your niche (used for trends)</label><input name="niche" value="{{.User.Niche}}" placeholder="e.g. devops, marketing, fitness">
{{if .CompetitorSlots}}<label>Competitors to compare with (up to {{.CompetitorSlots}}, e.g. @levelsio, @swyx)</label><input name="competitors" value="{{range $i, $c := .User.Competitors}}{{if $i}}, {{end}}@{{$c}}{{end}}" placeholder="@handle, @handle">{{end}}
<label>Timezone</label><input name="timezone" value="{{.User.Timezone}}">
<p><button class="btn">Save</button></p></form>
<form method="post" action="/logout"><button class="btn ghost small">Log out</button></form></div>

<div class="card" style="margin:16px 0;border-color:#ffd1dc"><h3>Delete account</h3>
<p class="sub">Deletes your reports and data, disconnects X{{if .Linked}}, removes your client accounts and their reports{{end}}{{if .Paid}}, and cancels your subscription immediately{{end}}. This can't be undone.</p>
<form method="post" action="/app/delete"><label>Type DELETE to confirm</label><input name="confirm" autocomplete="off">
<p><button class="btn" style="background:var(--bad);border-color:var(--bad)">Delete my account</button></p></form></div>
</section>` + layoutBottom))

var privacyTmpl = template.Must(template.New("privacy").Parse(layoutTop + `<section class="legal">
<h1>Privacy Policy</h1><p class="sub">Last updated: {{.Updated}}</p>
<p>{{.Product}} ("we", "us") is operated by {{.LegalName}}, {{.Country}}. This policy explains what we collect, why, and your choices. Contact: <a href="mailto:{{.Support}}">{{.Support}}</a>.</p>
<h2>What we collect</h2><ul>
<li><b>From X, with your permission (read-only):</b> your X user ID, username, display name, follower and following counts, account creation date, and your posts and replies from the period a report covers, with their metrics (impressions, likes, reposts, replies, bookmarks, profile clicks, link clicks).</li>
<li><b>Access tokens</b> X gives us so we can read this data. They are stored encrypted.</li>
<li><b>What you give us:</b> email address (optional, for report emails and email sign-in), timezone and niche. Sign-in links are single-use, expire in 15 minutes, and we keep only a one-way hash of them.</li>
<li><b>Campaign reports:</b> the post links you paste, the fees you enter, and public data X shows about those posts: their public metrics, the authors' public profiles and earlier public posts, and public replies and quote posts.</li>
<li><b>Branding (Agency):</b> the name, colour and logo you upload for your reports.</li>
<li><b>Billing:</b> handled by Dodo Payments. We receive your customer and subscription IDs, plan and status, and the email you used at checkout. We never see or store your card details.</li>
<li><b>A session cookie</b> to keep you signed in. We don't use advertising or tracking cookies.</li></ul>
<h2>How we use it</h2><p>Only to make and deliver your reports, run your account and billing, prevent abuse, and provide support. We don't sell your data or use it for advertising.</p>
<h2>Who processes it for us</h2><ul>
<li><b>X Corp.</b> (X API): source of your data.</li>
<li><b>xAI</b> (Grok API): receives your report statistics and the text of selected posts to write the explanations and post ideas, and, for campaign reports, the text of public replies and quote posts so they can be labelled (positive, negative, question).</li>
<li><b>Dodo Payments:</b> payments, as Merchant of Record.</li>
<li><b>Resend:</b> sends report and sign-in emails.</li>
<li><b>Our hosting provider:</b> stores the app's data.</li></ul>
<h2>Sharing</h2><p>Reports are private by default. If you turn on sharing for a report, anyone with its link can view it until you turn sharing off.</p>
<h2>How long we keep it</h2><p>Until you delete your account. Deleting your account removes your reports and data from our app immediately and disconnects X. Copies in backups are removed within 30 days. We may keep billing records where the law requires it. We also keep a one-way fingerprint of your X account ID (it can't be turned back into the ID) so a deleted account can't claim the free report again.</p>
<h2>Your rights</h2><p>You can access, correct or delete your data at any time, from your account page or by emailing us. You can also revoke our access in your X settings under Connected apps.</p>
<h2>Security</h2><p>Tokens are encrypted at rest, connections use HTTPS, and access to production data is limited.</p>
<h2>Age</h2><p>The service isn't meant for anyone under 18.</p>
<h2>Changes</h2><p>If we change this policy, we'll update this page and the date above, and email you about important changes.</p>
</section>` + layoutBottom))

var termsTmpl = template.Must(template.New("terms").Parse(layoutTop + `<section class="legal">
<h1>Terms of Service</h1><p class="sub">Last updated: {{.Updated}}</p>
<p>These terms are an agreement between you and {{.LegalName}} ({{.Country}}), who operates {{.Product}}. By using the service you agree to them.</p>
<h2>The service</h2><p>{{.Product}} reads your X account data with your permission and sends you reports with statistics, explanations and suggestions. It doesn't post or take any action on your X account.</p>
<h2>Your account</h2><p>You sign in with X and must be at least 18. You're responsible for activity under your account. Don't misuse the service, try to access other people's data, or overload or reverse-engineer it.</p>
<h2>Plans and billing</h2><p>Paid plans renew automatically each month or year until cancelled. Payments are processed by Dodo Payments, our Merchant of Record, which also handles taxes and invoices. You can cancel any time from your account page; your plan stays active until the end of the period you paid for. Plan limits are listed on our pricing page.</p>
<p>Campaign credits are bought once and don't renew. One credit covers one creator post in a campaign report. Credits last 12 months from purchase, can't be exchanged for cash and are removed if the payment is refunded. If a report fails, the credits it used are given back. Credits are deleted with your account.</p><p>We may change prices with at least 30 days' notice before your next renewal.</p>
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
	d.BodyClass = "home"
	d.TickerTimes = []int{0, 1}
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
		PayPerUse             bool
		Credits, WeeklyCost   int
		AlgoFull              bool
		SwitchTo              *planSwitch
		AlgoLatest            *algo.Update
		AlgoNew               bool
	}{pageData: d, Reports: reps, SendHour: s.Cfg.SendHour, PlanName: plans.Get(plan).Name, Paid: plan != "free"}
	view.AlgoFull = plans.Get(plan).AlgoUpdates
	switch plan {
	case "starter":
		view.SwitchTo = &planSwitch{Key: "creator", Name: "Creator", Monthly: plans.PriceUSD["creator"][0], Up: true,
			Pitch: "Adds 14 ready-to-post posts a week, how X's algorithm works and an email when it changes, and more posts and replies read."}
	case "creator":
		view.SwitchTo = &planSwitch{Key: "starter", Name: "Starter", Monthly: plans.PriceUSD["starter"][0],
			Pitch: "Keeps the weekly report. You lose the ready-to-post posts and the algorithm updates."}
	}
	if l, ok := store.AlgoFor(s.Store).Latest(); ok {
		view.AlgoLatest, view.AlgoNew = &l, l.IsNew(now)
	}
	view.CompetitorSlots = plans.Get(plan).Competitors
	view.PayPerUse, view.WeeklyCost = plans.Get(plan).PayPerUse && u.OwnerID == "", plans.CreditsWeeklyReport
	if cr, ok := s.Store.(store.Credits); ok {
		if l, err := cr.GetCredits(u.ID); err == nil {
			view.Credits = l.Balance(now)
		}
	}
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
	switch r.URL.Query().Get("agency") {
	case "on":
		view.Notice = "Agency mode is on. Buy credits, then add client accounts below. Each account's weekly report takes " + fmt.Sprint(plans.CreditsWeeklyReport) + " credits."
	case "off":
		view.Notice = "Agency mode is off. Your credits are still here."
	}
	switch c := r.URL.Query().Get("change"); c {
	case "":
	case "error":
		view.Notice = "We couldn't change your plan. Nothing was charged. Please try again, or email us."
	default:
		view.Notice = "Your plan is switching to " + plans.Get(c).Name + ". It updates here within a minute, so refresh shortly."
	}
	switch r.URL.Query().Get("checkout") {
	case "done":
		switch r.URL.Query().Get("status") {
		case "failed", "cancelled", "requires_payment_method":
			view.Notice = "The payment didn't go through, so your plan hasn't changed. Please try again with another card, or email us."
		default:
			view.Notice = "Thanks! Your payment is being confirmed. Your plan updates within a minute, so refresh shortly."
		}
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

// planSwitch is the button that moves a subscriber to the other plan.
type planSwitch struct {
	Key, Name, Pitch string
	Monthly          int
	Up               bool
}
