package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"amplifly/internal/billing"
	"amplifly/internal/model"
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
	if !strings.HasPrefix(ev.Type, "subscription.") {
		w.WriteHeader(http.StatusOK) // payments, refunds etc.: nothing to change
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
