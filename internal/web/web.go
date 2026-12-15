// Package web serves sign-in, the dashboard and report pages.
package web

import (
	"amplifly/internal/credits"
	"amplifly/internal/finder"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"amplifly/internal/billing"
	"amplifly/internal/brief"
	"amplifly/internal/config"
	"amplifly/internal/crypto"
	"amplifly/internal/model"
	"amplifly/internal/pipeline"
	"amplifly/internal/plans"
	"amplifly/internal/report"
	"amplifly/internal/sample"
	"amplifly/internal/store"
	"amplifly/internal/window"
	"amplifly/internal/xapi"
)

type Server struct {
	Cfg     config.Config
	Store   store.Store
	OAuth   *xapi.OAuth
	Box     *crypto.Box
	Runner  *pipeline.Runner
	Billing *billing.Client // nil when Dodo isn't configured
	Mail    Mailer          // nil when email isn't configured (no email sign-in)
	// CampaignRun makes a campaign report; nil uses Runner.RunCampaign (tests set it).
	CampaignRun func(ctx context.Context, id string) error
	// Finder reads public X data for creator shortlists; nil turns it off.
	Finder finder.Source
	// Briefs writes campaign briefs and creator angles with AI; nil turns it off.
	Briefs brief.Writer
	// LaunchRun makes a launch report; nil uses Runner.RunLaunch (tests set it).
	LaunchRun func(ctx context.Context, id string) error
	Log       *slog.Logger

	billingMu  sync.Mutex
	campaignMu sync.Mutex // campaign allowance and credit spending
	linkMu     sync.Mutex // serialises adding agency accounts (slot counting)
	checks     checker    // free account checker: limits and cache
	pendingMu  sync.Mutex
	pending    map[string]pendingLogin // state -> login
	emails     emailLogins             // email sign-in links and limits
	waits      waitlist                // early-access signups
}

type pendingLogin struct {
	verifier string
	tz       string
	plan     string // plan picked on the pricing page before signing in
	owner    string // set when the login came from an agency invite link
	email    string // verified address, when the login came from an email link
	expires  time.Time
}

const sessionCookie = "xr_session"

// maxPendingLogins caps sign-ins in progress, so hammering the login link
// can't fill the server's memory.
const maxPendingLogins = 5000

