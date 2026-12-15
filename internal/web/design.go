package web

import "html/template"

// Site look: "the Friday drop". A pale-sky hero with a tall poster headline
// (Anton) next to a stack of weekly report cards, quiet DM Sans body text
// everywhere else. Colors come from the logo: ink #0F1419 and sky #1D9BF0. Fonts are self-hosted (internal/web/assets/fonts, OFL).

const baseCSS = `
@font-face{font-family:"Anton";src:url(/fonts/anton.woff) format("woff");font-display:swap}
@font-face{font-family:"DM Sans";src:url(/fonts/dmsans.woff) format("woff");font-weight:100 1000;font-display:swap}
:root{--ink:#0F1419;--paper:#FFFFFF;--tint:#E6F4FE;--mark:#9FD5FA;--fog:#F0F2F4;--sky:#1D9BF0;--up:#0E9F6E;--down:#E5484D;--sub:#5B616E;--line:#E3E5E9;
--display:"Anton","Arial Narrow",Impact,sans-serif;--body:"DM Sans",system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;
--text:var(--ink);--good:var(--up);--bad:var(--down);--accent:var(--ink)}
*{box-sizing:border-box}
body{margin:0;font:17px/1.55 var(--body);color:var(--ink);background:var(--paper);-webkit-font-smoothing:antialiased}
a{color:inherit;text-decoration:underline;text-decoration-thickness:1.5px;text-underline-offset:3px}
a:hover{text-decoration-color:var(--sky)}
:focus-visible{outline:3px solid var(--sky);outline-offset:2px}
.w{max-width:1120px;margin:0 auto;padding:0 24px}
.page{padding-bottom:40px}

/* top bar */
.top nav{display:flex;justify-content:space-between;align-items:center;padding:20px 0;gap:16px}
.logo{display:flex;align-items:center;gap:10px;font-weight:800;font-size:19px;letter-spacing:-.01em;text-decoration:none}
.navlinks{display:flex;align-items:center;gap:22px;font-size:15px;font-weight:600}
.navlinks a{text-decoration:none}.navlinks a:hover{text-decoration:underline}
.home .top{background:var(--tint)}

/* type */
h1,h2{font-family:var(--display);font-weight:400;letter-spacing:.003em;margin:0}
h1{font-size:clamp(50px,8vw,108px);line-height:.92}
h2{font-size:clamp(38px,4.8vw,60px);line-height:.98;margin-bottom:14px}
h3{font-size:19px;line-height:1.3;margin:0 0 6px;font-weight:700;letter-spacing:-.01em}
.sub{color:var(--sub)}
.lede{font-size:clamp(18px,1.6vw,21px);line-height:1.5;max-width:34em}
.small{font-size:14px}

/* buttons */
.btn{display:inline-flex;align-items:center;justify-content:center;white-space:nowrap;background:var(--ink);color:#fff;padding:13px 22px;border-radius:10px;
border:2px solid var(--ink);cursor:pointer;font:inherit;font-size:16px;font-weight:700;text-decoration:none;transition:transform .12s ease}
.btn:hover{transform:translateY(-1px);text-decoration:none}.btn:active{transform:translateY(0)}
.btn.ghost{background:transparent;color:var(--ink)}
.btn.small{padding:7px 14px;font-size:14px;border-radius:8px}

/* shared blocks (dashboard, legal, checker) */
section{padding:40px 0}
.card{background:#fff;border:1px solid var(--line);border-radius:14px;padding:24px}
.grid{display:grid;gap:16px}.g3{grid-template-columns:repeat(3,1fr)}.g4{grid-template-columns:repeat(4,1fr)}
.price{font-family:var(--display);font-size:46px;line-height:1;font-weight:400}.price small{font-family:var(--body);font-size:15px;color:var(--sub);margin-left:4px}
ul.ticks{list-style:none;padding:0;margin:16px 0}ul.ticks li{padding:5px 0 5px 26px;position:relative;font-size:15px;line-height:1.45}
ul.ticks li:before{content:"✓";position:absolute;left:2px;font-weight:800;color:var(--sky)}
ul.ticks li.no{color:var(--sub)}ul.ticks li.no:before{content:"–"}
.pop{background:var(--tint);border-color:var(--sky)}
.tag{display:inline-block;font-size:13px;font-weight:700;background:var(--ink);color:#fff;border-radius:6px;padding:3px 9px;margin-bottom:10px}
.notice{background:var(--tint);border:1px solid #A9D8F8;padding:12px 16px;border-radius:10px;margin:14px 0}
.legal{max-width:720px}.legal h1{font-size:clamp(44px,6vw,72px);margin:10px 0 6px}.legal h2{font-family:var(--body);font-weight:700;font-size:21px;letter-spacing:-.01em;margin:30px 0 8px;line-height:1.3}
.legal p,.legal li{color:#2B2F38}
input,select,textarea{width:100%;padding:11px 13px;border:1.5px solid #C9CDD4;border-radius:10px;font:inherit;background:#fff}
textarea{resize:vertical;line-height:1.5;font-size:14px}
input:focus,textarea:focus{border-color:var(--ink);outline:none}
label{display:block;font-size:14px;color:var(--sub);margin:14px 0 5px}

/* footer */
footer.site{border-top:1px solid var(--line);padding:28px 0 48px;color:var(--sub);font-size:14px}
footer.site nav{display:flex;flex-wrap:wrap;gap:8px 20px;margin-bottom:10px}
footer.site a{text-decoration:none}footer.site a:hover{text-decoration:underline}

/* mobile menu */
.menu{display:none;position:relative}
.top .menu{border:0;padding:0}
.menu summary{list-style:none;cursor:pointer;display:flex;align-items:center;gap:8px;font-weight:700;font-size:15px;padding:7px 12px;border:1.5px solid var(--ink);border-radius:8px;background:#fff}
.menu summary::-webkit-details-marker{display:none}
.top .menu summary:after{content:none}
.burger{display:grid;gap:3px}.burger i{display:block;width:16px;height:2px;background:var(--ink);border-radius:2px}
.menu-panel{position:absolute;right:0;top:calc(100% + 10px);z-index:50;min-width:240px;background:#fff;border:1.5px solid var(--ink);border-radius:14px;padding:8px;box-shadow:0 18px 40px -18px rgba(15,40,70,.45)}
.menu-panel a{display:block;padding:12px 14px;border-radius:8px;text-decoration:none;font-weight:600;font-size:16px}
.menu-panel a:hover{background:var(--tint)}
.menu-panel .btn{display:flex;margin-top:6px;color:#fff}
.packrow{display:grid;grid-template-columns:repeat(4,1fr);gap:10px}
.pack{border:1.5px solid var(--line);border-radius:10px;padding:14px;display:flex;flex-direction:column;gap:4px}
.pack .price{margin:2px 0}.pack form,.pack a.btn{margin-top:8px}
@media(max-width:560px){.packrow{grid-template-columns:1fr 1fr}}
@media(max-width:860px){.g3,.g4{grid-template-columns:1fr}.navlinks .opt{display:none}.menu{display:block}.navlinks{gap:10px}}
@media(max-width:440px){.navlinks .cta{display:none}.w{padding:0 18px}}
@media(prefers-reduced-motion:reduce){*{animation:none!important;transition:none!important}}
`

