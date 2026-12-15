package web

// finderLoading is the live page shown while a shortlist is being made: a
// radar that "finds" creators, the four real steps with live counts from
// /f/{id}/progress, and a progress bar. It reloads itself when done.
const finderLoading = `<div class="fl card" id="fl" data-id="{{.S.ID}}" data-want="{{.S.Request.Want}}">
<div class="fl-radar" aria-hidden="true">
  <div class="fl-ring r1"></div><div class="fl-ring r2"></div><div class="fl-ring r3"></div>
  <div class="fl-sweep"></div>
  <span class="fl-dot d1"></span><span class="fl-dot d2"></span><span class="fl-dot d3"></span><span class="fl-dot d4"></span><span class="fl-dot d5"></span><span class="fl-dot d6"></span><span class="fl-dot bad d7"></span>
  <div class="fl-core">X</div>
</div>
<div class="fl-main">
  <h3 class="fl-title" id="fl-title" aria-live="polite">Searching X for your keywords</h3>
  <div class="fl-kw">{{range .S.Request.Keywords}}<span>{{.}}</span>{{end}}</div>
  <div class="fl-bar" role="progressbar" aria-label="Progress" aria-valuemin="0" aria-valuemax="100"><i id="fl-fill"></i></div>
  <div class="fl-meta"><span id="fl-pct">0%</span><span><b id="fl-seen">0</b> accounts found · <b id="fl-found">0</b> passed checks · <span id="fl-time">0:00</span></span></div>
  <ol class="fl-steps" id="fl-steps">
    <li data-s="search">Searching X for posts on your topic</li>
    <li data-s="read">Reading each creator's latest posts</li>
    <li data-s="check">Checking real reach, engagement and fake followers</li>
    <li data-s="rank">Pricing and ranking the best {{.S.Request.Want}}</li>
  </ol>
  <p class="fl-tip" id="fl-tip">Takes {{if le .S.Request.Want 20}}about 2 minutes{{else if le .S.Request.Want 50}}about 3 minutes{{else}}up to 6 minutes{{end}}. You can leave this page; the shortlist will be waiting under Find creators.</p>
</div>
</div>
<noscript><meta http-equiv="refresh" content="10"></noscript>
<style>
.fl{display:grid;grid-template-columns:220px minmax(0,1fr);gap:28px;align-items:center;margin:16px 0;padding:26px;overflow:hidden}
.fl-radar{position:relative;width:200px;height:200px;border-radius:50%;background:radial-gradient(circle,var(--tint) 0,#fff 70%);margin:auto}
.fl-ring{position:absolute;inset:0;border:1.5px solid var(--line);border-radius:50%}
.fl-ring.r2{inset:30px}.fl-ring.r3{inset:60px}
.fl-ring.r1{animation:fl-pulse 2.4s ease-out infinite}
.fl-sweep{position:absolute;inset:0;border-radius:50%;background:conic-gradient(from 0deg,rgba(29,155,240,.35),rgba(29,155,240,0) 70deg,transparent 360deg);animation:fl-spin 2.4s linear infinite}
.fl-core{position:absolute;left:50%;top:50%;width:44px;height:44px;margin:-22px 0 0 -22px;border-radius:50%;background:var(--ink);color:#fff;display:grid;place-items:center;font-weight:800;font-size:18px;box-shadow:0 0 0 6px #fff}
.fl-dot{position:absolute;width:14px;height:14px;border-radius:50%;background:var(--sky);box-shadow:0 0 0 3px #fff;opacity:0;transform:scale(.3);animation:fl-pop 7.2s ease-out infinite}
.fl-dot.bad{background:var(--down)}
.d1{left:62%;top:14%;animation-delay:.3s}.d2{left:80%;top:52%;animation-delay:1.2s}.d3{left:56%;top:80%;animation-delay:2.1s}
.d4{left:16%;top:66%;animation-delay:3s}.d5{left:12%;top:28%;animation-delay:3.9s}.d6{left:36%;top:8%;animation-delay:4.8s}.d7{left:84%;top:26%;animation-delay:5.7s}
.fl-title{margin:0 0 10px;font-size:20px}
.fl-kw{display:flex;flex-wrap:wrap;gap:6px;margin-bottom:16px}.fl-kw span{background:var(--fog);border-radius:999px;padding:3px 11px;font-size:13px;font-weight:600}
.fl-bar{height:10px;background:var(--fog);border-radius:999px;overflow:hidden;position:relative}
.fl-bar i{display:block;height:100%;width:2%;border-radius:999px;background:linear-gradient(90deg,var(--sky),#7cc4f7,var(--sky));background-size:200% 100%;animation:fl-shine 1.6s linear infinite;transition:width .8s cubic-bezier(.2,.8,.2,1)}
.fl-meta{display:flex;justify-content:space-between;gap:10px;flex-wrap:wrap;font-size:13px;color:var(--sub);margin:8px 0 14px}
.fl-meta b{color:var(--ink);font-variant-numeric:tabular-nums}#fl-pct{font-weight:800;color:var(--ink);font-variant-numeric:tabular-nums}
.fl-steps{list-style:none;padding:0;margin:0 0 12px;display:grid;gap:8px}
.fl-steps li{position:relative;padding-left:30px;font-size:14.5px;color:var(--sub);transition:color .3s}
.fl-steps li:before{content:"";position:absolute;left:0;top:1px;width:18px;height:18px;border-radius:50%;border:2px solid var(--line);box-sizing:border-box;transition:all .3s}
.fl-steps li.now{color:var(--ink);font-weight:600}
.fl-steps li.now:before{border-color:var(--sky);border-right-color:transparent;animation:fl-spin .8s linear infinite}
.fl-steps li.done{color:var(--ink)}
.fl-steps li.done:before{content:"✓";border:none;background:var(--up);color:#fff;font-size:11px;font-weight:800;display:grid;place-items:center}
.fl-tip{font-size:13px;color:var(--sub);margin:0;min-height:2.6em;transition:opacity .4s}
@keyframes fl-spin{to{transform:rotate(360deg)}}
@keyframes fl-pulse{0%{transform:scale(.6);opacity:1}100%{transform:scale(1.08);opacity:0}}
@keyframes fl-pop{0%{opacity:0;transform:scale(.3)}6%{opacity:1;transform:scale(1.15)}10%{transform:scale(1)}70%{opacity:1}85%,100%{opacity:0;transform:scale(1)}}
@keyframes fl-shine{to{background-position:-200% 0}}
@media(max-width:640px){.fl{grid-template-columns:1fr;gap:18px;padding:20px}.fl-radar{width:160px;height:160px}.fl-ring.r2{inset:24px}.fl-ring.r3{inset:48px}}
@media(prefers-reduced-motion:reduce){.fl-sweep,.fl-ring.r1,.fl-bar i,.fl-steps li.now:before{animation:none}.fl-dot{animation:none;opacity:1;transform:none}}
</style>
<script>
(function(){
var el=document.getElementById('fl');if(!el)return;
var id=el.dataset.id,want=+el.dataset.want||20,order=['search','read','check','rank'];
var est=want<=20?120:want<=50?180:want<=100?270:400;
var titles={search:'Searching X for your keywords',read:"Reading each creator's latest posts",check:'Checking real reach and fake followers',rank:'Pricing and ranking the best '+want};
var tips=['We skip replies, reposts and pinned posts, so numbers show what a normal post really gets.',
'Fair price comes from their typical views, not follower count. Followers can be bought; views are harder to fake.',
'Accounts whose posts reach under 1% of their followers get a warning.',
'Brand-new posts are left out of typical views: they are still collecting views.',
'Creators need at least two recent posts on your topic. One lucky post is not enough.',
'Takes about '+Math.round(est/60)+' minutes. You can leave this page; the shortlist will be waiting under Find creators.'];
var tipEl=document.getElementById('fl-tip'),ti=0,start=Date.now(),elapsed0=0,shown=0;
setInterval(function(){ti=(ti+1)%tips.length;tipEl.style.opacity=0;setTimeout(function(){tipEl.textContent=tips[ti];tipEl.style.opacity=1},400)},6000);
function fmt(s){s=Math.max(0,s|0);return Math.floor(s/60)+':'+('0'+s%60).slice(-2)}
function count(node,to){var from=+node.textContent||0;if(to<=from){node.textContent=to;return}var t0=performance.now();
 (function f(t){var k=Math.min(1,(t-t0)/700);node.textContent=Math.round(from+(to-from)*k);if(k<1)requestAnimationFrame(f)})(t0)}
function stage(s){var i=order.indexOf(s);document.querySelectorAll('#fl-steps li').forEach(function(li,j){li.className=j<i?'done':(j===i?'now':'')});
 document.getElementById('fl-title').textContent=titles[s]}
function set(pct){pct=Math.max(shown,Math.min(99,pct));shown=pct;document.getElementById('fl-fill').style.width=pct+'%';document.getElementById('fl-pct').textContent=Math.round(pct)+'%';
 el.querySelector('.fl-bar').setAttribute('aria-valuenow',Math.round(pct))}
var last=null;
function tick(){var secs=elapsed0+(Date.now()-start)/1000;document.getElementById('fl-time').textContent=fmt(secs);
 var p=last||{Stage:'search',Done:0,Total:1},pct;
 if(p.Stage==='search'){pct=2+18*(p.Done/Math.max(1,p.Total))}
 else if(p.Stage==='read'){var k=p.Done/Math.max(1,p.Total);pct=20+75*k;stage(k>0.35?'check':'read')}
 else if(p.Stage==='rank'){pct=97}
 if(!last)pct=Math.min(90,secs/est*90);
 if(p.Stage!=='read')stage(p.Stage||'search');
 set(pct)}
function poll(){fetch('/f/'+id+'/progress',{credentials:'same-origin',cache:'no-store'}).then(function(r){return r.ok?r.json():null}).then(function(d){
 if(!d)return;if(d.status!=='running'){set(100);stage('rank');document.querySelectorAll('#fl-steps li').forEach(function(li){li.className='done'});setTimeout(function(){location.reload()},600);return}
 if(!last&&d.elapsed){elapsed0=d.elapsed;start=Date.now()}
 if(d.p&&d.p.stage){last={Stage:d.p.stage,Done:d.p.Done,Total:d.p.Total};count(document.getElementById('fl-seen'),d.p.Seen||0);count(document.getElementById('fl-found'),d.p.Found||0)}
}).catch(function(){})}
setInterval(tick,500);tick();poll();setInterval(poll,2500);
})();
</script>`
