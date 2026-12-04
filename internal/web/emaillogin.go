package web

// Email sign-in with one-time links (no passwords to store or leak).
//
// The X account stays the account: reports need read access to it. So an
// email link either signs you straight into the account that has verified
// that address, or (first time) asks you to connect X once, after which the
// address is marked verified on that account.
//
// Safety:
//   - links are 256-bit random, stored only as a SHA-256 hash, single use, 15 minutes
//   - opening a link shows a confirm button (POST), so mail scanners that
//     prefetch links can't use them up or sign anyone in
//   - the same "check your inbox" answer whether or not the address has an
//     account, so the form can't be used to find out who uses Amplifly
//   - limits per IP, per address and per day, so it can't be used to spam
//   - only verified addresses sign in; typing an email in settings doesn't verify it

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html"
	"html/template"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"sync"
	"time"

	"amplifly/internal/crypto"
	"amplifly/internal/model"
)

// Mailer sends one email. *email.Resend satisfies it.
type Mailer interface {
	Send(ctx context.Context, to, subject, htmlBody string) error
}

const (
	emailLinkTTL      = 15 * time.Minute
	emailIntentTTL    = 30 * time.Minute
	emailIntentCookie = "xr_email"
	emailPerIPHour    = 5
	emailPerAddrHour  = 3
	emailPerDay       = 300
)

type emailLink struct {
	email   string
	expires time.Time
}

type emailLogins struct {
	mu     sync.Mutex
	links  map[string]emailLink   // sha256(token) -> link
	byIP   map[string][]time.Time // sends in the last hour
	byAddr map[string][]time.Time
	day    string
	today  int
}

func recent(ts []time.Time, now time.Time) []time.Time {
	out := ts[:0]
	for _, t := range ts {
		if now.Sub(t) < time.Hour {
			out = append(out, t)
		}
	}
	return out
}

// allow records a send attempt and reports whether it's within the limits.
func (e *emailLogins) allow(ip, addr string, now time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.byIP == nil {
		e.byIP, e.byAddr, e.links = map[string][]time.Time{}, map[string][]time.Time{}, map[string]emailLink{}
	}
	if d := now.UTC().Format("2006-01-02"); d != e.day {
		e.day, e.today = d, 0
	}
	e.byIP[ip] = recent(e.byIP[ip], now)
	e.byAddr[addr] = recent(e.byAddr[addr], now)
	if len(e.byIP[ip]) >= emailPerIPHour || len(e.byAddr[addr]) >= emailPerAddrHour || e.today >= emailPerDay {
		return false
	}
	e.byIP[ip] = append(e.byIP[ip], now)
	e.byAddr[addr] = append(e.byAddr[addr], now)
	e.today++
	return true
}

func hashToken(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

func (e *emailLogins) issue(addr string, now time.Time) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := base64.RawURLEncoding.EncodeToString(b)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.links == nil {
		e.links = map[string]emailLink{}
	}
	for k, v := range e.links {
		if now.After(v.expires) {
			delete(e.links, k)
		}
	}
	e.links[hashToken(tok)] = emailLink{email: addr, expires: now.Add(emailLinkTTL)}
	return tok, nil
}

// peek checks a token without using it up.
func (e *emailLogins) peek(tok string, now time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	l, ok := e.links[hashToken(tok)]
	return ok && now.Before(l.expires)
}

// consume uses a token once and returns its address.
func (e *emailLogins) consume(tok string, now time.Time) (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	k := hashToken(tok)
	l, ok := e.links[k]
	delete(e.links, k)
	if !ok || now.After(l.expires) {
		return "", false
	}
	return l.email, true
}

// normalizeEmail returns a lower-cased bare address, or "" if it isn't one.
func normalizeEmail(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 254 {
		return ""
	}
	a, err := mail.ParseAddress(raw)
	if err != nil || a.Address != raw || !strings.Contains(a.Address[strings.LastIndex(a.Address, "@"):], ".") {
		return ""
	}
	return strings.ToLower(a.Address)
}