const pageHead = `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{block "title" .}}{{.Product}}: creator campaigns on X that pay off{{end}}</title>
<meta name="description" content="Find X creators with real reach, pay a fair price, track every post and click, and know who to book again. Plus a weekly report for creators.">
<link rel="icon" href="/favicon.svg" type="image/svg+xml"><link rel="apple-touch-icon" href="/apple-touch-icon.png">
<link rel="preload" href="/fonts/anton.woff" as="font" type="font/woff" crossorigin>
<style>` + baseCSS + `</style></head><body class="{{.BodyClass}}">
<header class="top"><div class="w"><nav>
<a class="logo" href="/"><img src="/favicon.svg" alt="" width="30" height="30">{{.Product}}</a>
<div class="navlinks"><a href="/brands" class="opt">For brands</a><a href="/creators" class="opt">For creators</a><a href="/#pricing" class="opt">Pricing</a>
{{if .User}}<a class="btn small cta" href="/app">Your reports</a>{{else}}<a class="btn small cta" href="/login">Sign in</a>{{end}}
<details class="menu"><summary aria-label="Open menu"><span class="burger" aria-hidden="true"><i></i><i></i><i></i></span>Menu</summary>
<div class="menu-panel"><a href="/brands">For brands</a><a href="/creators">For creators</a><a href="/#pricing">Pricing</a><a href="/sample">Sample report</a>{{if .CheckerOn}}<a href="/check">Check an account</a>{{end}}
{{if .User}}<a class="btn" href="/app">Your reports</a>{{else}}<a class="btn" href="/login">Sign in</a>{{end}}</div></details></div>
</nav></div></header>`

const layoutTop = pageHead + `<main class="w page">`

