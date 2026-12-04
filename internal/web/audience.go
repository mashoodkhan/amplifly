package web

import (
	"html/template"
	"net/http"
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
  <span class="aud-tag soon">For brands · coming soon</span>
  <h1>See which creators actually moved the needle.</h1>
  <p class="lede">You pay creators to post about your launch. {{.Product}} will show you what each post really did, who is worth booking again, and what a fair price looks like next time.</p>
  <div class="ctas"><a class="btn" href="#early-access">Get early access</a><a class="btn ghost" href="/#pricing">See the Agency plan</a></div>
</div></section>
<main class="w page">
<div class="flow">
  <div class="feat"><h3>Paste your campaign posts</h3><p>Drop in the links to every creator post from your launch.</p></div>
  <div class="feat"><h3>See the real result</h3><p>Views, quotes and replies for each post, and what people actually said about you.</p></div>
  <div class="feat"><h3>Worth booking again?</h3><p>Each creator scored on real reach and reactions, not follower count.</p></div>
  <div class="feat"><h3>Know what to pay</h3><p>A fair price suggestion per creator, based on what their posts delivered.</p></div>
</div>
<section id="early-access" class="early">
  <div><h2>Get early access</h2><p class="sub">Brand campaign reports open to a small group first. Tell us where to reach you.</p></div>
  <form method="post" action="/waitlist" class="card">
    <input type="hidden" name="kind" value="brand">
    <label for="email">Work email</label><input id="email" name="email" type="email" autocomplete="email" required maxlength="254" placeholder="you@brand.com">
    <label for="company">Brand or company</label><input id="company" name="company" maxlength="100" autocomplete="organization">
    <label for="note">What do you want to measure? <span class="sub">(optional)</span></label><input id="note" name="note" maxlength="300" placeholder="e.g. our launch with 6 creators on X">
    <div style="position:absolute;left:-9999px" aria-hidden="true"><input name="website" tabindex="-1" autocomplete="off"></div>
    <button class="btn" type="submit">Request early access</button>
  </form>
</section>
<div class="band"><div><h2>Need reports for your brand today?</h2><p>The Agency plan covers {{with .Agency}}up to {{.L.Accounts}} accounts{{else}}several accounts{{end}}, your brand's and your creators', with a full report for each every Friday.</p></div>
<a class="btn" href="/#pricing">See the Agency plan</a></div>
</main>` + layoutBottom))

func (s *Server) creators(w http.ResponseWriter, r *http.Request) {
	d := s.data(r)
	creatorsTmpl.Execute(w, d)
}

func (s *Server) brands(w http.ResponseWriter, r *http.Request) {
	d := s.data(r)
	brandsTmpl.Execute(w, d)
}
