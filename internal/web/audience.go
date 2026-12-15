package web

import (
	"html/template"
	"net/http"

	"amplifly/internal/plans"
)

// /creators and /brands: short pages linked from the top menu.

const audienceCSS = `<style>
.aud-hero{background:var(--tint);padding:56px 0 64px;margin-bottom:8px}
.aud-hero h1{font-size:clamp(44px,7vw,92px);line-height:.98;max-width:11em;margin:10px 0 20px}
.aud-hero .lede{margin:0 0 28px}
.aud-hero .ctas{display:flex;gap:12px;flex-wrap:wrap}
.aud-tag{display:inline-block;font-size:13px;font-weight:700;background:var(--ink);color:#fff;border-radius:6px;padding:4px 10px}
.aud-tag.soon{background:var(--sky)}
.feats{display:grid;grid-template-columns:repeat(3,1fr);gap:16px;padding:56px 0 24px}
.feat{background:#fff;border:1.5px solid var(--line);border-radius:14px;padding:24px;min-width:0;overflow-wrap:anywhere}
.feat .ic{width:40px;height:40px;border-radius:10px;background:var(--tint);display:grid;place-items:center;margin-bottom:14px}
.feat .ic svg{width:22px;height:22px;stroke:var(--ink);fill:none;stroke-width:2;stroke-linecap:round;stroke-linejoin:round}
.feat p{margin:0;color:var(--sub);font-size:16px}
.flow{display:grid;grid-template-columns:repeat(4,1fr);gap:16px;padding:56px 0 24px;counter-reset:s}
.flow .feat:before{counter-increment:s;content:counter(s);font-family:var(--display);font-size:56px;line-height:.9;color:var(--sky);display:block;margin-bottom:10px}
.band{background:var(--ink);color:#fff;border-radius:16px;padding:36px;margin:40px 0;display:flex;justify-content:space-between;align-items:center;gap:24px;flex-wrap:wrap}
.band h2{font-size:clamp(32px,4vw,48px);margin:0 0 8px}.band p{margin:0;color:#C4C8D0;max-width:34em}
.band .btn{background:#fff;color:var(--ink);border-color:#fff}
.early{display:grid;grid-template-columns:.9fr 1.1fr;gap:40px;align-items:start;padding:56px 0 8px}
.early form .btn{margin-top:16px;width:100%}
@media(max-width:960px){.early{grid-template-columns:1fr;gap:16px}.feats{grid-template-columns:1fr 1fr}.flow{grid-template-columns:1fr 1fr}}
@media(max-width:600px){.feats,.flow{grid-template-columns:minmax(0,1fr)}.aud-hero{padding:36px 0 44px}.band{padding:26px}.aud-hero .ctas .btn{flex:1}}
</style>`

const icChart = `<svg viewBox="0 0 24 24"><path d="M4 19V5M4 19h16M8 15l4-4 3 3 5-6"/></svg>`
const icEye = `<svg viewBox="0 0 24 24"><path d="M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/></svg>`
const icStar = `<svg viewBox="0 0 24 24"><path d="M12 3l2.8 5.7 6.2.9-4.5 4.4 1 6.2L12 17.3 6.5 20.2l1-6.2L3 9.6l6.2-.9z"/></svg>`
const icCheck = `<svg viewBox="0 0 24 24"><path d="M4 12l5 5L20 6"/></svg>`
const icVoice = `<svg viewBox="0 0 24 24"><path d="M12 3a3 3 0 0 0-3 3v6a3 3 0 0 0 6 0V6a3 3 0 0 0-3-3z"/><path d="M5 11a7 7 0 0 0 14 0M12 18v3"/></svg>`
const icBulb = `<svg viewBox="0 0 24 24"><path d="M9 18h6M10 21h4M12 3a6 6 0 0 0-4 10.5c.7.7 1 1.5 1 2.5h6c0-1 .3-1.8 1-2.5A6 6 0 0 0 12 3z"/></svg>`