const layoutBottom = `</main>
<footer class="site"><div class="w"><nav>{{if .CheckerOn}}<a href="/check">Free account checker</a>{{end}}<a href="/sample">Sample report</a><a href="/#pricing">Pricing</a><a href="/privacy">Privacy</a><a href="/terms">Terms</a><a href="mailto:{{.Support}}">Support</a></nav>
<div>© {{.Year}} {{.LegalName}}. {{.Product}} is not affiliated with X Corp. or xAI.</div></div></footer>
<script>try{var tz=Intl.DateTimeFormat().resolvedOptions().timeZone;document.querySelectorAll('a[href^="/auth/x/login"]').forEach(function(a){a.href+=(a.href.indexOf('?')<0?'?':'&')+'tz='+encodeURIComponent(tz)})}catch(e){}</script>
</body></html>`

const pricingBlock = `
<div class="plan agency" id="agency">
  <div><span class="tag">For brands, startups and agencies</span><h3>Campaigns</h3><div class="price">Pay as you go</div><p class="sub small">No subscription. Buy credits, use them for any campaign or client. Credits last 12 months.</p></div>
  <ul class="ticks"><li>Creator search: ranked shortlist with real reach, warnings and fair prices: <b>1 credit</b> for 20 creators, up to 200 creators for 7 credits (your first search is free)</li><li>Campaign workspace, outreach messages and tracking links: <b>free</b></li><li>Launch report, every quote of your launch post measured: <b>{{.Rates.Launch}} credits</b> (up to {{.Rates.LaunchQuotes}} quotes)</li><li>Campaign report: <b>{{.Rates.Campaign}} credit</b> per creator post</li><li>Agencies: your logo and colours on every report, up to {{.Rates.Accounts}} client accounts with weekly reports at <b>{{.Rates.Weekly}} credits</b> a week</li></ul>
  <div>{{if $.User}}{{if not $.User.OwnerID}}{{if eq $.User.Plan "agency"}}<a class="btn" href="/app">Agency mode is on</a>{{else}}<form method="post" action="/app/agency/start"><button class="btn">Switch on agency mode</button></form>{{end}}{{end}}
    {{else}}<a class="btn" href="/auth/x/login?brand=1">Find creators free</a> <a class="btn ghost" href="/auth/x/login?agency=1">Start as an agency</a>{{end}}</div>
</div>
<div class="plan packs" id="credits">
  <div><span class="tag">Credits</span><h3>Credit packs</h3><p class="sub small">Use them for creator searches, launch reports and campaign reports. A report that fails gives its credits back.</p></div>
  <div class="packrow">{{range .Packs}}<div class="pack"><b>{{.Credits}} credits</b><div class="price">${{.PriceUSD}}</div><span class="sub small">{{.PerCredit}} a credit</span>
    {{if $.User}}{{if and $.PacksOn (not $.User.OwnerID)}}<form method="post" action="/billing/credits"><button class="btn ghost small" name="pack" value="{{.Key}}">Buy {{.Credits}} credits</button></form>{{end}}
    {{else}}<a class="btn ghost small" href="/auth/x/login">Sign in to buy</a>{{end}}</div>{{end}}</div>
</div>
<h3 class="for-creators">For creators: your weekly report</h3>
<div class="plans">
  <div class="plan"><h3>Free</h3><div class="price">$0</div><p class="sub small">One report, to see what it can do</p>
    <ul class="ticks"><li>Your last 7 days, fully analysed</li><li>What worked and what to avoid</li><li>Charts and tone check</li><li class="no">Ready-to-post posts</li><li class="no">Weekly reports</li></ul>
    {{if not .User}}<a class="btn ghost" href="/auth/x/login">Get my free report</a>{{end}}</div>
  {{range .Plans}}
  <div class="plan{{if .Popular}} pop{{end}}">{{if .Popular}}<span class="tag">Recommended</span>{{end}}<h3>{{.Name}}</h3>
    <div class="price">${{.Monthly}}<small>a month</small></div><p class="sub small">or ${{.Year}} a year, 2 months free</p>
    <ul class="ticks">
      <li>Report every Friday</li>
      <li>What worked and what to avoid</li>
      <li>Up to {{.L.OriginalCap}} posts and {{.L.ReplyCap}} replies a week</li>
      <li>Week-over-week changes and tone check</li>
      <li {{if not .L.Ideas}}class="no"{{end}}>{{if .L.Ideas}}{{.L.Ideas}} ready-to-post posts every week, in your voice{{else}}Ready-to-post posts{{end}}</li>
      <li {{if not .L.NicheTrends}}class="no"{{end}}>What's working in your niche</li>
      <li {{if not .L.FullReplyStats}}class="no"{{end}}>Full reply analysis</li>
      <li {{if not .L.AlgoUpdates}}class="no"{{end}}>How X's algorithm ranks posts, and an email when X changes it</li>
    </ul>
    {{if $.User}}{{if $.Billing}}<form method="post" action="/billing/checkout"><input type="hidden" name="plan" value="{{.Key}}">
      <button class="btn" name="interval" value="month">Choose {{.Name}}</button>
      <button class="btn ghost small" name="interval" value="year" style="margin-top:8px">Pay yearly</button></form>{{end}}
    {{else}}<a class="btn{{if not .Popular}} ghost{{end}}" href="/auth/x/login?plan={{.Key}}">Start with {{.Name}}</a>{{end}}
  </div>{{end}}
</div>`

