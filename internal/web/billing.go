package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"amplifly/internal/billing"
	"amplifly/internal/credits"
	"amplifly/internal/model"
	"amplifly/internal/plans"
	"amplifly/internal/store"
)

// POST /billing/checkout  (form: plan, interval=month|year)
func (s *Server) checkout(w http.ResponseWriter, r *http.Request, u model.User) {
	if s.Billing == nil {
		http.Error(w, "billing is not configured", http.StatusServiceUnavailable)
		return
	}
	if u.OwnerID != "" {
		http.Error(w, "this account is on an agency plan", http.StatusBadRequest)
		return
	}
	plan, interval := r.FormValue("plan"), r.FormValue("interval")
	if interval != "year" {
		interval = "month"
	}
	productID := s.Cfg.DodoProductFor[plan+":"+interval]
	if productID == "" {
		http.Error(w, "unknown plan", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	link, err := s.Billing.CreateCheckout(ctx, billing.CheckoutInput{
		ProductID: productID, UserID: u.ID, Email: u.Email, Name: u.Name,
		CustomerID: u.DodoCustomerID, ReturnURL: s.Cfg.BaseURL + "/app?checkout=done",
	})
	if err != nil {
		s.Log.Error("create checkout", "user", u.Username, "err", err)
		http.Redirect(w, r, "/app?checkout=error", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, link, http.StatusSeeOther)
}

// POST /billing/change (form: plan=starter|creator)
// Switches a paying user's subscription to the other plan, same billing
// interval. The plan itself changes only when Dodo's webhook confirms it.
func (s *Server) changePlan(w http.ResponseWriter, r *http.Request, u model.User) {
	if s.Billing == nil || u.DodoSubscriptionID == "" || u.OwnerID != "" {
		http.Redirect(w, r, "/app", http.StatusSeeOther)
		return
	}
	target := r.FormValue("plan")
	if _, ok := plans.PriceUSD[target]; !ok || target == plans.Effective(u, time.Now()) {
		http.Redirect(w, r, "/app", http.StatusSeeOther)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	sub, err := s.Billing.GetSubscription(ctx, u.DodoSubscriptionID)
	if err != nil {
		s.Log.Error("read subscription", "user", u.Username, "err", err)
		http.Redirect(w, r, "/app?change=error", http.StatusSeeOther)
		return
	}
	interval := "month"
	for key, id := range s.Cfg.DodoProductFor {
		if id == sub.ProductID && strings.HasSuffix(key, ":year") {
			interval = "year"
		}
	}
	productID := s.Cfg.DodoProductFor[target+":"+interval]
	if productID == "" || productID == sub.ProductID {
		http.Redirect(w, r, "/app", http.StatusSeeOther)
		return
	}
	if err := s.Billing.ChangePlan(ctx, u.DodoSubscriptionID, productID); err != nil {
		s.Log.Error("change plan", "user", u.Username, "to", target, "err", err)
		http.Redirect(w, r, "/app?change=error", http.StatusSeeOther)
		return
	}
	s.Log.Info("plan change requested", "user", u.Username, "to", target, "interval", interval)
	http.Redirect(w, r, "/app?change="+url.QueryEscape(target), http.StatusSeeOther)
}

// POST /billing/credits  (form: pack=credits10|credits50|credits200)
// One-time checkout for a credit pack. Credits are added by the
// payment.succeeded webhook, never by the redirect.
func (s *Server) buyCredits(w http.ResponseWriter, r *http.Request, u model.User) {
	if s.Billing == nil {
		http.Error(w, "billing is not configured", http.StatusServiceUnavailable)
		return
	}
	if u.OwnerID != "" {
		http.Error(w, "this account is managed by an agency; the agency account buys credits", http.StatusBadRequest)
		return
	}
	pack, ok := plans.PackByKey(r.FormValue("pack"))
	productID := s.Cfg.DodoPackFor[pack.Key]
	if !ok || productID == "" {
		http.Error(w, "unknown credit pack", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	link, err := s.Billing.CreateCheckout(ctx, billing.CheckoutInput{
		ProductID: productID, UserID: u.ID, Email: u.Email, Name: u.Name, Pack: pack.Key,
		CustomerID: u.DodoCustomerID, ReturnURL: s.Cfg.BaseURL + "/app/campaigns?credits=processing",
	})
	if err != nil {
		s.Log.Error("create credits checkout", "user", u.Username, "err", err)
		http.Redirect(w, r, "/app/campaigns?credits=error", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, link, http.StatusSeeOther)
}

// POST /billing/portal: Dodo's customer portal to change plan, update card or cancel.
func (s *Server) portal(w http.ResponseWriter, r *http.Request, u model.User) {
	if s.Billing == nil || u.DodoCustomerID == "" {
		http.Redirect(w, r, "/app", http.StatusSeeOther)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	link, err := s.Billing.PortalLink(ctx, u.DodoCustomerID, s.Cfg.BaseURL+"/app")
	if err != nil {
		s.Log.Error("portal link", "user", u.Username, "err", err)
		http.Error(w, "couldn't open billing, please try again", http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, link, http.StatusSeeOther)
}

// POST /webhooks/dodo: the only place a user's plan changes.
func (s *Server) dodoWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	if err := billing.Verify(s.Cfg.DodoWebhookSecret, r.Header, body, time.Now()); err != nil {
		s.Log.Warn("dodo webhook rejected", "err", err)
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}
	var ev billing.Event
	if err := json.Unmarshal(body, &ev); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	switch {
	case ev.Type == "payment.succeeded" || ev.Type == "refund.succeeded":
		var err error
		if ev.Type == "payment.succeeded" {
			err = s.applyPayment(ev)
		} else {
			err = s.applyRefund(ev)
		}
		if err != nil {
			s.Log.Error("apply "+ev.Type, "err", err)
			http.Error(w, "retry later", http.StatusInternalServerError) // Dodo retries
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	case !strings.HasPrefix(ev.Type, "subscription."):
		w.WriteHeader(http.StatusOK) // other events: nothing to change
		return
	}
	var sub billing.Subscription
	if err := json.Unmarshal(ev.Data, &sub); err != nil {
		http.Error(w, "bad subscription payload", http.StatusBadRequest)
		return
	}
	if err := s.applySubscription(ev, sub); err != nil {
		s.Log.Error("apply subscription", "type", ev.Type, "sub", sub.SubscriptionID, "err", err)
		http.Error(w, "retry later", http.StatusInternalServerError) // Dodo retries
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) applySubscription(ev billing.Event, sub billing.Subscription) error {
	s.billingMu.Lock() // serialise plan updates
	defer s.billingMu.Unlock()

	u, ok, err := s.findBillingUser(sub)
	if err != nil {
		return err
	}
	if !ok {
		s.Log.Warn("subscription for unknown or deleted user", "sub", sub.SubscriptionID, "type", ev.Type)
		return nil // acknowledge, nothing to update
	}
	if !ev.Timestamp.IsZero() && ev.Timestamp.Before(u.LastBillingEventAt) {
		s.Log.Info("ignoring out-of-order webhook", "user", u.Username, "type", ev.Type)
		return nil
	}
	d, ok := billing.Decide(sub, s.Cfg.DodoProducts, time.Now())
	if !ok {
		s.Log.Info("subscription event changes nothing", "user", u.Username, "type", ev.Type, "status", sub.Status, "product", sub.ProductID)
		return nil
	}
	// An event from another subscription (an old failed or cancelled one)
	// must never take away the plan of the one that is active now. A new
	// subscription becoming active does take over.
	if u.DodoSubscriptionID != "" && sub.SubscriptionID != u.DodoSubscriptionID &&
		plans.Effective(u, time.Now()) != "free" && (d.Plan == "free" || !d.PlanEndsAt.IsZero()) {
		s.Log.Info("ignoring event from another subscription", "user", u.Username, "type", ev.Type, "sub", sub.SubscriptionID)
		return nil
	}
	u.Plan, u.PlanEndsAt = d.Plan, d.PlanEndsAt
	u.DodoSubscriptionID = sub.SubscriptionID
	if sub.Customer.CustomerID != "" {
		u.DodoCustomerID = sub.Customer.CustomerID
	}
	if u.Email == "" && sub.Customer.Email != "" {
		u.Email = sub.Customer.Email // so Friday emails work without asking again
	}
	if !ev.Timestamp.IsZero() {
		u.LastBillingEventAt = ev.Timestamp
	}
	s.Log.Info("plan updated", "user", u.Username, "type", ev.Type, "status", sub.Status, "plan", u.Plan, "ends", u.PlanEndsAt)
	return s.Store.UpsertUser(u)
}

// packCredits maps credit-pack product ids and pack keys to credits.
func (s *Server) packCredits() (byProduct, byKey map[string]int) {
	byProduct, byKey = map[string]int{}, map[string]int{}
	for _, p := range plans.Packs {
		byKey[p.Key] = p.Credits
		if id := s.Cfg.DodoPackFor[p.Key]; id != "" {
			byProduct[id] = p.Credits
		}
	}
	return byProduct, byKey
}

// applyPayment adds the credits a pack payment bought. Payments for
// subscriptions buy nothing here. Safe to receive twice.
func (s *Server) applyPayment(ev billing.Event) error {
	var p billing.Payment
	if err := json.Unmarshal(ev.Data, &p); err != nil {
		s.Log.Warn("bad payment payload", "err", err)
		return nil // retrying won't fix it
	}
	if p.Status != "" && p.Status != "succeeded" {
		return nil
	}
	n := p.Credits(s.packCredits())
	if n == 0 || p.PaymentID == "" {
		return nil
	}
	cs, ok := s.Store.(store.Credits)
	if !ok {
		return errors.New("store has no credits")
	}
	s.billingMu.Lock()
	defer s.billingMu.Unlock()
	u, ok, err := s.findPaymentUser(p)
	if err != nil {
		return err
	}
	if !ok {
		s.Log.Warn("credit payment for unknown or deleted user", "payment", p.PaymentID)
		return nil
	}
	added := false
	err = cs.UpdateCredits(u.ID, func(l *credits.Ledger) error {
		if l.HasPayment(p.PaymentID) {
			return nil
		}
		l.AddPurchase("g_"+p.PaymentID, p.PaymentID, n, time.Now())
		added = true
		return nil
	})
	if err != nil {
		return err
	}
	if added {
		s.Log.Info("credits added", "user", u.Username, "credits", n, "payment", p.PaymentID)
		if u.DodoCustomerID == "" && p.Customer.CustomerID != "" {
			u.DodoCustomerID = p.Customer.CustomerID
			if u.Email == "" {
				u.Email = p.Customer.Email
			}
			return s.Store.UpsertUser(u)
		}
	}
	return nil
}

// applyRefund removes the unspent credits of a refunded pack payment.
func (s *Server) applyRefund(ev billing.Event) error {
	var rf billing.Refund
	if err := json.Unmarshal(ev.Data, &rf); err != nil || rf.PaymentID == "" {
		return nil
	}
	if rf.Status != "" && rf.Status != "succeeded" {
		return nil
	}
	cs, ok := s.Store.(store.Credits)
	if !ok {
		return nil
	}
	s.billingMu.Lock()
	defer s.billingMu.Unlock()
	uid, ok := cs.CreditPaymentOwner(rf.PaymentID)
	if !ok {
		return nil // not a credit pack (or already gone)
	}
	removed := 0
	err := cs.UpdateCredits(uid, func(l *credits.Ledger) error {
		removed = l.RevokePayment(rf.PaymentID)
		return nil
	})
	if err == nil {
		s.Log.Info("credits removed after refund", "user_id", uid, "credits", removed, "payment", rf.PaymentID)
	}
	return err
}

// findPaymentUser matches by the user id in checkout metadata, then by Dodo customer id.
func (s *Server) findPaymentUser(p billing.Payment) (model.User, bool, error) {
	if id := p.UserID(); id != "" {
		return s.Store.GetUser(id)
	}
	return s.findBillingUser(billing.Subscription{Customer: struct {
		CustomerID string `json:"customer_id"`
		Email      string `json:"email"`
		Name       string `json:"name"`
	}{CustomerID: p.Customer.CustomerID}})
}

// findBillingUser matches by the user id we put in checkout metadata, then by Dodo customer id.
func (s *Server) findBillingUser(sub billing.Subscription) (model.User, bool, error) {
	if id := sub.UserID(); id != "" {
		return s.Store.GetUser(id)
	}
	users, err := s.Store.ListUsers()
	if err != nil {
		return model.User{}, false, err
	}
	for _, u := range users {
		if (sub.Customer.CustomerID != "" && u.DodoCustomerID == sub.Customer.CustomerID) ||
			(sub.SubscriptionID != "" && u.DodoSubscriptionID == sub.SubscriptionID) {
			return u, true, nil
		}
	}
	return model.User{}, false, nil
}

// POST /app/delete: cancel subscription, revoke X access, delete everything.
func (s *Server) deleteAccount(w http.ResponseWriter, r *http.Request, u model.User) {
	if strings.TrimSpace(r.FormValue("confirm")) != "DELETE" {
		http.Redirect(w, r, "/app", http.StatusSeeOther)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	// 1. Stop billing first, so a failed delete never leaves someone paying.
	if u.DodoSubscriptionID != "" && s.Billing != nil {
		if err := s.Billing.CancelNow(ctx, u.DodoSubscriptionID); err != nil {
			s.Log.Error("cancel subscription on delete", "user", u.Username, "err", err)
			http.Error(w, "We couldn't cancel your subscription automatically, so nothing was deleted. Please try again or email "+s.Cfg.SupportEmail+".", http.StatusBadGateway)
			return
		}
	}
	// 2. Agency: remove the client accounts this user added, with their data.
	for _, c := range store.Linked(s.Store, u.ID) {
		s.revokeTokens(ctx, c)
		if err := s.Store.DeleteUser(c.ID); err != nil {
			s.Log.Error("delete linked account", "owner", u.Username, "account", c.Username, "err", err)
			http.Error(w, "Something went wrong deleting your data. Please email "+s.Cfg.SupportEmail+".", http.StatusInternalServerError)
			return
		}
	}
	// 3. Revoke X access (best effort; the user can also revoke in X settings).
	s.revokeTokens(ctx, u)
	// 4. Delete data.
	if err := s.Store.DeleteUser(u.ID); err != nil {
		s.Log.Error("delete user", "user", u.Username, "err", err)
		http.Error(w, "Something went wrong deleting your data. Please email "+s.Cfg.SupportEmail+".", http.StatusInternalServerError)
		return
	}
	s.Log.Info("account deleted", "user_id", u.ID)
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1})
	http.Redirect(w, r, "/?deleted=1", http.StatusSeeOther)
}