func (s *Server) Routes() http.Handler {
	s.pending = map[string]pendingLogin{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.landing)
	mux.HandleFunc("GET /favicon.svg", serveAsset(iconSVG, "image/svg+xml"))
	mux.HandleFunc("GET /favicon.ico", serveAsset(iconSVG, "image/svg+xml"))
	mux.HandleFunc("GET /apple-touch-icon.png", serveAsset(touchIcon, "image/png"))
	mux.HandleFunc("GET /fonts/anton.woff", serveAsset(fontAnton, "font/woff"))
	mux.HandleFunc("GET /fonts/dmsans.woff", serveAsset(fontDMSans, "font/woff"))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /sample", s.sampleReport)
	mux.HandleFunc("GET /creators", s.creators)
	mux.HandleFunc("GET /brands", s.brands)
	mux.HandleFunc("GET /check", s.check)
	mux.HandleFunc("GET /privacy", s.privacy)
	mux.HandleFunc("GET /terms", s.terms)
	mux.HandleFunc("POST /billing/checkout", s.sameOrigin(s.requireUser(s.checkout)))
	mux.HandleFunc("POST /billing/credits", s.sameOrigin(s.requireUser(s.buyCredits)))
	mux.HandleFunc("POST /billing/change", s.sameOrigin(s.requireUser(s.changePlan)))
	mux.HandleFunc("POST /billing/portal", s.sameOrigin(s.requireUser(s.portal)))
	mux.HandleFunc("POST /webhooks/dodo", s.dodoWebhook)
	mux.HandleFunc("POST /app/delete", s.sameOrigin(s.requireUser(s.deleteAccount)))
	mux.HandleFunc("POST /app/accounts/{id}/remove", s.sameOrigin(s.requireUser(s.removeLinked)))
	mux.HandleFunc("POST /app/agency/start", s.sameOrigin(s.requireUser(s.agencyStart)))
	mux.HandleFunc("POST /app/agency/stop", s.sameOrigin(s.requireUser(s.agencyStop)))
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /waitlist", s.sameOrigin(s.joinWaitlist))
	mux.HandleFunc("POST /auth/email", s.sameOrigin(s.sendEmailLink))
	mux.HandleFunc("GET /auth/email/verify", s.confirmEmailLink)
	mux.HandleFunc("POST /auth/email/verify", s.sameOrigin(s.verifyEmailLink))
	mux.HandleFunc("GET /auth/x/login", s.login)
	mux.HandleFunc("GET /auth/x/callback", s.callback)
	mux.HandleFunc("POST /logout", s.sameOrigin(s.logout))
	mux.HandleFunc("GET /app", s.requireUser(s.dashboard))
	mux.HandleFunc("POST /app/settings", s.sameOrigin(s.requireUser(s.saveSettings)))
	mux.HandleFunc("GET /r/{id}", s.viewReport)
	mux.HandleFunc("POST /r/{id}/share", s.sameOrigin(s.requireUser(s.toggleShare)))
	mux.HandleFunc("GET /app/campaigns", s.requireUser(s.campaignsPage))
	mux.HandleFunc("POST /app/campaigns", s.sameOrigin(s.requireUser(s.createCampaign)))
	mux.HandleFunc("POST /app/brand", s.sameOrigin(s.requireUser(s.saveBrand)))
	mux.HandleFunc("GET /c/{id}", s.viewCampaign)
	mux.HandleFunc("GET /app/algorithm", s.requireUser(s.algorithmPage))
	mux.HandleFunc("GET /app/plans", s.requireUser(s.plansPage))
	mux.HandleFunc("POST /app/plans", s.sameOrigin(s.requireUser(s.createPlan)))
	mux.HandleFunc("POST /p/{id}/check", s.sameOrigin(s.requireUser(s.checkPlanPosts)))
	mux.HandleFunc("POST /p/{id}/ai", s.sameOrigin(s.requireUser(s.writePlanBrief)))
	mux.HandleFunc("POST /p/{id}/c/{handle}/draftlink", s.sameOrigin(s.requireUser(s.makeDraftLink)))
	mux.HandleFunc("POST /p/{id}/c/{handle}/review", s.sameOrigin(s.requireUser(s.reviewDraft)))
	mux.HandleFunc("GET /d/{token}", s.draftPage)
	mux.HandleFunc("POST /d/{token}", s.sameOrigin(s.submitDraft))
	mux.HandleFunc("GET /app/scorecards", s.requireUser(s.scorecardsPage))
	mux.HandleFunc("GET /p/{id}", s.requireUser(s.viewPlan))
	mux.HandleFunc("POST /p/{id}/brief", s.sameOrigin(s.requireUser(s.updateBrief)))
	mux.HandleFunc("POST /p/{id}/add", s.sameOrigin(s.requireUser(s.addPlanCreator)))
	mux.HandleFunc("POST /p/{id}/c/{handle}", s.sameOrigin(s.requireUser(s.updatePlanCreator)))
	mux.HandleFunc("POST /p/{id}/c/{handle}/remove", s.sameOrigin(s.requireUser(s.removePlanCreator)))
	mux.HandleFunc("POST /p/{id}/delete", s.sameOrigin(s.requireUser(s.deletePlan)))
	mux.HandleFunc("POST /f/{id}/plan", s.sameOrigin(s.requireUser(s.fromShortlist)))
	mux.HandleFunc("GET /go/{code}", s.trackClick)
	mux.HandleFunc("GET /app/finder", s.requireUser(s.finderPage))
	mux.HandleFunc("POST /app/finder", s.sameOrigin(s.requireUser(s.createShortlist)))
	mux.HandleFunc("GET /f/{id}", s.requireUser(s.viewShortlist))
	mux.HandleFunc("GET /f/{id}/progress", s.requireUser(s.shortlistProgress))
	mux.HandleFunc("POST /app/finder/suggest", s.sameOrigin(s.requireUser(s.suggestKeywords)))
	mux.HandleFunc("POST /f/{id}/delete", s.sameOrigin(s.requireUser(s.deleteShortlist)))
	mux.HandleFunc("GET /app/launches", s.requireUser(s.launchesPage))
	mux.HandleFunc("POST /app/launches", s.sameOrigin(s.requireUser(s.createLaunch)))
	mux.HandleFunc("GET /l/{id}", s.requireUser(s.viewLaunch))
	mux.HandleFunc("POST /l/{id}/delete", s.sameOrigin(s.requireUser(s.deleteLaunch)))
	mux.HandleFunc("POST /c/{id}/share", s.sameOrigin(s.requireUser(s.shareCampaign)))
	mux.HandleFunc("POST /c/{id}/delete", s.sameOrigin(s.requireUser(s.deleteCampaign)))
	mux.HandleFunc("POST /admin/run", s.admin(s.adminRun))
	mux.HandleFunc("POST /admin/plan", s.admin(s.adminPlan))
	mux.HandleFunc("POST /admin/credits", s.admin(s.adminCredits))
	return securityHeaders(mux)
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		h.ServeHTTP(w, r)
	})
}

