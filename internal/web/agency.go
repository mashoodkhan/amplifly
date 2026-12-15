package web

import (
	"amplifly/internal/credits"
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"amplifly/internal/crypto"
	"amplifly/internal/model"
	"amplifly/internal/plans"
	"amplifly/internal/store"
	"amplifly/internal/window"
	"amplifly/internal/xapi"
)

// Agency plan: one subscription covers several X accounts. The owner shares an
// invite link; whoever opens it signs in with the client's X account, and that
// account is added under the owner. Added accounts have no billing of their
// own, get the owner's plan, and their reports are emailed to the owner.

const inviteTTL = 7 * 24 * time.Hour

func (s *Server) inviteToken(ownerID string, now time.Time) string {
	return crypto.Sign(s.Cfg.SessionSecret, fmt.Sprintf("invite:%s:%d", ownerID, now.Add(inviteTTL).Unix()))
}

func (s *Server) inviteURL(ownerID string) string {
	return s.Cfg.BaseURL + "/auth/x/login?invite=" + url.QueryEscape(s.inviteToken(ownerID, time.Now()))
}

// parseInvite returns the owner ID from a valid, unexpired invite token.
func (s *Server) parseInvite(tok string, now time.Time) (string, bool) {
	v, ok := crypto.Verify(s.Cfg.SessionSecret, tok)
	if !ok {
		return "", false
	}
	parts := strings.Split(v, ":")
	if len(parts) != 3 || parts[0] != "invite" || parts[1] == "" {
		return "", false
	}
	exp, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || now.Unix() > exp {
		return "", false
	}
	return parts[1], true
}

// slotsFor returns how many client accounts the owner may add on their current plan.
func slotsFor(owner model.User, now time.Time) int {
	n := plans.Get(plans.Effective(owner, now)).Accounts - 1 // minus the owner's own account
	if n < 0 {
		return 0
	}
	return n
}

var msgTmpl = template.Must(template.New("msg").Parse(layoutTop + `
<section><div class="card" style="max-width:620px"><h2>{{.Title}}</h2><p class="sub">{{.Body}}</p>
<p><a class="btn ghost" href="/">Go to {{.Product}}</a></p></div></section>` + layoutBottom))

func (s *Server) message(w http.ResponseWriter, r *http.Request, status int, title, body string) {
	d := struct {
		pageData
		Title, Body string
	}{s.data(r), title, body}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	msgTmpl.Execute(w, d)
}

