package web

// Campaign reports (paste creators' post links, get a report) and the
// white-label brand used on client-facing reports.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"strings"
	"time"

	"amplifly/internal/campaign"
	"amplifly/internal/credits"
	"amplifly/internal/model"
	"amplifly/internal/plans"
	"amplifly/internal/store"
)

const maxLogoBytes = 200 << 10

func newCampaignID() string {
	b := make([]byte, 12)
	rand.Read(b)
	return "c" + hex.EncodeToString(b)
}

func monthStart(now time.Time) time.Time {
	n := now.UTC()
	return time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func (s *Server) campaignStore() (store.Campaigns, bool) {
	cs, ok := s.Store.(store.Campaigns)
	return cs, ok
}

// campaignLimits returns the plan limits for campaigns. Accounts added by an
// agency can't run campaigns: the agency account does.
func (s *Server) campaignLimits(u model.User) plans.Limits {
	if u.OwnerID != "" {
		return plans.Limits{}
	}
	return plans.Get(store.PlanFor(s.Store, u, time.Now()))
}

// brandFor returns the white-label brand for reports owned by ownerID, if
// their plan includes it and they set one.
func (s *Server) brandFor(ownerID string) *model.Brand {
	o, ok, err := s.Store.GetUser(ownerID)
	if err != nil || !ok || o.Brand == nil || strings.TrimSpace(o.Brand.Name) == "" {
		return nil
	}
	if !plans.Get(store.PlanFor(s.Store, o, time.Now())).WhiteLabel {
		return nil
	}
	return o.Brand
}

type campaignRow struct {
	*campaign.Campaign
	Views string
}

var campaignsTmpl = template.Must(template.New("campaigns").Parse(layoutTop + `
<section style="padding-top:10px">
{{with .Notice}}<div class="notice">{{.}}</div>{{end}}
<p class="sub"><a href="/app">← Your reports</a></p>
<h2>Campaign reports</h2>
<p class="sub">Paste the links to your creators' posts. We read every post, compare it with that creator's usual reach, read the replies and quotes, and tell you who to book again and what to pay.</p>

{{if .Managed}}
<div class="card" style="margin:16px 0"><h3>Run campaign reports from the agency account</h3>
<p class="sub">This account is managed on an Agency plan, so campaign reports are made from the agency's own account.</p></div>
{{else}}
{{if not .CanRun}}
<div class="card" style="margin:16px 0"><h3>Pay per post, or get posts every month</h3>
<p class="sub">Buy credits to make a campaign report on any plan: one credit covers one creator post, and credits last 12 months. Or get {{.AgencyPosts}} posts a month with Agency, plus launch reports and your own logo on reports.</p>
<p><a class="btn ghost" href="/app?upgrade=agency">See Agency</a> </p></div>
{{else}}
<div class="card" style="margin:16px 0"><h3>New campaign report</h3>
<p class="sub">{{if .Limit}}{{.Used}} of {{.Limit}} plan posts used this month (resets on the 1st).{{end}}{{if .Balance}} {{.Balance}} credits left{{with .Expiry}}, {{.}}{{end}}.{{end}}</p>
{{if .Left}}<form method="post" action="/app/campaigns">
<label for="cname">Campaign name</label><input id="cname" name="name" required maxlength="80" value="{{.PrefillName}}" placeholder="e.g. Ledgerly launch, December">
<label for="cbrand">Brand promoted <span class="sub">(optional)</span></label><input id="cbrand" name="brand" maxlength="60" value="{{.PrefillBrand}}" placeholder="e.g. Ledgerly">
<label for="clinks">Post links, one per line, with what you paid (optional)</label>
<textarea id="clinks" name="links" rows="7" required placeholder="https://x.com/devsarah/status/1866... $600
https://x.com/aibuilder/status/1866... $1200">{{.PrefillLinks}}</textarea>
<p class="sub">Up to {{.MaxPosts}} posts per report. You can analyse {{.Left}} more{{if and .Limit .Balance}}: plan posts are used first, then credits{{end}}. Run it within 7 days of posting: after that X won't show the replies.</p>
<p><button class="btn">Make the report</button></p></form>
{{else}}<p class="sub">You've used this month's plan posts. Buy credits below to keep going, or wait for the 1st.</p>{{end}}
</div>
{{end}}

{{if .PacksOn}}<div class="card" style="margin:16px 0" id="credits"><h3>Buy credits</h3>
<p class="sub">One credit covers one creator post. Credits last 12 months, and a report that fails gives them back.</p>
<div class="packrow">{{range .Packs}}<div class="pack"><b>{{.Credits}} posts</b><div class="price">${{.PriceUSD}}</div><span class="sub small">{{.PerCredit}} a post</span>
<form method="post" action="/billing/credits"><button class="btn ghost small" name="pack" value="{{.Key}}">Buy {{.Credits}} credits</button></form></div>{{end}}</div>
</div>{{end}}
{{end}}

<div class="card" style="margin:16px 0"><h3>Your campaigns</h3>
{{range .Campaigns}}<div style="border-top:1px solid var(--line);padding:12px 0">
  <a href="/c/{{.ID}}"><b>{{.Name}}</b></a>{{if .Brand}} <span class="sub">· {{.Brand}}</span>{{end}}<br>
  <span class="sub">{{.CreatedAt.Format "Jan 2, 2006"}} · {{len .Entries}} posts · {{if eq .Status "running"}}being made…{{else if eq .Status "failed"}}failed{{else}}{{.Views}} views{{end}}{{if .Shared}} · shared{{end}}</span>
  <form method="post" action="/c/{{.ID}}/delete" style="margin-top:6px" onsubmit="return confirm('Delete this campaign report?')"><button class="btn ghost small">Delete</button></form>
</div>{{else}}<p class="sub">No campaign reports yet.</p>{{end}}
</div>

{{if .WhiteLabel}}
<div class="card" style="margin:16px 0"><h3>Your branding</h3>
<p class="sub">Shown instead of {{.Product}} on campaign reports and on your client accounts' weekly reports, including shared links and PDFs.</p>
<form method="post" action="/app/brand" enctype="multipart/form-data">
<label for="bname">Agency or brand name</label><input id="bname" name="brand_name" maxlength="60" value="{{with .User.Brand}}{{.Name}}{{end}}" placeholder="e.g. Sarah Social">
<label for="bcolor">Accent colour</label><input id="bcolor" name="brand_color" type="color" value="{{.Color}}" style="height:44px;padding:4px">
<label for="blogo">Logo (PNG or JPG, up to 200 KB)</label><input id="blogo" name="brand_logo" type="file" accept="image/png,image/jpeg">
{{with .User.Brand}}{{if .Logo}}<p class="sub"><label><input type="checkbox" name="remove_logo" value="1" style="width:auto"> Remove current logo</label></p>{{end}}{{end}}
<p><button class="btn">Save branding</button>{{if .User.Brand}} <button class="btn ghost" name="clear" value="1">Use {{.Product}} branding</button>{{end}}</p>
</form></div>
{{end}}
</section>` + layoutBottom))

// campaignBudget is what a user can spend on campaign posts right now.
type campaignBudget struct {
	Limit, Used, PlanLeft, Balance int
	Expiry                         string // "12 expire on Mar 3, 2027"
}

func (b campaignBudget) Left() int { return b.PlanLeft + b.Balance }

func (s *Server) budget(u model.User, now time.Time) campaignBudget {
	b := campaignBudget{Limit: s.campaignLimits(u).CampaignPosts}
	if cs, ok := s.campaignStore(); ok {
		b.Used = cs.CampaignPostsSince(u.ID, monthStart(now))
	}
	b.PlanLeft = max(b.Limit-b.Used, 0)
	if u.OwnerID != "" {
		return b
	}
	if cr, ok := s.Store.(store.Credits); ok {
		if l, err := cr.GetCredits(u.ID); err == nil {
			b.Balance = l.Balance(now)
			if at, n := l.NextExpiry(now); n > 0 && at.Before(now.AddDate(0, 2, 0)) {
				b.Expiry = fmt.Sprintf("%d expire on %s", n, at.Format("Jan 2, 2006"))
			}
		}
	}
	return b
}

func (s *Server) campaignsPage(w http.ResponseWriter, r *http.Request, u model.User) {
	lim := s.campaignLimits(u)
	b := s.budget(u, time.Now())
	view := struct {
		pageData
		Limit, Used, Left, Balance, MaxPosts, AgencyPosts int
		Expiry                                            string
		Managed, CanRun                                   bool
		Campaigns                                         []campaignRow
		WhiteLabel                                        bool
		Color                                             string
		PrefillName, PrefillBrand, PrefillLinks           string
	}{pageData: s.data(r), Limit: b.Limit, Used: b.Used, Left: b.Left(), Balance: b.Balance, Expiry: b.Expiry,
		MaxPosts: campaign.MaxPosts, Managed: u.OwnerID != "", CanRun: u.OwnerID == "" && (b.Limit > 0 || b.Balance > 0),
		AgencyPosts: plans.Get("agency").CampaignPosts,
		WhiteLabel:  lim.WhiteLabel, Color: "#1D9BF0"}
	if u.Brand != nil {
		if c := campaign.SafeColor(u.Brand.Color); c != "" {
			view.Color = strings.ToLower(c)
		}
	}
	if ps, ok := s.Store.(store.Plans); ok && r.URL.Query().Get("plan") != "" {
		if p, ok, _ := ps.GetPlan(r.URL.Query().Get("plan")); ok && p.OwnerID == u.ID {
			view.PrefillName, view.PrefillBrand, view.PrefillLinks = p.Name, p.Product, p.PostLinks()
		}
	}
	if cs, ok := s.campaignStore(); ok {
		list, _ := cs.ListCampaigns(u.ID)
		for _, c := range list {
			row := campaignRow{Campaign: c}
			if c.Result != nil {
				row.Views = compactViews(c.Result.TotalViews)
			}
			view.Campaigns = append(view.Campaigns, row)
		}
	}
	switch r.URL.Query().Get("saved") {
	case "brand":
		view.Notice = "Branding saved. It shows on campaign reports and your client accounts' reports."
	case "deleted":
		view.Notice = "Campaign report deleted."
	}
	switch r.URL.Query().Get("credits") {
	case "processing":
		if st := r.URL.Query().Get("status"); st == "failed" || st == "cancelled" || st == "requires_payment_method" {
			view.Notice = "The payment didn't go through, so no credits were added. Please try again with another card, or email us."
		} else {
			view.Notice = "Thanks for your payment. Your credits show here within a minute: refresh the page if they're not here yet."
		}
	case "error":
		view.Notice = "We couldn't open checkout. Try again in a minute, or email " + s.Cfg.SupportEmail + "."
	}
	campaignsTmpl.Execute(w, view)
}

func compactViews(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fm", float64(n)/1e6)
	case n >= 10_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

func (s *Server) createCampaign(w http.ResponseWriter, r *http.Request, u model.User) {
	cs, ok := s.campaignStore()
	if !ok || u.OwnerID != "" {
		http.Redirect(w, r, "/app/campaigns", http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	name := clip(r.FormValue("name"), 80)
	if name == "" {
		name = "Campaign " + time.Now().UTC().Format("Jan 2")
	}
	entries, bad := campaign.ParseLinks(r.FormValue("links"))
	switch {
	case len(entries) == 0:
		s.message(w, r, http.StatusBadRequest, "No post links found", "Paste links like https://x.com/name/status/123..., one per line. Go back and try again.")
		return
	case len(bad) > 0:
		s.message(w, r, http.StatusBadRequest, "Some lines aren't post links",
			"Fix or remove these lines, then try again: "+strings.Join(firstN(bad, 3), " · "))
		return
	case len(entries) > campaign.MaxPosts:
		s.message(w, r, http.StatusBadRequest, "Too many posts", fmt.Sprintf("One report takes up to %d posts. Split the campaign into two reports.", campaign.MaxPosts))
		return
	}

	// Check and spend under one lock, so two quick submits can't both use the
	// last plan posts or credits.
	s.campaignMu.Lock()
	now := time.Now()
	b := s.budget(u, now)
	if b.Limit == 0 && b.Balance == 0 {
		s.campaignMu.Unlock()
		http.Redirect(w, r, "/app/campaigns", http.StatusSeeOther)
		return
	}
	if len(entries) > b.Left() {
		s.campaignMu.Unlock()
		s.message(w, r, http.StatusBadRequest, "Not enough posts left",
			fmt.Sprintf("This report has %d posts and you can analyse %d more right now. Remove some links, or buy credits on the campaign reports page.", len(entries), b.Left()))
		return
	}
	c := &campaign.Campaign{ID: newCampaignID(), OwnerID: u.ID, Name: name, Brand: clip(r.FormValue("brand"), 60),
		Entries: entries, Status: campaign.StatusRunning, CreatedAt: now.UTC()}
	if need := len(entries) - b.PlanLeft; need > 0 {
		cr, ok := s.Store.(store.Credits)
		if !ok {
			s.campaignMu.Unlock()
			http.Error(w, "credits unavailable", http.StatusInternalServerError)
			return
		}
		err := cr.UpdateCredits(u.ID, func(l *credits.Ledger) error {
			used, err := l.Spend(need, now)
			c.CreditsUsed = used
			return err
		})
		if err != nil {
			s.campaignMu.Unlock()
			s.message(w, r, http.StatusBadRequest, "Not enough credits", "Your credit balance changed. Go back, check it and try again.")
			return
		}
	}
	err := cs.SaveCampaign(c)
	if err != nil {
		store.RefundCampaign(s.Store, c, now)
	}
	s.campaignMu.Unlock()
	if err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	run := s.CampaignRun
	if run == nil && s.Runner != nil {
		run = func(ctx context.Context, id string) error { return s.Runner.RunCampaign(ctx, cs, id) }
	}
	if run != nil {
		go func(id string) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			if err := run(ctx, id); err != nil {
				s.Log.Error("campaign run", "id", id, "err", err)
			}
		}(c.ID)
	}
	http.Redirect(w, r, "/c/"+c.ID, http.StatusSeeOther)
}

func firstN(xs []string, n int) []string {
	if len(xs) > n {
		return xs[:n]
	}
	return xs
}

func (s *Server) getOwnedCampaign(r *http.Request, u model.User) (*campaign.Campaign, store.Campaigns, bool) {
	cs, ok := s.campaignStore()
	if !ok {
		return nil, nil, false
	}
	c, ok, err := cs.GetCampaign(r.PathValue("id"))
	if err != nil || !ok || c.OwnerID != u.ID {
		return nil, nil, false
	}
	return c, cs, true
}

func (s *Server) viewCampaign(w http.ResponseWriter, r *http.Request) {
	cs, ok := s.campaignStore()
	if !ok {
		http.NotFound(w, r)
		return
	}
	c, ok, err := cs.GetCampaign(r.PathValue("id"))
	if err != nil || !ok {
		http.NotFound(w, r)
		return
	}
	u, signedIn := s.currentUser(r)
	owner := signedIn && u.ID == c.OwnerID
	if !c.Shared && !owner {
		http.NotFound(w, r) // don't reveal that a private report exists
		return
	}
	page, err := campaign.Render(c, s.brandFor(c.OwnerID), s.Cfg.BaseURL)
	if err != nil {
		s.Log.Error("render campaign", "id", c.ID, "err", err)
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if owner {
		// The owner gets a small bar to share or go back; it isn't printed.
		page = []byte(strings.Replace(string(page), "<body>", "<body>"+ownerBar(c), 1))
	}
	w.Write(page)
}

func ownerBar(c *campaign.Campaign) string {
	label, state := "Turn on sharing", "Private: only you can see this."
	if c.Shared {
		label, state = "Turn off sharing", "Shared: anyone with this link can view it."
	}
	return fmt.Sprintf(`<div class="toolbar" style="max-width:860px;margin:12px auto 0;padding:0 20px;display:flex;gap:10px;align-items:center;flex-wrap:wrap;font-size:13px">`+
		`<a href="/app/campaigns">← Campaigns</a><span style="color:#5B616E">%s</span>`+
		`<form method="post" action="/c/%s/share" style="margin:0"><button type="submit">%s</button></form></div>`,
		template.HTMLEscapeString(state), template.HTMLEscapeString(c.ID), label)
}

func (s *Server) shareCampaign(w http.ResponseWriter, r *http.Request, u model.User) {
	c, cs, ok := s.getOwnedCampaign(r, u)
	if !ok {
		http.NotFound(w, r)
		return
	}
	c.Shared = !c.Shared
	if err := cs.SaveCampaign(c); err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/c/"+c.ID, http.StatusSeeOther)
}

func (s *Server) deleteCampaign(w http.ResponseWriter, r *http.Request, u model.User) {
	c, cs, ok := s.getOwnedCampaign(r, u)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if c.Status == campaign.StatusRunning && time.Since(c.CreatedAt) < 10*time.Minute {
		s.message(w, r, http.StatusConflict, "Still being made", "Wait until the report is finished, then delete it.")
		return
	}
	if c.Status == campaign.StatusRunning {
		// Never finished (e.g. the server restarted): give its credits back.
		if err := store.RefundCampaign(s.Store, c, time.Now()); err != nil {
			http.Error(w, "could not refund credits, try again", http.StatusInternalServerError)
			return
		}
	}
	if err := cs.DeleteCampaign(c.ID); err != nil {
		http.Error(w, "could not delete", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/app/campaigns?saved=deleted", http.StatusSeeOther)
}

// saveBrand stores the white-label name, colour and logo (Agency only).
func (s *Server) saveBrand(w http.ResponseWriter, r *http.Request, u model.User) {
	if !s.campaignLimits(u).WhiteLabel {
		http.Redirect(w, r, "/app/campaigns", http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxLogoBytes+16<<10)
	if err := r.ParseMultipartForm(maxLogoBytes + 16<<10); err != nil {
		s.message(w, r, http.StatusBadRequest, "Logo too big", "Use a PNG or JPG under 200 KB. Go back and try again.")
		return
	}
	if r.FormValue("clear") == "1" {
		u.Brand = nil
	} else {
		b := model.Brand{}
		if u.Brand != nil {
			b = *u.Brand
		}
		b.Name = clip(r.FormValue("brand_name"), 60)
		b.Color = campaign.SafeColor(r.FormValue("brand_color"))
		if r.FormValue("remove_logo") == "1" {
			b.Logo = ""
		}
		if f, _, err := r.FormFile("brand_logo"); err == nil {
			data, err := io.ReadAll(io.LimitReader(f, maxLogoBytes+1))
			f.Close()
			if err != nil || len(data) > maxLogoBytes {
				s.message(w, r, http.StatusBadRequest, "Logo too big", "Use a PNG or JPG under 200 KB. Go back and try again.")
				return
			}
			if len(data) > 0 {
				ct := http.DetectContentType(data) // by content, not the file name
				if ct != "image/png" && ct != "image/jpeg" {
					s.message(w, r, http.StatusBadRequest, "Logo must be PNG or JPG", "Other file types aren't accepted. Go back and try again.")
					return
				}
				b.Logo = "data:" + ct + ";base64," + base64.StdEncoding.EncodeToString(data)
			}
		}
		if b.Name == "" {
			s.message(w, r, http.StatusBadRequest, "Add a name", "Your agency or brand name is shown when there's no logo, and in the page title. Go back and add it.")
			return
		}
		u.Brand = &b
	}
	if err := s.Store.UpsertUser(u); err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/app/campaigns?saved=brand", http.StatusSeeOther)
}
