package web

import (
	"context"
	"errors"
	"html/template"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"amplifly/internal/numfmt"
	"amplifly/internal/stats"
	"amplifly/internal/xapi"
)

// Free "check any X account" page. It reads an account's most recent public
// posts with the app-only token. Each fresh check costs ~$0.11 in X reads, so
// results are cached for a day and fresh checks are capped per visitor and
// per day across everyone.

const (
	checkerPosts = 20
	checkerTTL   = 24 * time.Hour
)

type checkResult struct {
	C           stats.Competitor
	Span        string // e.g. "last 12 days"
	PerWeek     string // posting frequency
	Tips        []string
	GeneratedAt time.Time
}

type checker struct {
	mu    sync.Mutex
	day   string
	total int
	perIP map[string]int
	cache map[string]checkResult // lower-case handle -> result
}

func (c *checker) reset(now time.Time) {
	if d := now.UTC().Format("2006-01-02"); d != c.day {
		c.day, c.total, c.perIP = d, 0, map[string]int{}
	}
	if c.cache == nil {
		c.cache = map[string]checkResult{}
	}
	for k, v := range c.cache {
		if now.Sub(v.GeneratedAt) > checkerTTL {
			delete(c.cache, k)
		}
	}
}

// take reserves a fresh check for ip, or says why not.
func (c *checker) take(ip string, perIP, daily int, now time.Time) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reset(now)
	if daily > 0 && c.total >= daily {
		return "We've hit today's limit for free checks. Try again tomorrow, or sign in to get your full report."
	}
	if perIP > 0 && c.perIP[ip] >= perIP {
		return "You've used today's free checks. Sign in with X to get your own full report."
	}
	c.total++
	c.perIP[ip]++
	return ""
}

func (c *checker) refund(ip string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.total > 0 {
		c.total--
	}
	if c.perIP[ip] > 0 {
		c.perIP[ip]--
	}
}

func (c *checker) cached(handle string, now time.Time) (checkResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reset(now)
	r, ok := c.cache[strings.ToLower(handle)]
	return r, ok
}

func (c *checker) save(handle string, r checkResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cache[strings.ToLower(handle)] = r
}

func clientIP(r *http.Request) string {
	// Behind Caddy the visitor is the last X-Forwarded-For entry: the one our
	// proxy added. Earlier entries come from the client and can be faked.
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[len(parts)-1])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// summarize turns recent posts into the checker's result.
func summarize(c stats.Competitor, first, last time.Time) checkResult {
	res := checkResult{C: c, GeneratedAt: time.Now()}
	if c.Posts > 0 {
		days := int(last.Sub(first).Hours()/24) + 1
		if days < 1 {
			days = 1
		}
		res.Span = "posted over the last " + numfmt.Int(int64(days)) + " " + map[bool]string{true: "day", false: "days"}[days == 1]
		perWeek := float64(c.Posts) / float64(days) * 7
		res.PerWeek = numfmt.Int(int64(perWeek+0.5)) + " a week"
	}
	if c.Top != nil && c.AvgImpressions > 0 && c.Top.Impressions >= 2*c.AvgImpressions {
		res.Tips = append(res.Tips, "Their best post got "+numfmt.Int(c.Top.Impressions)+" impressions, at least twice their average. Posts like it are what's working.")
	}
	if c.BestFormat != "" {
		res.Tips = append(res.Tips, "Their strongest format right now: "+c.BestFormat+" posts.")
	}
	res.Tips = append(res.Tips, "Public numbers only. Your own report adds profile clicks, link clicks, replies and week-over-week changes.")
	return res
}