// linkAccount runs at the end of OAuth when the login came from an invite link.
func (s *Server) linkAccount(w http.ResponseWriter, r *http.Request, ownerID string, acct model.Account, tok xapi.Token) {
	now := time.Now()
	s.linkMu.Lock()
	defer s.linkMu.Unlock()

	owner, ok, err := s.Store.GetUser(ownerID)
	if err != nil || !ok {
		s.message(w, r, http.StatusNotFound, "Invite not valid", "The account that sent this invite no longer exists.")
		return
	}
	slots := slotsFor(owner, now)
	if slots == 0 {
		s.message(w, r, http.StatusForbidden, "Invite not active",
			"@"+owner.Username+" needs agency mode switched on to add accounts. Ask them to check, then try the link again.")
		return
	}
	if acct.ID == owner.ID {
		s.message(w, r, http.StatusBadRequest, "That's the agency's own account",
			"You signed in as @"+acct.Username+", which already owns this plan. To add a client, sign in to X as the client account first (or send this link to the client), then open the link again.")
		return
	}

	u, existed, err := s.Store.GetUser(acct.ID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	alreadyOurs := existed && u.OwnerID == owner.ID
	if existed && !alreadyOurs {
		switch {
		case u.OwnerID != "":
			s.message(w, r, http.StatusConflict, "Already managed", "@"+acct.Username+" is already connected to another agency. It has to be removed there first.")
			return
		case plans.Effective(u, now) != "free":
			s.message(w, r, http.StatusConflict, "This account has its own plan",
				"@"+acct.Username+" pays for its own plan. Cancel it first (it stays active until the period ends), then open the link again.")
			return
		case len(store.Linked(s.Store, u.ID)) > 0:
			s.message(w, r, http.StatusConflict, "This account is an agency", "@"+acct.Username+" manages other accounts, so it can't be added under another agency.")
			return
		}
	}
	if !alreadyOurs && len(store.Linked(s.Store, owner.ID)) >= slots {
		s.message(w, r, http.StatusForbidden, "No free slots",
			fmt.Sprintf("@%s has already added %d client accounts, the most agency mode allows. They can remove one from their dashboard to make room.", owner.Username, slots))
		return
	}

	if !existed {
		u = model.User{ID: acct.ID, Plan: "free", CreatedAt: now, Timezone: owner.Timezone}
	}
	u.OwnerID = owner.ID
	u.Username, u.Name = acct.Username, acct.Name
	if u.AccessTokenEnc, err = s.Box.Seal(tok.AccessToken); err == nil {
		u.RefreshTokenEnc, err = s.Box.Seal(tok.RefreshToken)
	}
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	u.TokenExpiry = tok.Expiry
	if err := s.Store.UpsertUser(u); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	s.Log.Info("agency account linked", "owner", owner.Username, "account", u.Username)

	// First report straight away (paid plan, so no free-report guards). On
	// pay-as-you-go it's charged like a weekly report, and refunded if it fails.
	if reps, _ := s.Store.ListReports(u.ID); len(reps) == 0 && s.Runner != nil {
		var used map[string]int
		if plans.Get(plans.Effective(owner, now)).PayPerUse {
			cs, ok := s.Store.(store.Credits)
			err := errors.New("credits unavailable")
			if ok {
				err = cs.UpdateCredits(owner.ID, func(l *credits.Ledger) error {
					var e error
					used, e = l.Spend(plans.CreditsWeeklyReport, now)
					return e
				})
			}
			if err != nil {
				u.FreeReportNote = "Reports for this account start once @" + owner.Username + " has credits."
				s.Store.UpsertUser(u)
				if cur, ok := s.currentUser(r); ok && cur.ID == owner.ID {
					http.Redirect(w, r, "/app?linked="+url.QueryEscape(u.Username)+"&nocredits=1", http.StatusSeeOther)
					return
				}
				s.message(w, r, http.StatusOK, "You're connected", "@"+u.Username+" is connected to @"+owner.Username+". Reports start once they add credits.")
				return
			}
		}
		go func(id, tz, payer string, used map[string]int) {
			loc, err := time.LoadLocation(tz)
			if err != nil {
				loc = time.UTC
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			if _, err := s.Runner.Run(ctx, id, window.Signup(time.Now(), loc)); err != nil {
				s.Log.Error("linked account first report failed", "user", id, "err", err)
				if cs, ok := s.Store.(store.Credits); ok && used != nil {
					cs.UpdateCredits(payer, func(l *credits.Ledger) error { l.Refund(used, time.Now()); return nil })
				}
			}
		}(u.ID, u.Timezone, owner.ID, used)
	}

	if cur, ok := s.currentUser(r); ok && cur.ID == owner.ID {
		http.Redirect(w, r, "/app?linked="+url.QueryEscape(u.Username), http.StatusSeeOther)
		return
	}
	s.message(w, r, http.StatusOK, "You're connected",
		"@"+u.Username+" is now connected to @"+owner.Username+"'s "+s.Cfg.ProductName+
			" agency account. They'll get a report on this account every Friday. Access is read-only, and you can revoke it any time in your X settings under Connected apps. You can close this tab.")
}

// revokeTokens disconnects an X account (best effort).
func (s *Server) revokeTokens(ctx context.Context, u model.User) {
	for _, t := range []struct{ enc, hint string }{{u.RefreshTokenEnc, "refresh_token"}, {u.AccessTokenEnc, "access_token"}} {
		if tok, err := s.Box.Open(t.enc); err == nil && tok != "" {
			if err := s.OAuth.Revoke(ctx, tok, t.hint); err != nil {
				s.Log.Warn("revoke x token", "user", u.Username, "err", err)
			}
		}
	}
}

// POST /app/accounts/{id}/remove: the owner removes a client account and its data.
func (s *Server) removeLinked(w http.ResponseWriter, r *http.Request, owner model.User) {
	u, ok, err := s.Store.GetUser(r.PathValue("id"))
	if err != nil || !ok || u.OwnerID != owner.ID {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	s.revokeTokens(ctx, u)
	if err := s.Store.DeleteUser(u.ID); err != nil {
		s.Log.Error("remove linked account", "owner", owner.Username, "account", u.Username, "err", err)
		http.Error(w, "couldn't remove the account, please try again", http.StatusInternalServerError)
		return
	}
	s.Log.Info("agency account removed", "owner", owner.Username, "account", u.Username)
	http.Redirect(w, r, "/app?removed="+url.QueryEscape(u.Username), http.StatusSeeOther)
}

// canSeeReports reports whether viewer may see the reports of account userID:
// their own, or an account they added as an agency.
func (s *Server) canSeeReports(viewer model.User, userID string) bool {
	if viewer.ID == userID {
		return true
	}
	u, ok, err := s.Store.GetUser(userID)
	return err == nil && ok && u.OwnerID != "" && u.OwnerID == viewer.ID
}

// loginPlan is the plan picked before signing in: ?plan=creator, or
// ?agency=1 for pay-as-you-go agency mode.
func loginPlan(r *http.Request) string {
	if r.URL.Query().Get("agency") == "1" {
		return "agency"
	}
	if r.URL.Query().Get("brand") == "1" {
		return "brand"
	}
	return r.URL.Query().Get("plan")
}

// POST /app/agency/start turns on pay-as-you-go agency mode. There's no
// subscription: weekly reports for each account are paid with credits.
func (s *Server) agencyStart(w http.ResponseWriter, r *http.Request, u model.User) {
	if u.OwnerID != "" {
		http.Redirect(w, r, "/app", http.StatusSeeOther)
		return
	}
	if p := plans.Effective(u, time.Now()); p != "free" && p != "agency" {
		s.message(w, r, http.StatusBadRequest, "Cancel your plan first",
			"Agency mode is pay as you go. Cancel your "+plans.Get(p).Name+" plan in Manage billing, then switch on agency mode.")
		return
	}
	u.Plan, u.PlanEndsAt = "agency", time.Time{}
	if err := s.Store.UpsertUser(u); err != nil {
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/app?agency=on", http.StatusSeeOther)
}

// POST /app/agency/stop turns agency mode off. Client accounts stay but their
// weekly reports stop; unused credits stay on the account.
func (s *Server) agencyStop(w http.ResponseWriter, r *http.Request, u model.User) {
	if u.Plan == "agency" {
		u.Plan = ""
		if err := s.Store.UpsertUser(u); err != nil {
			http.Error(w, "could not save", http.StatusInternalServerError)
			return
		}
	}
	http.Redirect(w, r, "/app?agency=off", http.StatusSeeOther)
}