func (s *Server) userByVerifiedEmail(addr string) (model.User, bool) {
	users, err := s.Store.ListUsers()
	if err != nil {
		return model.User{}, false
	}
	for _, u := range users {
		if u.EmailVerified && strings.EqualFold(u.Email, addr) {
			return u, true
		}
	}
	return model.User{}, false
}

// emailIntent remembers a verified address between the link and connecting X.
func (s *Server) setEmailIntent(w http.ResponseWriter, addr string) {
	exp := time.Now().Add(emailIntentTTL)
	val := crypto.Sign(s.Cfg.SessionSecret, fmt.Sprintf("email|%s|%d", addr, exp.Unix()))
	http.SetCookie(w, &http.Cookie{Name: emailIntentCookie, Value: val, Path: "/", Expires: exp,
		HttpOnly: true, Secure: strings.HasPrefix(s.Cfg.BaseURL, "https://"), SameSite: http.SameSiteLaxMode})
}

func (s *Server) emailIntent(r *http.Request) string {
	c, err := r.Cookie(emailIntentCookie)
	if err != nil {
		return ""
	}
	v, ok := crypto.Verify(s.Cfg.SessionSecret, c.Value)
	if !ok {
		return ""
	}
	p := strings.Split(v, "|")
	if len(p) != 3 || p[0] != "email" {
		return ""
	}
	var exp int64
	fmt.Sscan(p[2], &exp)
	if time.Now().Unix() > exp {
		return ""
	}
	return p[1]
}

func clearEmailIntent(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: emailIntentCookie, Value: "", Path: "/", MaxAge: -1})
}

// ---------- pages ----------

const authCSS = `<style>
.auth{max-width:440px;margin:40px auto 24px}
.auth h1{font-size:clamp(44px,8vw,64px);margin:0 0 10px}
.auth .card{padding:28px}
.auth .btn{width:100%}
.or{display:flex;align-items:center;gap:12px;color:var(--sub);font-size:14px;margin:22px 0 4px}
.or:before,.or:after{content:"";flex:1;height:1px;background:var(--line)}
.auth form .btn{margin-top:12px}
.auth .fine{font-size:13px;color:var(--sub);margin:16px 0 0}
</style>`

var loginTmpl = template.Must(template.New("login").Parse(pageHead + authCSS + `<main class="w page"><div class="auth">
<h1>Sign in</h1>
<p class="sub">New here? Your first report is free.</p>
<div class="card">
  <a class="btn" href="/auth/x/login">Continue with X</a>
  {{if .EmailOn}}<div class="or">or use your email</div>
  <form method="post" action="/auth/email">
    <label for="email">Email</label>
    <input id="email" name="email" type="email" autocomplete="email" required maxlength="254" placeholder="you@example.com">
    <button class="btn ghost" type="submit">Email me a sign-in link</button>
  </form>{{end}}
  <p class="fine">We only read your X analytics. We never post for you. By signing in you agree to the <a href="/terms">terms</a> and <a href="/privacy">privacy policy</a>.</p>
</div></div></main>` + layoutBottom))

var confirmTmpl = template.Must(template.New("confirm").Parse(pageHead + authCSS + `<main class="w page"><div class="auth">
<h1>Sign in</h1>
<div class="card"><p>Tap the button to finish signing in to {{.Product}}.</p>
<form method="post" action="/auth/email/verify"><input type="hidden" name="t" value="{{.Token}}"><button class="btn" type="submit">Sign in</button></form>
</div></div></main>` + layoutBottom))