// contentSecurityPolicy: only our own scripts, styles, fonts and forms. Images
// may also be X avatars and uploaded logos (data: URLs). Forms may lead to
// Dodo's checkout and billing portal. Inline script/style stay allowed because
// the report pages are single self-contained files; html/template escapes all
// user data, and this blocks loading anything from other sites.
const contentSecurityPolicy = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: https://pbs.twimg.com https://abs.twimg.com; font-src 'self' data:; connect-src 'self'; " +
	"frame-ancestors 'none'; base-uri 'none'; object-src 'none'; " +
	"form-action 'self' https://*.dodopayments.com https://x.com https://twitter.com"

// ---------- sessions ----------

type ctxKey struct{}

func (s *Server) setSession(w http.ResponseWriter, userID string) {
	exp := time.Now().Add(30 * 24 * time.Hour)
	val := crypto.Sign(s.Cfg.SessionSecret, fmt.Sprintf("%s|%d|%d", userID, exp.Unix(), time.Now().UnixNano()))
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: val, Path: "/", Expires: exp,
		HttpOnly: true, Secure: strings.HasPrefix(s.Cfg.BaseURL, "https://"), SameSite: http.SameSiteLaxMode})
}

func (s *Server) currentUser(r *http.Request) (model.User, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return model.User{}, false
	}
	v, ok := crypto.Verify(s.Cfg.SessionSecret, c.Value)
	if !ok {
		return model.User{}, false
	}
	parts := strings.Split(v, "|")
	if len(parts) != 2 && len(parts) != 3 {
		return model.User{}, false
	}
	var exp, issued int64
	fmt.Sscan(parts[1], &exp)
	if len(parts) == 3 {
		fmt.Sscan(parts[2], &issued)
	}
	if time.Now().Unix() > exp {
		return model.User{}, false
	}
	u, ok, err := s.Store.GetUser(parts[0])
	if !ok || err != nil {
		return model.User{}, false
	}
	if !u.SessionsAfter.IsZero() && issued < u.SessionsAfter.UnixNano() {
		return model.User{}, false // logged out after this cookie was issued
	}
	return u, true
}