var creatorsTmpl = template.Must(template.New("creators").Parse(pageHead + audienceCSS + `
<section class="aud-hero"><div class="w">
  <span class="aud-tag">For creators</span>
  <h1>Know exactly what grows your account.</h1>
  <p class="lede">Every Friday you get a short report on your last week of posts and replies: your real numbers, why your best posts worked, what to stop doing and what to post next.</p>
  <div class="ctas"><a class="btn" href="/auth/x/login">Get my free report</a><a class="btn ghost" href="/sample">See a sample report</a></div>
</div></section>
<main class="w page">
<div class="feats">
  <div class="feat"><div class="ic">` + icChart + `</div><h3>Your real numbers</h3><p>Impressions, engagement, profile clicks and follows, straight from the platform, compared with last week.</p></div>
  <div class="feat"><div class="ic">` + icEye + `</div><h3>Numbers your analytics won't show</h3><p>Hit rate, how much your top post carried the week, saves and shares per 1,000 views, and whether replies or posts bring you followers.</p></div>
  <div class="feat"><div class="ic">` + icStar + `</div><h3>Why your best posts worked</h3><p>Format, length, timing and topic, so you can repeat it on purpose.</p></div>
  <div class="feat"><div class="ic">` + icCheck + `</div><h3>Do and don't</h3><p>Plain advice tied to your own numbers, like which reply habits get no reach at all.</p></div>
  <div class="feat"><div class="ic">` + icVoice + `</div><h3>Tone check</h3><p>Whether your posts sound like you, or like generic AI filler people scroll past.</p></div>
  <div class="feat"><div class="ic">` + icBulb + `</div><h3>Posts ready to go</h3><p>On Creator: 5 posts a week written in your voice from what worked for you, aimed at nearby topics. Tap once to post on X.</p></div>
</div>
<div class="band"><div><h2>Your first report is free.</h2><p>Sign in, and we analyse your last 7 days. Read-only: we never post anything for you.</p></div>
<a class="btn" href="/auth/x/login">Get my free report</a></div>
</main>` + layoutBottom))

var brandsTmpl = template.Must(template.New("brands").Parse(pageHead + audienceCSS + `
<section class="aud-hero"><div class="w">
  <span class="aud-tag">For SaaS, startups and agencies</span>
  <h1>Your X launch, run like an agency would. Without the agency fee.</h1>
  <p class="lede">Find creators with real reach, pay them a fair price, track every post and click, and know exactly who to book again. One place, pay per use.</p>
  <div class="ctas"><a class="btn" href="/auth/x/login?brand=1">Find creators free</a><a class="btn ghost" href="/#pricing">See pricing</a></div>
</div></section>
<main class="w page">
<div class="flow">
  <div class="feat"><h3>1. Find creators</h3><p>Type your niche. We search X, read each candidate's latest posts, and rank them by real views, engagement, consistency and fit. About 2 minutes.</p></div>
  <div class="feat"><h3>2. Vet and price</h3><p>Warnings for bought followers, engagement groups and sponsored posts that flopped, and a fair price from their typical views.</p></div>
  <div class="feat"><h3>3. Run the campaign</h3><p>Brief and budget, outreach messages ready to send, deal status and fees, and a tracking link for each creator with clicks counted.</p></div>
  <div class="feat"><h3>4. Measure and rebook</h3><p>Each creator's real result against their usual reach, what people said, cost per 1,000 views, and who's worth booking again.</p></div>
</div>
<div class="feats" style="grid-template-columns:repeat(3,1fr)">
  <div class="feat"><div class="ic">` + icVoice + `</div><h3>Launch reports</h3><p>Paste your launch post: every quote measured, who carried it, and how much extra reach quotes added.</p></div>
  <div class="feat"><div class="ic">` + icCheck + `</div><h3>For agencies</h3><p>Your logo and colours on every report, client accounts with weekly reports, and pay-as-you-go credits across clients.</p></div>
  <div class="feat"><div class="ic">` + icChart + `</div><h3>Numbers you can trust</h3><p>Every number comes from public X data and is counted by code. AI only writes words; it never makes up a figure.</p></div>
</div>
<div class="band"><div><h2>No subscription. Pay per use.</h2><p>Your first creator search is free. After that: credits from {{.PerCredit}}, valid 12 months. A shortlist is 1 credit, a launch report 3, a campaign report 1 per creator post. Campaign workspaces and outreach messages are free.</p></div>
<a class="btn" href="/#pricing">See pricing</a></div>
<p class="sub">We never post or send messages for you: X doesn't allow automated DMs, so you send outreach yourself in one tap. Creators don't need to connect anything.</p>
</main>` + layoutBottom))

func (s *Server) creators(w http.ResponseWriter, r *http.Request) {
	d := s.data(r)
	creatorsTmpl.Execute(w, d)
}

func (s *Server) brands(w http.ResponseWriter, r *http.Request) {
	brandsTmpl.Execute(w, struct {
		pageData
		AgencyPosts int
		PerCredit   string
	}{s.data(r), plans.Get("agency").CampaignPosts, plans.Packs[len(plans.Packs)-1].PerCredit()})
}