var checkTmpl = template.Must(template.New("check").Funcs(template.FuncMap{"int": numfmt.Int, "pct": numfmt.Pct, "clip": func(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}}).Parse(layoutTop + `
<section style="padding-top:10px;max-width:720px">
<h1 style="font-size:40px">Check any X account</h1>
<p class="sub" style="font-size:18px">See what's working for anyone on X, from their {{.Posts}} most recent posts. Free, no sign-in.</p>
{{if .Off}}<div class="notice">The free checker isn't available right now.</div>{{else}}
<form method="get" action="/check" style="display:flex;gap:8px;margin:18px 0"><input name="u" value="{{.Handle}}" placeholder="@username" autocomplete="off" style="flex:1"><button class="btn">Check</button></form>{{end}}
{{with .Notice}}<div class="notice">{{.}}</div>{{end}}
{{with .R}}
<div class="card" style="margin:16px 0">
  <h2 style="margin-bottom:2px"><a href="https://x.com/{{.C.Username}}" style="color:var(--text)">@{{.C.Username}}</a></h2>
  <p class="sub" style="margin-top:0">{{int .C.Followers}} followers{{with .Span}} · {{$.R.C.Posts}} posts {{.}}{{end}}</p>
  {{if .C.Posts}}
  <div class="grid g3" style="margin:14px 0">
    <div class="card" style="padding:14px"><div class="sub" style="font-size:13px">Avg impressions</div><div class="price" style="font-size:28px">{{int .C.AvgImpressions}}</div></div>
    <div class="card" style="padding:14px"><div class="sub" style="font-size:13px">Engagement rate</div><div class="price" style="font-size:28px">{{pct .C.ERPct}}</div></div>
    <div class="card" style="padding:14px"><div class="sub" style="font-size:13px">Posting</div><div class="price" style="font-size:28px">{{.PerWeek}}</div></div>
  </div>
  {{with .C.Top}}<div class="card" style="padding:14px;margin-bottom:12px"><div class="sub" style="font-size:13px;display:flex;justify-content:space-between"><span>Best recent post</span><a href="{{.URL}}">Open on X</a></div>
    <p style="white-space:pre-wrap;margin:6px 0">{{clip .Text 280}}</p>
    <div class="sub" style="font-size:14px"><b style="color:var(--text)">{{int .Impressions}}</b> impressions · <b style="color:var(--text)">{{int .Likes}}</b> likes · <b style="color:var(--text)">{{int .Reposts}}</b> reposts</div></div>{{end}}
  <ul class="ticks">{{range .Tips}}<li>{{.}}</li>{{end}}</ul>
  {{else}}<p class="sub">No recent original posts to analyse.</p>{{end}}
</div>
<div class="card" style="text-align:center"><h3>Want this for your own account, every Friday?</h3>
<p class="sub">Your private numbers, why your best posts worked, what to stop doing, and ideas for next week.</p>
<a class="btn" href="/auth/x/login">Get my free report</a></div>
{{end}}
</section>` + layoutBottom))

// GET /check?u=handle
func (s *Server) check(w http.ResponseWriter, r *http.Request) {
	if !s.Cfg.CheckerEnabled {
		// Off: every analysis needs sign-in, so X is only paid for real sign-ups.
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	d := struct {
		pageData
		Handle, Notice string
		Off            bool
		Posts          int
		R              *checkResult
	}{pageData: s.data(r), Off: s.Cfg.XBearerToken == "", Posts: checkerPosts}
	render := func(status int) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		checkTmpl.Execute(w, d)
	}
	h := strings.TrimSpace(r.URL.Query().Get("u"))
	h = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(h, "https://x.com/"), "https://twitter.com/"), "@")
	h = strings.Trim(h, "/")
	d.Handle = h
	if h == "" || d.Off {
		render(http.StatusOK)
		return
	}
	if !xapi.ValidHandle(h) {
		d.Notice = "That doesn't look like an X username."
		render(http.StatusBadRequest)
		return
	}
	now := time.Now()
	if res, ok := s.checks.cached(h, now); ok {
		d.R = &res
		render(http.StatusOK)
		return
	}
	ip := clientIP(r)
	if why := s.checks.take(ip, s.Cfg.CheckerPerIP, s.Cfg.CheckerDailyLimit, now); why != "" {
		d.Notice = why
		render(http.StatusTooManyRequests)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	c := xapi.New(s.Cfg.XBearerToken, nil)
	acct, err := c.UserByUsername(ctx, h)
	if err != nil {
		if !errors.Is(err, xapi.ErrNotFound) {
			s.checks.refund(ip)
			s.Log.Warn("checker lookup", "handle", h, "err", err)
			d.Notice = "X didn't answer. Please try again in a minute."
			if errors.Is(err, xapi.ErrNoCredits) {
				d.Notice = "The free checker is very busy right now. Please try again in a few hours."
			}
			render(http.StatusServiceUnavailable)
			return
		}
		d.Notice = "We couldn't find a public account called @" + h + "."
		render(http.StatusNotFound)
		return
	}
	posts, err := c.PublicPosts(ctx, acct.ID, time.Time{}, time.Time{}, checkerPosts)
	if err != nil {
		s.Log.Warn("checker posts", "handle", h, "err", err)
		s.checks.refund(ip)
		d.Notice = "X didn't answer. Please try again in a minute."
		if errors.Is(err, xapi.ErrNoCredits) {
			d.Notice = "The free checker is very busy right now. Please try again in a few hours."
		}
		render(http.StatusBadGateway)
		return
	}
	cmp := stats.Compare(acct, posts.Posts, false, time.UTC)
	var first time.Time
	for _, p := range posts.Posts {
		if first.IsZero() || p.CreatedAt.Before(first) {
			first = p.CreatedAt
		}
	}
	res := summarize(cmp, first, now)
	s.checks.save(h, res)
	s.Log.Info("free check", "handle", acct.Username, "posts", len(posts.Posts), "x_reads", posts.PostReads+1)
	d.R = &res
	render(http.StatusOK)
}