func (s *Server) requireUser(next func(http.ResponseWriter, *http.Request, model.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.currentUser(r)
		if !ok {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		next(w, r, u)
	}
}

// sameOrigin blocks cross-site form posts (CSRF) by checking Origin/Referer.
func (s *Server) sameOrigin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "" {
			origin = r.Header.Get("Referer")
		}
		base, _ := url.Parse(s.Cfg.BaseURL)
		o, err := url.Parse(origin)
		if origin == "" || err != nil || base == nil || o.Host != base.Host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func (s *Server) admin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Forwarded-Host") != "" {
			http.NotFound(w, r) // came through the public proxy: admin is server-only
			return
		}
		tok := r.Header.Get("X-Admin-Token")
		if s.Cfg.AdminToken == "" || subtle.ConstantTimeCompare([]byte(tok), []byte(s.Cfg.AdminToken)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

// ---------- pages ----------

func (s *Server) sampleReport(w http.ResponseWriter, r *http.Request) {
	loc, _ := time.LoadLocation("Asia/Kolkata")
	rep, err := sample.Report(time.Date(2026, 11, 27, 9, 0, 0, 0, loc), loc)
	if err != nil {
		http.Error(w, "sample unavailable", http.StatusInternalServerError)
		return
	}
	html, err := report.Render(rep, s.Cfg.BaseURL)
	if err != nil {
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(html)
}

// ---------- OAuth ----------

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.xReady() {
		s.comingSoon(w, r) // X keys not added yet
		return
	}
	p := xapi.NewPKCE()
	var owner string
	if inv := r.URL.Query().Get("invite"); inv != "" {
		id, ok := s.parseInvite(inv, time.Now())
		if !ok {
			s.message(w, r, http.StatusBadRequest, "Invite link expired",
				"This invite link is invalid or older than 7 days. Ask for a fresh link from the agency's dashboard.")
			return
		}
		owner = id
	}
	tz := r.URL.Query().Get("tz")
	if _, err := time.LoadLocation(tz); err != nil || tz == "" {
		tz = "UTC"
	}
	s.pendingMu.Lock()
	now := time.Now()
	for k, v := range s.pending { // drop expired logins
		if now.After(v.expires) {
			delete(s.pending, k)
		}
	}
	if len(s.pending) >= maxPendingLogins {
		s.pendingMu.Unlock()
		s.message(w, r, http.StatusServiceUnavailable, "Busy", "Too many sign-ins at once. Please try again in a few minutes.")
		return
	}
	s.pending[p.State] = pendingLogin{verifier: p.Verifier, tz: tz, plan: loginPlan(r), owner: owner, email: s.emailIntent(r), expires: now.Add(10 * time.Minute)}
	s.pendingMu.Unlock()
	http.Redirect(w, r, s.OAuth.AuthURL(p), http.StatusFound)
}

func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.pendingMu.Lock()
	pl, ok := s.pending[q.Get("state")]
	delete(s.pending, q.Get("state"))
	s.pendingMu.Unlock()
	if !ok || time.Now().After(pl.expires) {
		http.Error(w, "login expired, please try again", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	tok, err := s.OAuth.Exchange(ctx, q.Get("code"), pl.verifier)
	if err != nil {
		s.Log.Error("oauth exchange", "err", err)
		http.Error(w, "sign-in failed", http.StatusBadGateway)
		return
	}
	acct, err := xapi.New(tok.AccessToken, nil).Me(ctx)
	if err != nil {
		s.Log.Error("fetch me", "err", err)
		http.Error(w, "could not read your X profile", http.StatusBadGateway)
		return
	}
	if pl.owner != "" {
		s.linkAccount(w, r, pl.owner, acct, tok)
		return
	}

	u, existed, _ := s.Store.GetUser(acct.ID)
	if !existed {
		u = model.User{ID: acct.ID, Plan: "free", CreatedAt: time.Now(), Timezone: pl.tz}
	}
	u.Username, u.Name = acct.Username, acct.Name
	if u.AccessTokenEnc, err = s.Box.Seal(tok.AccessToken); err == nil {
		u.RefreshTokenEnc, err = s.Box.Seal(tok.RefreshToken)
	}
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	u.TokenExpiry = tok.Expiry
	if pl.email != "" {
		s.attachVerifiedEmail(&u, pl.email)
		clearEmailIntent(w)
	}
	if err := s.Store.UpsertUser(u); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	s.setSession(w, u.ID)
	next := "/app"
	if pl.plan == "agency" {
		if plans.Effective(u, time.Now()) == "free" && u.OwnerID == "" {
			u.Plan, u.PlanEndsAt = "agency", time.Time{}
			s.Store.UpsertUser(u)
		}
		next = "/app?agency=on"
	} else if pl.plan == "brand" {
		// Came to run campaigns: straight to creator search, and no free
		// personal report (it costs us X reads they didn't ask for).
		http.Redirect(w, r, "/app/finder", http.StatusSeeOther)
		return
	} else if pl.plan != "" {
		next = "/app?upgrade=" + url.QueryEscape(pl.plan)
	}

	// First report right away, from the last 7 full days, unless an abuse guard says no.
	if !existed {
		if note := s.freeReportBlocked(acct); note != "" {
			u.FreeReportNote = note
			s.Store.UpsertUser(u)
			s.Log.Info("free report blocked", "user", u.Username, "reason", note)
			http.Redirect(w, r, next, http.StatusSeeOther)
			return
		}
		if fu, ok := s.Store.(store.FreeUsage); ok && acct.ID != "" {
			if err := fu.MarkFreeUsed(s.freeFingerprint(acct.ID)); err != nil {
				s.Log.Error("mark free report used", "err", err)
			}
		}
		go func(id, tz string) {
			loc, _ := time.LoadLocation(tz)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			if _, err := s.Runner.Run(ctx, id, window.Signup(time.Now(), loc)); err != nil {
				s.Log.Error("signup report failed", "user", id, "err", err)
				if errors.Is(err, xapi.ErrNoCredits) {
					s.queueSignupReport(id)
				}
			}
		}(u.ID, u.Timezone)
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// queueSignupReport marks a first report to be retried by the scheduler and
// tells the user it's on its way.
func (s *Server) queueSignupReport(id string) {
	s.billingMu.Lock() // serialises user writes from the web side
	defer s.billingMu.Unlock()
	u, ok, err := s.Store.GetUser(id)
	if err != nil || !ok {
		return
	}
	u.SignupPending = true
	u.FreeReportNote = QueuedNote
	if err := s.Store.UpsertUser(u); err != nil {
		s.Log.Error("queue signup report", "user", id, "err", err)
	}
}

// QueuedNote is shown on the dashboard while a first report waits for X credits.
const QueuedNote = "A lot of people joined at once, so your first report is in a short queue. It will be ready within a few hours. Check back here."

// freeReportBlocked returns a reason when a free report should not be made.
// Each one costs up to ~$0.37, so new/throwaway accounts and signup floods are capped.
// freeFingerprint is a one-way id for an X account, used only to remember
// that it already had its free report (it survives account deletion).
func (s *Server) freeFingerprint(xUserID string) string {
	m := hmac.New(sha256.New, []byte(s.Cfg.SessionSecret))
	m.Write([]byte("free-report:" + xUserID))
	return hex.EncodeToString(m.Sum(nil))[:40]
}

func (s *Server) freeReportBlocked(acct model.Account) string {
	if fu, ok := s.Store.(store.FreeUsage); ok && acct.ID != "" && fu.FreeUsed(s.freeFingerprint(acct.ID)) {
		return "This X account has already had its free report. Pick a plan to get a new report."
	}
	if s.Cfg.MinAccountAgeDays > 0 && !acct.CreatedAt.IsZero() &&
		time.Since(acct.CreatedAt) < time.Duration(s.Cfg.MinAccountAgeDays)*24*time.Hour {
		return fmt.Sprintf("Free reports need an X account at least %d days old. Pick a plan to get your report now.", s.Cfg.MinAccountAgeDays)
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	if s.Cfg.MaxFreeReportsPerDay > 0 && s.Store.CountSignupReportsSince(today) >= s.Cfg.MaxFreeReportsPerDay {
		return "We've hit today's limit for free reports. Check back tomorrow, or pick a plan to get your report now."
	}
	return ""
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if u, ok := s.currentUser(r); ok {
		u.SessionsAfter = time.Now() // every earlier sign-in cookie stops working
		if err := s.Store.UpsertUser(u); err != nil {
			s.Log.Error("log out", "err", err)
		}
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// ---------- dashboard ----------

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request, u model.User) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if e := strings.TrimSpace(r.FormValue("email")); !strings.EqualFold(e, u.Email) {
		u.Email, u.EmailVerified = e, false // a typed address isn't proof of ownership
	}
	u.Niche = strings.TrimSpace(r.FormValue("niche"))
	if len(u.Niche) > 60 {
		u.Niche = u.Niche[:60]
	}
	if lim := plans.Get(store.PlanFor(s.Store, u, time.Now())); lim.Competitors > 0 {
		u.Competitors = parseHandles(r.FormValue("competitors"), lim.Competitors, u.Username)
	}
	if tz := strings.TrimSpace(r.FormValue("timezone")); tz != "" {
		if _, err := time.LoadLocation(tz); err == nil {
			u.Timezone = tz
		}
	}
	if err := s.Store.UpsertUser(u); err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/app", http.StatusSeeOther)
}

// parseHandles reads "@a, b c" into up to max valid, unique usernames (not your own).
func parseHandles(raw string, max int, self string) []string {
	var out []string
	seen := map[string]bool{strings.ToLower(self): true}
	for _, f := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' }) {
		h := strings.TrimPrefix(strings.TrimSpace(f), "@")
		h = strings.TrimPrefix(strings.TrimPrefix(h, "https://x.com/"), "https://twitter.com/")
		if !xapi.ValidHandle(h) || seen[strings.ToLower(h)] {
			continue
		}
		seen[strings.ToLower(h)] = true
		out = append(out, h)
		if len(out) == max {
			break
		}
	}
	return out
}

// ---------- reports ----------

func (s *Server) viewReport(w http.ResponseWriter, r *http.Request) {
	rep, ok, err := s.Store.GetReport(r.PathValue("id"))
	if err != nil || !ok {
		http.NotFound(w, r)
		return
	}
	if !rep.Shared {
		u, ok := s.currentUser(r)
		if !ok || !s.canSeeReports(u, rep.UserID) {
			http.NotFound(w, r) // don't reveal that a private report exists
			return
		}
	}
	// Client accounts of an agency show the agency's branding (white-label).
	var brand *model.Brand
	if acct, ok, _ := s.Store.GetUser(rep.UserID); ok && acct.OwnerID != "" {
		brand = s.brandFor(acct.OwnerID)
	}
	html, err := report.RenderBranded(rep, s.Cfg.BaseURL, brand)
	if err != nil {
		s.Log.Error("render report", "id", rep.ID, "err", err)
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(html)
}

func (s *Server) toggleShare(w http.ResponseWriter, r *http.Request, u model.User) {
	rep, ok, err := s.Store.GetReport(r.PathValue("id"))
	if err != nil || !ok || !s.canSeeReports(u, rep.UserID) {
		http.NotFound(w, r)
		return
	}
	rep.Shared = !rep.Shared
	if err := s.Store.SaveReport(rep); err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/r/"+rep.ID, http.StatusSeeOther)
}

// ---------- admin (testing before billing exists) ----------

// POST /admin/run?user=<x user id>&window=weekly|signup|midweek|test
func (s *Server) adminRun(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("user")
	u, ok, err := s.Store.GetUser(id)
	if err != nil || !ok {
		http.Error(w, "user not found", http.StatusNotFound)
		return
	}
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		loc = time.UTC
	}
	win := window.Weekly(time.Now(), loc)
	run := s.Runner.Run
	switch r.URL.Query().Get("window") {
	case "signup":
		win = window.Signup(time.Now(), loc)
	case "midweek":
		win, run = window.Midweek(time.Now(), loc), s.Runner.RunMidweek
	case "test":
		// A one-off report on the last 7 full days, for testing a plan's
		// report. Its own key, so it never blocks Friday's real report.
		win = window.Signup(time.Now(), loc)
		win.Key = "test-" + time.Now().UTC().Format("20060102-150405")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	rep, err := run(ctx, u.ID, win)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	fmt.Fprintf(w, "%s/r/%s\nx_reads=%d x_cost_usd=%.4f insights=%s dropped=%d\n",
		s.Cfg.BaseURL, rep.ID, rep.XPostReads, rep.XCostUSD, rep.Insights.Source, rep.Insights.Dropped)
}

// POST /admin/plan?user=<id>&plan=starter|creator|pro|agency|free
func (s *Server) adminPlan(w http.ResponseWriter, r *http.Request) {
	u, ok, err := s.Store.GetUser(r.URL.Query().Get("user"))
	if err != nil || !ok {
		http.Error(w, "user not found", http.StatusNotFound)
		return
	}
	switch p := r.URL.Query().Get("plan"); p {
	case "free", "starter", "creator", "agency":
		u.Plan = p
	default:
		http.Error(w, "bad plan", http.StatusBadRequest)
		return
	}
	if err := s.Store.UpsertUser(u); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	fmt.Fprintf(w, "@%s is now on %s\n", u.Username, u.Plan)
}

// POST /admin/credits?user=ID&n=1: gives test credits (server only, like the
// other admin calls). They expire after 12 months like bought ones.
func (s *Server) adminCredits(w http.ResponseWriter, r *http.Request) {
	u, ok, err := s.Store.GetUser(r.URL.Query().Get("user"))
	if err != nil || !ok {
		http.Error(w, "user not found", http.StatusNotFound)
		return
	}
	n, err := strconv.Atoi(r.URL.Query().Get("n"))
	if err != nil || n < 1 || n > 50 {
		http.Error(w, "n must be 1 to 50", http.StatusBadRequest)
		return
	}
	cr, ok := s.Store.(store.Credits)
	if !ok {
		http.Error(w, "no credit store", http.StatusInternalServerError)
		return
	}
	now := time.Now().UTC()
	id := fmt.Sprintf("admin-%d", now.UnixNano())
	var bal int
	err = cr.UpdateCredits(u.ID, func(l *credits.Ledger) error {
		l.AddPurchase(id, id, n, now)
		bal = l.Balance(now)
		return nil
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.Log.Info("admin credits", "user", u.ID, "n", n)
	fmt.Fprintf(w, "@%s got %d credit(s), balance %d\n", u.Username, n, bal)
}
