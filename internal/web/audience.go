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
.feat{background:#fff;border:1.5px solid var(--line);border-radius:14px;padding:24px}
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
@media(max-width:600px){.feats,.flow{grid-template-columns:1fr}.aud-hero{padding:36px 0 44px}.band{padding:26px}.aud-hero .ctas .btn{flex:1}}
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
  <div class="feat"><div class="ic">` + icBulb + `</div><h3>What to post next</h3><p>Post ideas built on what worked for you, plus what's working in your niche on higher plans.</p></div>
</div>
<div class="band"><div><h2>Your first report is free.</h2><p>Sign in, and we analyse your last 7 days. Read-only: we never post anything for you.</p></div>
<a class="btn" href="/auth/x/login">Get my free report</a></div>
<p class="sub">Comparing yourself with competitors, or want a Tuesday check on your week so far? See the <a href="/#pricing">Pro plan</a>.</p>
</main>` + layoutBottom))

var brandsTmpl = template.Must(template.New("brands").Parse(pageHead + audienceCSS + `
<section class="aud-hero"><div class="w">
  <span class="aud-tag">For brands and agencies</span>
  <h1>See which creators actually moved the needle.</h1>
  <p class="lede">Paste the links to your creators' posts. {{.Product}} shows what each post really did against that creator's usual reach, what people said, who's worth booking again and what a fair price looks like.</p>
  <div class="ctas"><a class="btn" href="/app/campaigns">Make a campaign report</a><a class="btn ghost" href="/#pricing">See pricing</a></div>
</div></section>
<main class="w page">
<div class="flow">
  <div class="feat"><h3>Paste your campaign posts</h3><p>One link per line, with what you paid if you want costs. Up to 20 posts per report.</p></div>
  <div class="feat"><h3>See the real result</h3><p>Views and engagement for each post, compared with that creator's usual posts, so a flop can't hide behind a big follower count.</p></div>
  <div class="feat"><h3>Worth booking again?</h3><p>A clear yes, maybe or no for every creator, with the numbers behind it.</p></div>
  <div class="feat"><h3>Know what to pay</h3><p>Cost per 1,000 views for each creator and a fair price for next time.</p></div>
</div>
<div class="feats" style="grid-template-columns:repeat(3,1fr)">
  <div class="feat"><div class="ic">` + icVoice + `</div><h3>What people said</h3><p>Replies and quote posts read for you: positive or negative, who said they'd buy, and the questions people kept asking.</p></div>
  <div class="feat"><div class="ic">` + icCheck + `</div><h3>Your brand on it</h3><p>On Agency, reports carry your logo and colours, so you can send them to clients as your own.</p></div>
  <div class="feat"><div class="ic">` + icChart + `</div><h3>Numbers you can trust</h3><p>Every number comes from X and is counted by us. AI only reads the comments; it never makes up a figure.</p></div>
</div>
<div class="band"><div><h2>Pay per post, or get posts every month.</h2><p>No subscription needed: credits from {{.PerCredit}} a post, valid 12 months. Or Pro with {{.ProPosts}} creator posts a month, or Agency with {{.AgencyPosts}} a month, your branding, and weekly reports for up to {{.Agency.L.Accounts}} accounts.</p></div>
<a class="btn" href="/#pricing">See pricing</a></div>
<p class="sub">Views, likes, replies, reposts, quotes and saves are public on X, so creators don't need to connect anything. Link clicks and sales aren't public, so they're not in the report. Replies can only be read for posts from the last 7 days.</p>
</main>` + layoutBottom))

func (s *Server) creators(w http.ResponseWriter, r *http.Request) {
	d := s.data(r)
	creatorsTmpl.Execute(w, d)
}

func (s *Server) brands(w http.ResponseWriter, r *http.Request) {
	brandsTmpl.Execute(w, struct {
		pageData
		ProPosts, AgencyPosts int
		PerCredit             string
	}{s.data(r), plans.Get("pro").CampaignPosts, plans.Get("agency").CampaignPosts, plans.Packs[len(plans.Packs)-1].PerCredit()})
}