// Landing-only styles.
const homeCSS = `<style>
.hero{position:relative;background:var(--tint);padding:28px 0 0;overflow:hidden;isolation:isolate}
.hero:before{content:"";position:absolute;inset:0;z-index:-2;
 background:radial-gradient(circle,rgba(15,20,25,.13) 1.2px,transparent 1.4px) 0 0/22px 22px;
 -webkit-mask-image:radial-gradient(ellipse 80% 70% at 70% 40%,#000 30%,transparent 75%);mask-image:radial-gradient(ellipse 80% 70% at 70% 40%,#000 30%,transparent 75%)}
.glow{position:absolute;z-index:-2;border-radius:50%;filter:blur(60px);opacity:.55;pointer-events:none}
.glow.a{width:520px;height:520px;background:#8CCBF7;right:-120px;top:-140px;animation:driftA 18s ease-in-out infinite alternate}
.glow.b{width:420px;height:420px;background:#C9E7FC;left:-140px;bottom:-200px;animation:driftB 22s ease-in-out infinite alternate}
@keyframes driftA{to{transform:translate(-80px,60px) scale(1.08)}}
@keyframes driftB{to{transform:translate(90px,-50px) scale(1.1)}}
.growth{position:absolute;left:0;right:0;bottom:0;width:100%;height:62%;z-index:-1;pointer-events:none}
.growth .line{fill:none;stroke:var(--sky);stroke-width:3;stroke-linecap:round;stroke-linejoin:round;stroke-dasharray:2400;stroke-dashoffset:0;animation:draw 2.6s cubic-bezier(.5,0,.2,1) .3s backwards;opacity:.55}
.growth .area{fill:url(#gfill);animation:fadeIn 1.2s ease 2.2s backwards}
.growth .dot{fill:var(--sky);animation:fadeIn .4s ease 2.8s backwards}
.growth .ping{fill:none;stroke:var(--sky);stroke-width:2;opacity:0;transform-origin:center;transform-box:fill-box;animation:ping 2.4s ease-out 3s infinite}
@keyframes draw{from{stroke-dashoffset:2400}}
@keyframes fadeIn{from{opacity:0}}
@keyframes ping{0%{opacity:.7;transform:scale(.6)}100%{opacity:0;transform:scale(2.6)}}
.hero .w{display:grid;grid-template-columns:1.08fr .92fr;gap:40px;align-items:end}
.hero-copy{padding:24px 0 72px}
.hero h1{margin-bottom:24px;font-size:clamp(46px,6.4vw,90px);line-height:.96}
.hero .lede{margin:0 0 30px}
.hero .ctas{display:flex;gap:12px;flex-wrap:wrap;margin-bottom:22px}
.hero .fine{font-size:14px;color:var(--sub)}

/* the stack of Friday reports */
.stack{position:relative;height:560px;align-self:stretch}
.chip{position:absolute;z-index:3;display:flex;align-items:center;gap:8px;background:#fff;border:1.5px solid var(--ink);border-radius:999px;padding:8px 14px 8px 10px;font-size:14px;font-weight:700;white-space:nowrap;box-shadow:0 10px 24px -12px rgba(15,40,70,.45);animation:pop .5s cubic-bezier(.2,1.4,.4,1) backwards,bob 5s ease-in-out infinite}
.chip i{width:22px;height:22px;border-radius:50%;display:grid;place-items:center;font-style:normal;font-size:12px;color:#fff;background:var(--sky)}
.chip i.g{background:var(--up)}.chip i.k{background:var(--ink)}
.chip.c1{left:-18%;top:330px;animation-delay:1.4s,2s}
.chip.c2{right:-6%;top:4px;animation-delay:1.9s,2.6s}
.chip.c3{right:-8%;top:640px;animation-delay:2.4s,3.1s}
@keyframes pop{from{opacity:0;transform:translateY(10px) scale(.85)}to{opacity:1;transform:none}}
@keyframes bob{0%,100%{translate:0 0}50%{translate:0 -7px}}

/* ticker */
.ticker{background:var(--ink);color:#fff;overflow:hidden;white-space:nowrap;padding:16px 0;font-weight:600;font-size:16px}
.ticker .track{display:inline-flex;gap:44px;padding-left:44px;animation:scroll 48s linear infinite}
.ticker:hover .track{animation-play-state:paused}
.ticker span{display:inline-block}
.ticker b{color:var(--sky);font-weight:700}
.ticker span:before{content:"";display:inline-block;width:7px;height:7px;border-radius:50%;background:var(--sky);margin-right:12px;vertical-align:middle}
@keyframes scroll{to{transform:translateX(-50%)}}
.sheet{position:absolute;left:50%;width:min(420px,92%);background:#fff;border-radius:14px;border:1.5px solid var(--ink);padding:22px 24px;box-shadow:0 18px 40px -18px rgba(15,40,70,.35)}
.sheet.back2{top:70px;transform:translateX(-46%) rotate(6deg);opacity:.6;height:440px}
.sheet.back1{top:52px;transform:translateX(-52%) rotate(2.2deg);opacity:.85;height:460px}
.sheet.front{top:30px;transform:translateX(-50%) rotate(-2.5deg);animation:drop .7s cubic-bezier(.2,.9,.25,1.15) .15s backwards}
@keyframes drop{from{transform:translateX(-50%) translateY(-60px) rotate(-9deg);opacity:0}to{transform:translateX(-50%) rotate(-2.5deg);opacity:1}}
.sheet .stub{position:absolute;bottom:18px;left:24px;font-size:13px;color:var(--sub)}
.r-head{display:flex;justify-content:space-between;align-items:flex-start;margin-bottom:16px}
.r-head b{display:block;font-size:15px}.r-head span{font-size:13px;color:var(--sub)}
.r-big{font-family:var(--display);font-size:64px;line-height:1;display:flex;align-items:baseline;gap:12px}
.r-big .mark{background:linear-gradient(transparent 58%,var(--mark) 58%,var(--mark) 92%,transparent 92%);padding:0 4px;margin-left:-4px}
.r-big small{font-family:var(--body);font-size:15px;font-weight:700;color:var(--up)}
.r-label{font-size:13px;color:var(--sub);margin:2px 0 16px}
.r-row{display:grid;grid-template-columns:repeat(3,1fr);gap:8px;border-top:1px solid var(--line);border-bottom:1px solid var(--line);padding:10px 0;margin-bottom:14px}
.r-row div{font-size:12px;color:var(--sub)}.r-row b{display:block;font-size:17px;color:var(--ink)}
.bars{display:flex;align-items:flex-end;gap:6px;height:64px;margin-bottom:6px}
.bars i{flex:1;background:var(--sky);border-radius:3px 3px 0 0;display:block;transform-origin:bottom;animation:grow .7s cubic-bezier(.2,.9,.3,1.2) both}
.bars i:nth-child(1){animation-delay:.75s}.bars i:nth-child(2){animation-delay:.82s}.bars i:nth-child(3){animation-delay:.89s}.bars i:nth-child(4){animation-delay:.96s}.bars i:nth-child(5){animation-delay:1.03s}.bars i:nth-child(6){animation-delay:1.1s}.bars i:nth-child(7){animation-delay:1.17s}
@keyframes grow{from{transform:scaleY(0)}}
.bars i.lo{background:#BFD9F2}
.days{display:flex;gap:6px;font-size:11px;color:var(--sub);margin-bottom:14px}.days span{flex:1;text-align:center}
.r-post{background:var(--fog);border-radius:10px;padding:10px 12px;font-size:13.5px;margin-bottom:12px}
.r-post p{margin:0 0 4px;line-height:1.4}.r-post span{color:var(--sub);font-size:12px}
.sl-row{display:grid;grid-template-columns:minmax(0,1.1fr) minmax(0,1.3fr) auto;gap:8px;align-items:center;font-size:13.5px;padding:9px 0;border-top:1px solid var(--line)}
.sl-row span{color:var(--sub);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.sl-row em{font-style:normal;font-weight:800}.sl-row.warn span,.sl-row.warn em{color:#b54708}
.for-creators{margin:34px 0 12px;font-size:20px}
.creators-note{display:flex;gap:18px;align-items:center;justify-content:space-between;flex-wrap:wrap;border:1.5px solid var(--line);border-radius:16px;padding:22px;margin:10px 0 40px;background:#fff}
.creators-note h3{margin:0 0 4px}.creators-note p{margin:0;max-width:60ch}
.r-do{font-size:13.5px;line-height:1.45}.r-do p{margin:0 0 6px;padding-left:18px;position:relative}
.r-do .y:before{content:"✓";position:absolute;left:0;color:var(--up);font-weight:800}
.r-do .n:before{content:"×";position:absolute;left:1px;color:var(--down);font-weight:800}

/* what's inside */
.inside{display:grid;grid-template-columns:.9fr 1.1fr;gap:56px;padding:96px 0 72px}
.inside .intro{position:sticky;top:24px;align-self:start}
.rows{border-top:2px solid var(--ink)}
.rowi{display:grid;grid-template-columns:1fr auto;gap:8px 24px;padding:22px 0;border-bottom:1px solid var(--line)}
.rowi p{margin:0;color:var(--sub);grid-column:1}
.rowi h3{grid-column:1}
.proof{grid-column:2;grid-row:1/span 2;align-self:center;font-size:14px;font-weight:700;background:var(--fog);border-radius:8px;padding:7px 11px;white-space:nowrap}
.proof .up{color:var(--up)}

/* how it works: a real sequence */
.steps{display:grid;grid-template-columns:repeat(3,1fr);gap:28px;padding:8px 0 96px}
.step .n{font-family:var(--display);font-size:72px;line-height:.9;display:block;margin-bottom:12px;color:var(--sky)}
.step p{margin:0;color:var(--sub)}

/* accuracy */
.truth{background:var(--ink);color:#fff;padding:96px 0}
.truth h2{font-size:clamp(44px,6.4vw,86px);line-height:.95;max-width:12em;margin-bottom:26px}
.truth p{color:#C4C8D0;max-width:38em;font-size:18px;margin:0}

/* pricing */
.pricing{background:var(--fog);padding:96px 0}
.pricing .head{margin-bottom:28px}
.pricing .head p{margin:0}.pricing .head h2{margin:0 0 8px}
.plans{display:grid;grid-template-columns:repeat(4,1fr);gap:14px;padding-top:14px}
.plan{position:relative;background:#fff;border-radius:14px;padding:24px;display:flex;flex-direction:column;border:1.5px solid transparent}
.plan.pop .tag{position:absolute;top:-13px;left:22px;margin:0}
.plan ul.ticks{flex:1}
.plan.pop{background:var(--tint);border-color:var(--sky)}
.plan.pop .tag{background:var(--sky)}
.plan.agency{margin-top:14px;display:grid;grid-template-columns:1fr 1.4fr auto;gap:28px;align-items:center;border-color:var(--ink)}
.plan.agency ul.ticks{margin:0}
.plan.packs{margin-top:14px;display:grid;grid-template-columns:1fr 2fr;gap:28px;align-items:center}

/* questions */
.faq{display:grid;grid-template-columns:.9fr 1.1fr;gap:56px;padding:96px 0}
details{border-bottom:1px solid var(--line);padding:18px 0}
details:first-of-type{border-top:2px solid var(--ink)}
summary{cursor:pointer;font-weight:700;font-size:18px;list-style:none;display:flex;justify-content:space-between;gap:16px}
summary::-webkit-details-marker{display:none}
summary:after{content:"+";font-size:28px;font-weight:300;line-height:.8;transition:transform .2s ease}
details[open] summary:after{transform:rotate(45deg)}
details p{color:var(--sub);margin:10px 0 0;max-width:36em}

/* last call */
.last{background:var(--sky);padding:80px 0}
.last .w{display:flex;justify-content:space-between;align-items:center;gap:24px;flex-wrap:wrap}
.last h2{margin:0}

@media(max-width:960px){
 .hero .w,.inside,.faq{grid-template-columns:1fr}
 .hero-copy{padding-bottom:8px}.stack{height:500px}
 .inside .intro{position:static}
 .plans{grid-template-columns:1fr 1fr}
 .plan.agency,.plan.packs{grid-template-columns:1fr}
 .steps{grid-template-columns:1fr;gap:22px}
}
@media(max-width:560px){.chip.c2{right:0}.chip.c1{left:0;top:300px}.chip.c3{right:0}.plans{grid-template-columns:1fr}.stack{height:640px}.sheet.back2{display:none}.r-big{font-size:52px}}
</style>`

