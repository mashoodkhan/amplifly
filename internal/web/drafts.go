package web

import (
	"context"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"amplifly/internal/email"
	"amplifly/internal/model"
	"amplifly/internal/plan"
	"amplifly/internal/store"
)

// MaxDraft is the longest draft a creator can send (a long X post or a short thread).
const MaxDraft = 4000

func draftKey(tok string) string { return "d_" + tok }

// hitLimiter allows n hits per key per hour (in memory; resets hourly).
type hitLimiter struct {
	mu    sync.Mutex
	hour  time.Time
	count map[string]int
}

var draftHits = &hitLimiter{}

func (l *hitLimiter) allow(key string, n int, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if h := now.Truncate(time.Hour); !h.Equal(l.hour) || l.count == nil {
		l.hour, l.count = h, map[string]int{}
	}
	if l.count[key] >= n {
		return false
	}
	l.count[key]++
	return true
}

func (s *Server) makeDraftLink(w http.ResponseWriter, r *http.Request, u model.User) {
	if !s.canTrack(u.ID) {
		http.NotFound(w, r)
		return
	}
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
	if p.Creators[i].DraftToken == "" {
		p.Creators[i].DraftToken = plan.NewToken()
	}
	if err := s.savePlan(p); err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/p/"+p.ID+"?open="+url.QueryEscape(p.Creators[i].Handle), http.StatusSeeOther)
}

func (s *Server) reviewDraft(w http.ResponseWriter, r *http.Request, u model.User) {
	s.campaignMu.Lock()
	defer s.campaignMu.Unlock()
	p, ok := s.ownPlan(w, r, u)
	if !ok {
		return
	}
	i, ok := p.Find(r.PathValue("handle"))
	if !ok || p.Creators[i].DraftStatus == "" {
		http.NotFound(w, r)
		return
	}
	c := &p.Creators[i]
	switch r.FormValue("decision") {
	case plan.DraftApproved:
		c.DraftStatus = plan.DraftApproved
	case plan.DraftChanges:
		c.DraftStatus = plan.DraftChanges
	default:
		http.Error(w, "bad decision", http.StatusBadRequest)
		return
	}
	c.DraftNote = clip(r.FormValue("note"), 500)
	if err := s.savePlan(p); err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/p/"+p.ID+"?open="+url.QueryEscape(c.Handle), http.StatusSeeOther)
}

// draftFor finds the plan and creator behind a public draft link. The link
// only works while the brand is a paying customer (same rule as tracking links).
func (s *Server) draftFor(tok string) (*plan.Plan, int, bool) {
	tl, ok1 := s.Store.(store.TrackLinks)
	ps, ok2 := s.planStore()
	if !ok1 || !ok2 || !plan.ValidToken(tok) {
		return nil, 0, false
	}
	id, ok := tl.TrackPlan(draftKey(tok))
	if !ok {
		return nil, 0, false
	}
	p, ok, err := ps.GetPlan(id)
	if err != nil || !ok || !s.canTrack(p.OwnerID) {
		return nil, 0, false
	}
	i, ok := p.FindToken(tok)
	return p, i, ok
}

