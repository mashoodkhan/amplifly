// Package billing connects plans to Dodo Payments (Merchant of Record).
//
// Flow: user picks a plan -> we create a Dodo checkout session with the user's
// id in metadata -> Dodo redirects back -> Dodo sends webhooks -> we set the
// user's plan from the subscription status. The webhook is the source of
// truth; the redirect only shows a "processing" message.
//
// API reference: docs.dodopayments.com (checkouts, subscriptions, customer portal, webhooks).
package billing

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	TestBaseURL = "https://test.dodopayments.com"
	LiveBaseURL = "https://live.dodopayments.com"
)

type Client struct {
	APIKey  string
	BaseURL string
	HTTP    *http.Client
}

func New(apiKey, env string) *Client {
	base := TestBaseURL
	if env == "live_mode" {
		base = LiveBaseURL
	}
	return &Client{APIKey: apiKey, BaseURL: base, HTTP: &http.Client{Timeout: 20 * time.Second}}
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("dodo %s %s: status %d: %s", method, path, resp.StatusCode, data)
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// CheckoutInput describes a new checkout.
type CheckoutInput struct {
	ProductID  string
	UserID     string // stored in metadata so the webhook can find the user
	Email      string // optional; Dodo asks for it at checkout if empty
	Name       string
	CustomerID string // reuse an existing Dodo customer if we have one
	ReturnURL  string
	Pack       string // credit pack key for one-time purchases, stored in metadata
}

// CreateCheckout returns the hosted checkout URL.
func (c *Client) CreateCheckout(ctx context.Context, in CheckoutInput) (string, error) {
	body := map[string]any{
		"product_cart": []map[string]any{{"product_id": in.ProductID, "quantity": 1}},
		"return_url":   in.ReturnURL,
		"metadata":     map[string]any{"user_id": in.UserID},
	}
	if in.Pack != "" {
		body["metadata"].(map[string]any)["pack"] = in.Pack
	}
	switch {
	case in.CustomerID != "":
		body["customer"] = map[string]any{"customer_id": in.CustomerID}
	case in.Email != "":
		cust := map[string]any{"email": in.Email}
		if in.Name != "" {
			cust["name"] = in.Name
		}
		body["customer"] = cust
	}
	var out struct {
		SessionID   string  `json:"session_id"`
		CheckoutURL *string `json:"checkout_url"`
	}
	if err := c.do(ctx, http.MethodPost, "/checkouts", body, &out); err != nil {
		return "", err
	}
	if out.CheckoutURL == nil || *out.CheckoutURL == "" {
		return "", errors.New("dodo: no checkout_url in response")
	}
	return *out.CheckoutURL, nil
}

// PortalLink returns a customer portal URL where users manage or cancel their subscription.
func (c *Client) PortalLink(ctx context.Context, customerID, returnURL string) (string, error) {
	path := "/customers/" + url.PathEscape(customerID) + "/customer-portal/session"
	if returnURL != "" {
		path += "?return_url=" + url.QueryEscape(returnURL)
	}
	var out struct {
		Link string `json:"link"`
	}
	if err := c.do(ctx, http.MethodPost, path, nil, &out); err != nil {
		return "", err
	}
	return out.Link, nil
}

// GetSubscription reads a subscription (we use its current product).
func (c *Client) GetSubscription(ctx context.Context, subscriptionID string) (Subscription, error) {
	var out Subscription
	err := c.do(ctx, http.MethodGet, "/subscriptions/"+url.PathEscape(subscriptionID), nil, &out)
	return out, err
}

// ChangePlan moves a subscription to another product now, charging or
// crediting the difference for the rest of the period. If the charge fails
// the plan stays as it was. The subscription.plan_changed webhook then
// updates the user's plan.
func (c *Client) ChangePlan(ctx context.Context, subscriptionID, productID string) error {
	return c.do(ctx, http.MethodPost, "/subscriptions/"+url.PathEscape(subscriptionID)+"/change-plan", map[string]any{
		"product_id":             productID,
		"quantity":               1,
		"proration_billing_mode": "prorated_immediately",
		"on_payment_failure":     "prevent_change",
	}, nil)
}

// CancelNow cancels a subscription immediately (used when a user deletes their account).
func (c *Client) CancelNow(ctx context.Context, subscriptionID string) error {
	return c.do(ctx, http.MethodPatch, "/subscriptions/"+url.PathEscape(subscriptionID),
		map[string]any{"status": "cancelled", "cancel_reason": "cancelled_by_customer"}, nil)
}

// ---------- webhooks ----------

// Event is the webhook envelope.
type Event struct {
	BusinessID string          `json:"business_id"`
	Type       string          `json:"type"`
	Timestamp  time.Time       `json:"timestamp"`
	Data       json.RawMessage `json:"data"`
}

// Subscription holds the fields we use from a Subscription payload.
type Subscription struct {
	PayloadType             string         `json:"payload_type"`
	SubscriptionID          string         `json:"subscription_id"`
	ProductID               string         `json:"product_id"`
	Status                  string         `json:"status"`
	NextBillingDate         time.Time      `json:"next_billing_date"`
	CancelAtNextBillingDate bool           `json:"cancel_at_next_billing_date"`
	Metadata                map[string]any `json:"metadata"`
	Customer                struct {
		CustomerID string `json:"customer_id"`
		Email      string `json:"email"`
		Name       string `json:"name"`
	} `json:"customer"`
}

// UserID returns the user id we put in checkout metadata.
func (s Subscription) UserID() string {
	if v, ok := s.Metadata["user_id"].(string); ok {
		return v
	}
	return ""
}

// Payment holds the fields we use from a Payment payload (payment.succeeded).
type Payment struct {
	PayloadType    string         `json:"payload_type"`
	PaymentID      string         `json:"payment_id"`
	Status         string         `json:"status"`
	SubscriptionID string         `json:"subscription_id"`
	Metadata       map[string]any `json:"metadata"`
	ProductCart    []struct {
		ProductID string `json:"product_id"`
		Quantity  int    `json:"quantity"`
	} `json:"product_cart"`
	Customer struct {
		CustomerID string `json:"customer_id"`
		Email      string `json:"email"`
	} `json:"customer"`
}

// UserID returns the user id we put in checkout metadata.
func (p Payment) UserID() string {
	if v, ok := p.Metadata["user_id"].(string); ok {
		return v
	}
	return ""
}

// Credits returns how many campaign credits a payment bought. byProduct maps
// credit-pack product ids to credits. If Dodo leaves the cart out, the pack
// key we put in checkout metadata is used (byKey maps pack keys to credits).
// Subscription payments buy no credits.
func (p Payment) Credits(byProduct, byKey map[string]int) int {
	if p.SubscriptionID != "" {
		return 0
	}
	n := 0
	for _, item := range p.ProductCart {
		q := max(item.Quantity, 1)
		n += byProduct[item.ProductID] * q
	}
	if len(p.ProductCart) == 0 {
		if k, ok := p.Metadata["pack"].(string); ok {
			n = byKey[k]
		}
	}
	return n
}

// Refund holds the fields we use from a Refund payload (refund.succeeded).
type Refund struct {
	RefundID  string `json:"refund_id"`
	PaymentID string `json:"payment_id"`
	Status    string `json:"status"`
}

var ErrBadSignature = errors.New("dodo webhook: invalid signature")

// Verify checks a webhook using the Standard Webhooks scheme:
// HMAC-SHA256 over "{webhook-id}.{webhook-timestamp}.{body}" with the
// base64-decoded secret (after the "whsec_" prefix), compared in constant time
// against any "v1,<sig>" entry, with a 5 minute timestamp tolerance.
func Verify(secret string, h http.Header, body []byte, now time.Time) error {
	id, ts, sigs := h.Get("webhook-id"), h.Get("webhook-timestamp"), h.Get("webhook-signature")
	if id == "" || ts == "" || sigs == "" {
		return ErrBadSignature
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return ErrBadSignature
	}
	if d := now.Sub(time.Unix(sec, 0)); d > 5*time.Minute || d < -5*time.Minute {
		return fmt.Errorf("dodo webhook: timestamp outside tolerance")
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	if err != nil {
		return fmt.Errorf("dodo webhook: bad secret format")
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte(id + "." + ts + "."))
	m.Write(body)
	want := m.Sum(nil)
	for _, entry := range strings.Fields(sigs) {
		v, sig, ok := strings.Cut(entry, ",")
		if !ok || v != "v1" {
			continue
		}
		got, err := base64.StdEncoding.DecodeString(sig)
		if err == nil && hmac.Equal(got, want) {
			return nil
		}
	}
	return ErrBadSignature
}

// Sign creates a signature header value (used in tests and local replays).
func Sign(secret, id, ts string, body []byte) string {
	key, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	m := hmac.New(sha256.New, key)
	m.Write([]byte(id + "." + ts + "."))
	m.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(m.Sum(nil))
}

// ---------- plan decisions ----------

// Decision is what a subscription event means for the user's plan.
type Decision struct {
	Plan       string    // plan to set
	PlanEndsAt time.Time // zero = no end; otherwise access lasts until then
}

// Decide maps a subscription state to a plan. productPlan maps product ids to plan names.
//
//   - active / renewed / plan changed / past_due (grace period): paid plan
//   - cancelled but still inside a paid period: keep plan until next_billing_date
//   - cancel_at_next_billing_date while active: keep plan, ends at next_billing_date
//   - on_hold / paused / failed / expired / cancelled at period end: free
func Decide(s Subscription, productPlan map[string]string, now time.Time) (Decision, bool) {
	plan, known := productPlan[s.ProductID]
	if !known {
		return Decision{}, false
	}
	switch s.Status {
	case "active", "past_due":
		d := Decision{Plan: plan}
		if s.CancelAtNextBillingDate && !s.NextBillingDate.IsZero() {
			d.PlanEndsAt = s.NextBillingDate
		}
		return d, true
	case "cancelled":
		if s.NextBillingDate.After(now) {
			return Decision{Plan: plan, PlanEndsAt: s.NextBillingDate}, true
		}
		return Decision{Plan: "free"}, true
	case "on_hold", "paused", "failed", "expired":
		return Decision{Plan: "free"}, true
	}
	return Decision{}, false // pending or unknown: change nothing
}