var landingTmpl = template.Must(template.New("landing").Parse(pageHead + homeCSS + `
<main>
<section class="hero"><span class="glow a"></span><span class="glow b"></span>
<svg class="growth" viewBox="0 0 1440 400" preserveAspectRatio="none" aria-hidden="true">
  <defs><linearGradient id="gfill" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#1D9BF0" stop-opacity=".18"/><stop offset="1" stop-color="#1D9BF0" stop-opacity="0"/></linearGradient></defs>
  <path class="area" d="M0 388 L120 380 L240 384 L360 372 L480 378 L600 362 L720 350 L840 290 L960 300 L1080 200 L1200 214 L1320 110 L1440 60 L1440 400 L0 400 Z"/>
  <path class="line" d="M0 388 L120 380 L240 384 L360 372 L480 378 L600 362 L720 350 L840 290 L960 300 L1080 200 L1200 214 L1320 110 L1440 60"/>
  <circle class="dot" cx="1320" cy="110" r="7"/><circle class="ping" cx="1320" cy="110" r="7"/>
</svg>
<div class="w">
  <div class="hero-copy">
    {{with .Notice}}<div class="notice">{{.}}</div>{{end}}
    <h1>Run X creator campaigns that actually pay off.</h1>
    <p class="lede">Find creators with real reach in your niche, pay a fair price, track every post and click, and know exactly who to book again. Built for SaaS and startup launches on X.</p>
    <div class="ctas"><a class="btn" href="/auth/x/login?brand=1">Find creators free</a><a class="btn ghost" href="/brands">How it works</a></div>
    <p class="fine">Your first creator search is free. No subscription: pay per campaign with credits.</p>
  </div>
  <div class="stack" aria-hidden="true">
    <div class="chip c1"><i>▲</i>3.1× views per $</div>
    <div class="chip c2"><i class="g">✓</i>12 creators vetted</div>
    <div class="chip c3"><i class="k">!</i>2 fake-reach accounts flagged</div>
    <div class="sheet back2"><span class="stub">Launch report</span></div>
    <div class="sheet back1"><span class="stub">Campaign</span></div>
    <div class="sheet front">
      <div class="r-head"><div><b>Creator shortlist</b><span>ai coding tools</span></div><span>20 creators</span></div>
      <div class="sl-row"><b>@devsarah</b><span>18.4k typical views</span><em>$110–275</em></div>
      <div class="sl-row"><b>@buildwithraj</b><span>9.2k typical views</span><em>$55–140</em></div>
      <div class="sl-row"><b>@aitoolsdaily</b><span>6.1k typical views</span><em>$35–90</em></div>
      <div class="sl-row warn"><b>@growthguru</b><span>⚠ posts reach 0.4% of 210k followers</span><em>skip</em></div>
      <div class="r-label" style="margin-top:12px">Fair price = their real views × $6–15 per 1,000</div>
      <div class="r-do"><p class="y">@devsarah: 4 posts on AI coding this month, 3.9% engagement.</p><p class="n">@growthguru: last sponsored post got under half their usual views.</p></div>
    </div>
  </div>
</div></section>

<div class="ticker" aria-hidden="true"><div class="track">
  {{range $i := .TickerTimes}}<span><b>20</b> vetted creators in 2 minutes</span><span>Fair price from <b>real views</b>, not followers</span><span>Bought-follower accounts <b>flagged</b></span><span>A tracking link per creator</span><span>Every quote of your launch <b>measured</b></span><span>Who to <b>book again</b>, and at what price</span>{{end}}
</div></div>

<div class="w"><section class="inside">
  <div class="intro"><h2>Everything an agency does, without the agency.</h2><p class="lede sub">Most X campaigns waste money on big accounts that don't deliver. {{.Product}} picks creators by what their posts really get, keeps the whole campaign in one place, and shows you what you got for every dollar.</p></div>
  <div class="rows">
    <div class="rowi"><h3>Find creators in your niche</h3><p>Type a few keywords. We search X for people posting about it and rank them by real reach, engagement, how often they post and how well they fit.</p><span class="proof">20 in 2 min</span></div>
    <div class="rowi"><h3>Spot fake reach before you pay</h3><p>Warnings for posts that reach almost none of their followers, engagement groups, brand-new accounts and sponsored posts that flopped.</p><span class="proof">⚠ flagged</span></div>
    <div class="rowi"><h3>Know what to pay</h3><p>A fair price for each creator from their typical views, so you stop overpaying for follower counts.</p><span class="proof">$110–275</span></div>
    <div class="rowi"><h3>Run the campaign in one place</h3><p>Brief, budget, who you've contacted, what you agreed, outreach messages ready to send, and a tracking link for every creator.</p><span class="proof">1 workspace</span></div>
    <div class="rowi"><h3>Measure every post and every quote</h3><p>Real views, replies, quotes and clicks per creator, compared with their usual reach, plus how much extra reach quotes added to your launch post.</p><span class="proof">$/1k views</span></div>
    <div class="rowi"><h3>Know who to book again</h3><p>Cost per 1,000 real views for each creator and who over-delivered, in a report you can share with your team or client.</p><span class="proof">rebook ✓</span></div>
  </div>
</section></div>

<div class="w"><section class="steps" aria-label="How it works">
  <div class="step"><span class="n">1</span><h3>Find</h3><p>Enter your niche. Get a ranked shortlist with real reach, warnings and fair prices. The first one is free.</p></div>
  <div class="step"><span class="n">2</span><h3>Run</h3><p>Pick creators into a campaign, send the outreach messages, track agreements, fees and clicks.</p></div>
  <div class="step"><span class="n">3</span><h3>Measure</h3><p>After launch, see what every creator really delivered and who's worth booking again.</p></div>
</section></div>

<div class="w"><section class="creators-note">
  <div><h3>Are you a creator?</h3><p class="sub">Get a free report on your last 7 days, then every Friday: your real numbers, what worked and what didn't. Read-only, we never post for you.</p></div>
  <a class="btn ghost" href="/auth/x/login">Get my free report</a>
</section></div>

<section class="truth"><div class="w">
  <h2>AI writes the advice. It never makes up a number.</h2>
  <p>Every number comes straight from the platform and is calculated by code. AI only explains what the numbers mean, and a checker removes any sentence that mentions a number that isn't in your data.</p>
</div></section>

<section class="pricing" id="pricing"><div class="w">
  <div class="head"><h2>Pricing</h2><p class="sub">In USD. Cancel any time.</p></div>` + pricingBlock + `
</div></section>

<div class="w"><section class="faq">
  <div><h2>Questions</h2><p class="sub">Something else? <a href="mailto:{{.Support}}">Email us</a>.</p></div>
  <div>
    <details><summary>How do you find creators?</summary><p>We search public X posts for your keywords, then read each candidate's latest posts. Creators are ranked by the views their own posts really get, engagement, how often they post and how much they post about your niche. Replies, reposts and pinned posts are left out so the numbers aren't padded.</p></details>
    <details><summary>Do you message creators for me?</summary><p>No. X doesn't allow automated DMs, and accounts get limited for them. We write the outreach message for each creator; you send it yourself in one tap.</p></details>
    <details><summary>How is the fair price worked out?</summary><p>From the creator's typical views, not their follower count: about $6 to $15 for every 1,000 views their posts usually get. Use it as a starting point for the deal.</p></details>
    <details><summary>Can it post or do anything on my account?</summary><p>No. We only ask for read access to your posts and profile. We can't post, like, follow or send messages.</p></details>
    <details><summary>Do you track X algorithm changes?</summary><p>Yes. X publishes its ranking code, and we check it twice a day. Creator and Agency reports show how X ranks posts and the latest change, and you get an email when X updates it. The ready posts are written to suit those rules.</p></details>
    <details><summary>Why don't you auto-post the ready posts for me?</summary><p>Because it's risky for your account. X's rules ban automated replies and mass posting, and accounts can be limited for them. You post each one yourself in two taps, so you can change anything and stay around to reply, which helps a post reach more people.</p></details>
    <details><summary>Which platforms does it work with?</summary><p>X today, with more platforms on the way.</p></details>
    <details><summary>How is this different from asking an AI chatbot?</summary><p>A chatbot gives a one-off answer from public numbers. {{.Product}} uses your private numbers like profile clicks, tracks you week over week, and checks every number before it reaches you.</p></details>
    <details><summary>When does the report arrive?</summary><p>Fridays at 9 AM your time. It covers Thursday to Wednesday, so your newest posts have had time to settle.</p></details>
    <details><summary>I manage several accounts. Is there a plan for that?</summary><p>Yes. Agency is pay as you go: buy credits and spend them on client reports, launch reports and campaign reports. You send each client an invite link, they approve read-only access, and their report lands in your inbox every Friday.</p></details>
    <details><summary>Can I delete my data?</summary><p>Yes, any time from your account page. It deletes your reports and data and disconnects your account.</p></details>
  </div>
</section></div>

<script>
(function(){
  if (window.matchMedia && matchMedia('(prefers-reduced-motion: reduce)').matches) return;
  document.querySelectorAll('[data-count]').forEach(function(el){
    var end=parseFloat(el.dataset.count), suf=el.dataset.suffix||'', dec=(el.dataset.count.split('.')[1]||'').length, t0=null, dur=1400, delay=700;
    el.textContent=(0).toFixed(dec)+suf;
    function step(t){ if(!t0) t0=t; var p=Math.min(1,(t-t0-delay)/dur); if(p<0){requestAnimationFrame(step);return}
      var e=1-Math.pow(1-p,3); el.textContent=(end*e).toFixed(dec)+suf; if(p<1) requestAnimationFrame(step); }
    requestAnimationFrame(step);
  });
})();
</script>

<section class="last"><div class="w"><h2>Your first creator search is free.</h2><a class="btn" href="/auth/x/login?brand=1">Find creators</a></div></section>
` + layoutBottom))