var draftTmpl = template.Must(template.New("draft").Parse(layoutTop + `
<section style="padding-top:10px;max-width:680px">
{{with .Notice}}<div class="notice">{{.}}</div>{{end}}
<p class="sub">Campaign brief for @{{.C.Handle}}</p>
<h2>{{.P.Name}}</h2>
<div class="card" style="margin:14px 0">
{{with .P.Product}}<p><b>What you're promoting:</b> {{.}}</p>{{end}}
{{with .P.Goal}}<p><b>Goal:</b> {{.}}</p>{{end}}
{{with .P.LaunchDate}}<p><b>Launch date:</b> {{.}}</p>{{end}}
{{with .C.Angle}}<p><b>An angle that could suit you:</b> {{.}}</p>{{end}}
{{with .P.Brief}}<p><b>Key messages, do's and don'ts</b></p><p class="brief">{{.}}</p>{{end}}
{{if .Track}}<p><b>Your link to use in the post:</b> <code>{{.Track}}</code> <button type="button" class="btn ghost small" data-copy="{{.Track}}">Copy</button></p>{{end}}
<p class="sub">Please mark the post as paid: add #ad, or use X's paid-partnership label.</p>
</div>
{{if .C.DraftStatus}}<div class="card" style="margin:14px 0"><p><b>Status:</b> {{if eq .C.DraftStatus "submitted"}}sent, waiting for the brand{{else if eq .C.DraftStatus "approved"}}approved, you're good to post{{else}}the brand asked for changes{{end}}</p>
{{with .C.DraftNote}}<p><b>Their feedback:</b> {{.}}</p>{{end}}</div>{{end}}
<div class="card" style="margin:14px 0"><h3>{{if .C.Draft}}Update your draft{{else}}Send your draft{{end}}</h3>
<form method="post" action="/d/{{.Token}}"><textarea name="draft" rows="8" maxlength="4000" required placeholder="Paste the post exactly as you plan to publish it. For a thread, put each post on its own paragraph.">{{.C.Draft}}</textarea>
<p class="sub"><span id="cc">0</span> characters</p>
<p><button class="btn">Send to the brand</button></p></form></div>
<p class="sub">Only people with this link can see this page. Nothing is posted for you.</p>
<style>.brief{white-space:pre-wrap}code{background:#f3f4f6;padding:2px 6px;border-radius:6px;overflow-wrap:anywhere}textarea{width:100%;font:inherit}</style>
<script>
(function(){var t=document.querySelector('textarea[name=draft]'),c=document.getElementById('cc');function u(){c.textContent=t.value.length}t.addEventListener('input',u);u()})();
document.addEventListener('click',function(e){var b=e.target.closest('[data-copy]');if(!b)return;navigator.clipboard.writeText(b.dataset.copy).then(function(){b.textContent='Copied'})});
</script>
</section>` + layoutBottom))

func (s *Server) draftPage(w http.ResponseWriter, r *http.Request) {
	tok := r.PathValue("token")
	p, i, ok := s.draftFor(tok)
	if !ok {
		http.NotFound(w, r)
		return
	}
	c := p.Creators[i]
	view := struct {
		pageData
		P     *plan.Plan
		C     plan.Creator
		Token string
		Track string
	}{pageData: s.data(r), P: p, C: c, Token: tok}
	if p.Link != "" {
		view.Track = strings.TrimRight(s.Cfg.BaseURL, "/") + "/go/" + c.Code
	}
	if r.URL.Query().Get("sent") == "1" {
		view.Notice = "Sent. The brand will see it in their campaign; check back here for their feedback."
	}
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	view.User = nil // never show a signed-in visitor's account here
	draftTmpl.Execute(w, view)
}

func (s *Server) submitDraft(w http.ResponseWriter, r *http.Request) {
	tok := r.PathValue("token")
	if !draftHits.allow(clientIP(r), 20, time.Now()) || !draftHits.allow(tok, 30, time.Now()) {
		http.Error(w, "too many drafts, try again later", http.StatusTooManyRequests)
		return
	}
	text := strings.TrimSpace(strings.ReplaceAll(r.FormValue("draft"), "\r\n", "\n"))
	if text == "" || utf8.RuneCountInString(text) > MaxDraft || !utf8.ValidString(text) {
		s.message(w, r, http.StatusBadRequest, "Check your draft", "The draft must be between 1 and 4,000 characters. Go back and try again.")
		return
	}
	s.campaignMu.Lock()
	p, i, ok := s.draftFor(tok)
	if !ok {
		s.campaignMu.Unlock()
		http.NotFound(w, r)
		return
	}
	c := &p.Creators[i]
	c.Draft, c.DraftAt, c.DraftStatus = text, time.Now().UTC(), plan.DraftSubmitted
	err := s.savePlan(p)
	s.campaignMu.Unlock()
	if err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	s.notifyDraft(p, c.Handle)
	http.Redirect(w, r, "/d/"+tok+"?sent=1", http.StatusSeeOther)
}

func (s *Server) notifyDraft(p *plan.Plan, handle string) {
	if s.Mail == nil {
		return
	}
	owner, ok, err := s.Store.GetUser(p.OwnerID)
	if err != nil || !ok || owner.Email == "" {
		return
	}
	link := strings.TrimRight(s.Cfg.BaseURL, "/") + "/p/" + p.ID + "?open=" + url.QueryEscape(handle)
	subj, body := email.DraftReady(handle, p.Name, link)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := s.Mail.Send(ctx, owner.Email, subj, body); err != nil {
			s.Log.Error("draft email", "plan", p.ID, "err", err)
		}
	}()
}