var connectTmpl = template.Must(template.New("connect").Parse(pageHead + authCSS + `<main class="w page"><div class="auth">
<h1>One last step</h1>
<div class="card"><p><b>{{.Email}}</b> is confirmed.</p>
<p class="sub">Now connect your X account so we can read your analytics. You only do this once. After that, you can sign in with your email.</p>
<a class="btn" href="/auth/x/login">Connect X</a>
<p class="fine">Read-only. We never post anything for you.</p>
</div></div></main>` + layoutBottom))

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.currentUser(r); ok {
		http.Redirect(w, r, "/app", http.StatusSeeOther)
		return
	}
	d := struct {
		pageData
		EmailOn bool
	}{s.data(r), s.Mail != nil}
	loginTmpl.Execute(w, d)
}

func (s *Server) sendEmailLink(w http.ResponseWriter, r *http.Request) {
	if s.Mail == nil {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	addr := normalizeEmail(r.FormValue("email"))
	if addr == "" {
		s.message(w, r, http.StatusBadRequest, "Check that email", "That doesn't look like an email address. Go back and try again.")
		return
	}
	now := time.Now()
	sent := "Check your inbox"
	body := "If " + addr + " can sign in, a link is on its way. It works once and expires in 15 minutes. Nothing there? Check spam."
	if !s.emails.allow(clientIP(r), addr, now) {
		s.Log.Warn("email login limited", "ip", clientIP(r))
		s.message(w, r, http.StatusOK, sent, body) // same answer: don't reveal limits per address
		return
	}
	tok, err := s.emails.issue(addr, now)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	link := strings.TrimRight(s.Cfg.BaseURL, "/") + "/auth/email/verify?t=" + url.QueryEscape(tok)
	subj, bodyHTML := signInEmail(s.Cfg.ProductName, link)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := s.Mail.Send(ctx, addr, subj, bodyHTML); err != nil {
			s.Log.Error("send sign-in email", "err", err)
		}
	}()
	s.message(w, r, http.StatusOK, sent, body)
}

func (s *Server) confirmEmailLink(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("t")
	if !s.emails.peek(tok, time.Now()) {
		s.message(w, r, http.StatusBadRequest, "Link expired", "This sign-in link was already used or is older than 15 minutes. Ask for a new one.")
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	d := struct {
		pageData
		Token string
	}{s.data(r), tok}
	confirmTmpl.Execute(w, d)
}

func (s *Server) verifyEmailLink(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	addr, ok := s.emails.consume(r.FormValue("t"), time.Now())
	if !ok {
		s.message(w, r, http.StatusBadRequest, "Link expired", "This sign-in link was already used or is older than 15 minutes. Ask for a new one.")
		return
	}
	if u, ok := s.userByVerifiedEmail(addr); ok {
		clearEmailIntent(w)
		s.setSession(w, u.ID)
		http.Redirect(w, r, "/app", http.StatusSeeOther)
		return
	}
	s.setEmailIntent(w, addr)
	d := struct {
		pageData
		Email string
	}{s.data(r), addr}
	connectTmpl.Execute(w, d)
}

// attachVerifiedEmail runs after X sign-in when the visitor came from an email link.
func (s *Server) attachVerifiedEmail(u *model.User, addr string) {
	if addr == "" {
		return
	}
	if other, ok := s.userByVerifiedEmail(addr); ok && other.ID != u.ID {
		other.EmailVerified = false // the address now belongs to this account
		s.Store.UpsertUser(other)
	}
	u.Email, u.EmailVerified = addr, true
}

func signInEmail(product, link string) (subject, body string) {
	subject = "Your " + product + " sign-in link"
	body = fmt.Sprintf(`<div style="font-family:-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;max-width:520px;margin:0 auto;color:#0f1419">
<h2 style="margin:0 0 14px">Sign in to %s</h2>
<p style="font-size:16px">Tap the button to sign in. The link works once and expires in 15 minutes.</p>
<p><a href="%s" style="display:inline-block;background:#0f1419;color:#fff;padding:12px 20px;border-radius:10px;text-decoration:none;font-weight:600">Sign in</a></p>
<p style="color:#536471;font-size:12px">If you didn't ask for this, ignore this email. Nobody can sign in without it.</p>
</div>`, html.EscapeString(product), html.EscapeString(link))
	return subject, body
}
