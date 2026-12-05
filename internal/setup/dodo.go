// Package setup holds the one-off commands that make launch plug-and-play:
// `server dodo-setup` creates the billing products and webhook, and
// `server check` tests every setting and API key against the real services.
package setup

import (
	"context"
	"fmt"
	"io"
	"strings"

	"amplifly/internal/billing"
	"amplifly/internal/config"
	"amplifly/internal/plans"
)

// DodoProducts is what dodo-setup needs from the Dodo client (fakeable in tests).
type DodoProducts interface {
	ListRecurringProducts(ctx context.Context) ([]billing.Product, error)
	CreateSubscriptionProduct(ctx context.Context, in billing.NewSubscription) (string, error)
	ListOneTimeProducts(ctx context.Context) ([]billing.Product, error)
	CreateOneTimeProduct(ctx context.Context, in billing.NewOneTime) (string, error)
	ListWebhooks(ctx context.Context) ([]billing.Webhook, error)
	CreateWebhook(ctx context.Context, url string) (string, error)
	WebhookSecret(ctx context.Context, id string) (string, error)
}

// ProductEnv is the env var holding a plan's product id, e.g. DODO_PRODUCT_CREATOR_MONTHLY.
func ProductEnv(plan, interval string) string {
	iv := "MONTHLY"
	if interval == "year" {
		iv = "YEARLY"
	}
	return "DODO_PRODUCT_" + strings.ToUpper(plan) + "_" + iv
}

func title(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func productName(product, plan, interval string) string {
	label := "monthly"
	if interval == "year" {
		label = "yearly"
	}
	return fmt.Sprintf("%s %s (%s)", product, title(plan), label)
}

// DodoSetup makes sure every paid plan has a monthly and a yearly product with
// the site's prices, and that the webhook points at baseURL. It reuses what
// already exists, so running it twice changes nothing. Env lines (KEY=value)
// go to env; progress goes to log.
func DodoSetup(ctx context.Context, d DodoProducts, product, baseURL string, env, log io.Writer) error {
	existing, err := d.ListRecurringProducts(ctx)
	if err != nil {
		return fmt.Errorf("listing products (is DODO_API_KEY a key for DODO_ENV's mode?): %w", err)
	}
	byKey := map[string]billing.Product{}
	for _, p := range existing {
		if k := p.MetaString("amplifly_key"); k != "" {
			byKey[k] = p
		}
	}
	byName := map[string]billing.Product{}
	for _, p := range existing {
		byName[p.Name] = p
	}

	for _, plan := range plans.Paid {
		for i, interval := range []string{"month", "year"} {
			key := plan + ":" + interval
			cents := plans.PriceUSD[plan][i] * 100
			name := productName(product, plan, interval)
			p, ok := byKey[key]
			if !ok {
				p, ok = byName[name]
			}
			if ok {
				if p.Cents() != cents {
					fmt.Fprintf(log, "! %s exists (%s) but costs %d cents, the site says %d. Fix the price in Dodo or archive it and run this again.\n", name, p.ProductID, p.Cents(), cents)
				} else {
					fmt.Fprintf(log, "= %s already exists: %s\n", name, p.ProductID)
				}
				fmt.Fprintf(env, "%s=%s\n", ProductEnv(plan, interval), p.ProductID)
				continue
			}
			ivl := "Month"
			if interval == "year" {
				ivl = "Year"
			}
			id, err := d.CreateSubscriptionProduct(ctx, billing.NewSubscription{
				Name:        name,
				Description: fmt.Sprintf("%s %s plan, billed %sly. Cancel any time.", product, title(plan), interval),
				Cents:       cents, Interval: ivl,
				Metadata: map[string]string{"amplifly_key": key},
			})
			if err != nil {
				return fmt.Errorf("creating %s: %w", name, err)
			}
			fmt.Fprintf(log, "+ created %s: %s ($%d)\n", name, id, cents/100)
			fmt.Fprintf(env, "%s=%s\n", ProductEnv(plan, interval), id)
		}
	}

	if err := packSetup(ctx, d, product, env, log); err != nil {
		return err
	}

	endpoint := strings.TrimRight(baseURL, "/") + "/webhooks/dodo"
	if !strings.HasPrefix(endpoint, "https://") {
		fmt.Fprintf(log, "! BASE_URL is not https, so no webhook was created. Set BASE_URL=https://amplifly.app and run this again.\n")
		return nil
	}
	hooks, err := d.ListWebhooks(ctx)
	if err != nil {
		return fmt.Errorf("listing webhooks: %w", err)
	}
	id := ""
	for _, h := range hooks {
		if strings.TrimRight(h.URL, "/") == endpoint {
			id = h.ID
			fmt.Fprintf(log, "= webhook already exists: %s (it must send payment.succeeded and refund.succeeded too, for credit packs)\n", endpoint)
			break
		}
	}
	if id == "" {
		if id, err = d.CreateWebhook(ctx, endpoint); err != nil {
			return fmt.Errorf("creating webhook: %w", err)
		}
		fmt.Fprintf(log, "+ created webhook: %s\n", endpoint)
	}
	secret, err := d.WebhookSecret(ctx, id)
	if err != nil {
		return fmt.Errorf("reading webhook secret: %w", err)
	}
	fmt.Fprintf(env, "DODO_WEBHOOK_SECRET=%s\n", secret)
	return nil
}

// PackName is the Dodo product name of a credit pack.
func PackName(product string, p plans.Pack) string {
	return fmt.Sprintf("%s campaign credits (%d)", product, p.Credits)
}

// packSetup makes sure every credit pack exists as a one-time product.
func packSetup(ctx context.Context, d DodoProducts, product string, env, log io.Writer) error {
	existing, err := d.ListOneTimeProducts(ctx)
	if err != nil {
		return fmt.Errorf("listing one-time products: %w", err)
	}
	for _, pk := range plans.Packs {
		cents, name := pk.PriceUSD*100, PackName(product, pk)
		var found *billing.Product
		for i := range existing {
			if existing[i].MetaString("amplifly_key") == pk.Key || existing[i].Name == name {
				found = &existing[i]
				break
			}
		}
		if found != nil {
			if found.Cents() != cents {
				fmt.Fprintf(log, "! %s exists (%s) but costs %d cents, the site says %d. Fix the price in Dodo or archive it and run this again.\n", name, found.ProductID, found.Cents(), cents)
			} else {
				fmt.Fprintf(log, "= %s already exists: %s\n", name, found.ProductID)
			}
			fmt.Fprintf(env, "%s=%s\n", config.PackEnv(pk.Key), found.ProductID)
			continue
		}
		id, err := d.CreateOneTimeProduct(ctx, billing.NewOneTime{
			Name:        name,
			Description: fmt.Sprintf("%d campaign report credits for %s. One credit covers one creator post. Credits last 12 months.", pk.Credits, product),
			Cents:       cents,
			Metadata:    map[string]string{"amplifly_key": pk.Key},
		})
		if err != nil {
			return fmt.Errorf("creating %s: %w", name, err)
		}
		fmt.Fprintf(log, "+ created %s: %s ($%d)\n", name, id, pk.PriceUSD)
		fmt.Fprintf(env, "%s=%s\n", config.PackEnv(pk.Key), id)
	}
	return nil
}
