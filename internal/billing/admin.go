package billing

// Setup-time calls: list and create products and the webhook endpoint.
// Used by `server dodo-setup` and `server check`, never by the web app.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Product is the part of a Dodo product the setup tools care about.
type Product struct {
	ProductID   string         `json:"product_id"`
	Name        string         `json:"name"`
	Price       int            `json:"price"` // smallest currency unit (cents)
	Currency    string         `json:"currency"`
	IsRecurring bool           `json:"is_recurring"`
	Metadata    map[string]any `json:"metadata"`
	PriceDetail *struct {
		Type                     string `json:"type"`
		Price                    int    `json:"price"`
		Currency                 string `json:"currency"`
		PaymentFrequencyCount    int    `json:"payment_frequency_count"`
		PaymentFrequencyInterval string `json:"payment_frequency_interval"`
	} `json:"price_detail"`
}

// Cents returns the product's price in cents.
func (p Product) Cents() int {
	if p.PriceDetail != nil && p.PriceDetail.Price > 0 {
		return p.PriceDetail.Price
	}
	return p.Price
}

// Interval returns "Month", "Year", ... when known.
func (p Product) Interval() string {
	if p.PriceDetail != nil {
		return p.PriceDetail.PaymentFrequencyInterval
	}
	return ""
}

// MetaString returns a metadata value as a string.
func (p Product) MetaString(k string) string {
	if v, ok := p.Metadata[k]; ok {
		return fmt.Sprint(v)
	}
	return ""
}

// ListRecurringProducts returns every subscription product (all pages).
func (c *Client) ListRecurringProducts(ctx context.Context) ([]Product, error) {
	return c.listProducts(ctx, true)
}

// ListOneTimeProducts returns every one-time product (credit packs).
func (c *Client) ListOneTimeProducts(ctx context.Context) ([]Product, error) {
	return c.listProducts(ctx, false)
}

func (c *Client) listProducts(ctx context.Context, recurring bool) ([]Product, error) {
	var all []Product
	for page := 0; page < 50; page++ {
		var out struct {
			Items []Product `json:"items"`
		}
		q := url.Values{"recurring": {fmt.Sprint(recurring)}, "page_size": {"100"}, "page_number": {fmt.Sprint(page)}}
		if err := c.do(ctx, http.MethodGet, "/products?"+q.Encode(), nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Items...)
		if len(out.Items) < 100 {
			break
		}
	}
	return all, nil
}

// NewSubscription describes a subscription product to create.
type NewSubscription struct {
	Name        string
	Description string
	Cents       int
	Interval    string // "Month" or "Year"
	Metadata    map[string]string
}

// CreateSubscriptionProduct creates a USD subscription that renews until cancelled.
func (c *Client) CreateSubscriptionProduct(ctx context.Context, in NewSubscription) (string, error) {
	body := map[string]any{
		"name":         in.Name,
		"description":  in.Description,
		"tax_category": "saas",
		"metadata":     in.Metadata,
		"price": map[string]any{
			"type":                         "recurring_price",
			"currency":                     "USD",
			"price":                        in.Cents,
			"discount_bps":                 0,
			"purchasing_power_parity":      false, // no local-currency discounts: margins assume these USD prices
			"tax_inclusive":                true,
			"payment_frequency_count":      1,
			"payment_frequency_interval":   in.Interval,
			"subscription_period_count":    20, // renews until cancelled (Dodo's recommended maximum)
			"subscription_period_interval": "Year",
			"trial_period_days":            0,
		},
	}
	var out struct {
		ProductID string `json:"product_id"`
	}
	if err := c.do(ctx, http.MethodPost, "/products", body, &out); err != nil {
		return "", err
	}
	if out.ProductID == "" {
		return "", fmt.Errorf("dodo: no product_id in response")
	}
	return out.ProductID, nil
}

// NewOneTime describes a one-time product to create (a credit pack).
type NewOneTime struct {
	Name        string
	Description string
	Cents       int
	Metadata    map[string]string
}

// CreateOneTimeProduct creates a USD product paid once.
func (c *Client) CreateOneTimeProduct(ctx context.Context, in NewOneTime) (string, error) {
	body := map[string]any{
		"name":         in.Name,
		"description":  in.Description,
		"tax_category": "saas",
		"metadata":     in.Metadata,
		"price": map[string]any{
			"type":                    "one_time_price",
			"currency":                "USD",
			"price":                   in.Cents,
			"discount":                0,
			"purchasing_power_parity": false, // margins assume these USD prices
			"tax_inclusive":           true,
		},
	}
	var out struct {
		ProductID string `json:"product_id"`
	}
	if err := c.do(ctx, http.MethodPost, "/products", body, &out); err != nil {
		return "", err
	}
	if out.ProductID == "" {
		return "", fmt.Errorf("dodo: no product_id in response")
	}
	return out.ProductID, nil
}

// Webhook is a webhook endpoint registered with Dodo.
type Webhook struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// ListWebhooks returns the registered webhook endpoints.
func (c *Client) ListWebhooks(ctx context.Context) ([]Webhook, error) {
	var raw json.RawMessage
	if err := c.do(ctx, http.MethodGet, "/webhooks", nil, &raw); err != nil {
		return nil, err
	}
	// Accept {"data":[...]}, {"items":[...]} or a bare list.
	var wrapped struct {
		Data  []Webhook `json:"data"`
		Items []Webhook `json:"items"`
	}
	if json.Unmarshal(raw, &wrapped) == nil && (wrapped.Data != nil || wrapped.Items != nil) {
		return append(wrapped.Data, wrapped.Items...), nil
	}
	var list []Webhook
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("dodo: unexpected webhooks list: %w", err)
	}
	return list, nil
}

// SubscriptionEvents are the webhook events the app acts on: subscription
// changes, plus credit pack payments and their refunds.
var SubscriptionEvents = []string{
	"subscription.active", "subscription.renewed", "subscription.on_hold", "subscription.cancelled",
	"subscription.failed", "subscription.expired", "subscription.plan_changed",
	"payment.succeeded", "refund.succeeded",
}

// CreateWebhook registers url for subscription events and returns its id.
func (c *Client) CreateWebhook(ctx context.Context, endpoint string) (string, error) {
	body := map[string]any{"url": endpoint, "description": "Amplifly subscriptions and credit packs", "filter_types": SubscriptionEvents}
	var out Webhook
	err := c.do(ctx, http.MethodPost, "/webhooks", body, &out)
	if err != nil {
		// Event names can change; fall back to all events (the app ignores the rest).
		body = map[string]any{"url": endpoint, "description": "Amplifly subscriptions and credit packs"}
		if err2 := c.do(ctx, http.MethodPost, "/webhooks", body, &out); err2 != nil {
			return "", err
		}
	}
	if out.ID == "" {
		return "", fmt.Errorf("dodo: no webhook id in response")
	}
	return out.ID, nil
}

// WebhookSecret returns the whsec_ signing secret of a webhook.
func (c *Client) WebhookSecret(ctx context.Context, id string) (string, error) {
	var out struct {
		Secret string `json:"secret"`
	}
	if err := c.do(ctx, http.MethodGet, "/webhooks/"+url.PathEscape(id)+"/secret", nil, &out); err != nil {
		return "", err
	}
	return out.Secret, nil
}
