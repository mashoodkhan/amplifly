package setup

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"amplifly/internal/billing"
	"amplifly/internal/config"
)

type fakeDodo struct {
	products     []billing.Product
	hooks        []billing.Webhook
	created      []billing.NewSubscription
	oneTime      []billing.Product
	createdPacks []billing.NewOneTime
	hookURLs     []string
}

func (f *fakeDodo) ListRecurringProducts(context.Context) ([]billing.Product, error) {
	return f.products, nil
}
func (f *fakeDodo) CreateSubscriptionProduct(_ context.Context, in billing.NewSubscription) (string, error) {
	f.created = append(f.created, in)
	id := fmt.Sprintf("pdt_%d", len(f.created))
	p := billing.Product{ProductID: id, Name: in.Name, Price: in.Cents, IsRecurring: true, Metadata: map[string]any{}}
	for k, v := range in.Metadata {
		p.Metadata[k] = v
	}
	f.products = append(f.products, p)
	return id, nil
}
func (f *fakeDodo) ListOneTimeProducts(context.Context) ([]billing.Product, error) {
	return f.oneTime, nil
}
func (f *fakeDodo) CreateOneTimeProduct(_ context.Context, in billing.NewOneTime) (string, error) {
	f.createdPacks = append(f.createdPacks, in)
	id := fmt.Sprintf("pdt_pack_%d", len(f.createdPacks))
	p := billing.Product{ProductID: id, Name: in.Name, Price: in.Cents, Metadata: map[string]any{}}
	for k, v := range in.Metadata {
		p.Metadata[k] = v
	}
	f.oneTime = append(f.oneTime, p)
	return id, nil
}
func (f *fakeDodo) ListWebhooks(context.Context) ([]billing.Webhook, error) { return f.hooks, nil }
func (f *fakeDodo) CreateWebhook(_ context.Context, u string) (string, error) {
	f.hookURLs = append(f.hookURLs, u)
	f.hooks = append(f.hooks, billing.Webhook{ID: "whk_1", URL: u})
	return "whk_1", nil
}
func (f *fakeDodo) WebhookSecret(context.Context, string) (string, error) {
	return "whsec_" + base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123")), nil
}

func envMap(s string) map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		if k, v, ok := strings.Cut(l, "="); ok {
			m[k] = v
		}
	}
	return m
}

func TestDodoSetupCreatesOnceAndIsIdempotent(t *testing.T) {
	f := &fakeDodo{}
	var env, log bytes.Buffer
	if err := DodoSetup(context.Background(), f, "Amplifly", "https://amplifly.app", &env, &log); err != nil {
		t.Fatal(err)
	}
	if len(f.created) != 4 {
		t.Fatalf("created %d products, want 4", len(f.created))
	}
	want := map[string]int{"Amplifly Creator (monthly)": 1500, "Amplifly Agency (yearly)": 99000, "Amplifly Starter (monthly)": 700}
	for _, c := range f.created {
		if cents, ok := want[c.Name]; ok && c.Cents != cents {
			t.Errorf("%s = %d cents, want %d", c.Name, c.Cents, cents)
		}
		if strings.Contains(c.Name, "yearly") != (c.Interval == "Year") {
			t.Errorf("%s has interval %s", c.Name, c.Interval)
		}
	}
	m := envMap(env.String())
	if len(f.createdPacks) != 4 || f.createdPacks[2].Cents != 14900 || f.createdPacks[2].Metadata["amplifly_key"] != "credits50" {
		t.Fatalf("packs: %+v", f.createdPacks)
	}
	if len(m) != 9 || m["DODO_PRODUCT_CREDITS50"] == "" || m["DODO_PRODUCT_CREATOR_YEARLY"] == "" || !strings.HasPrefix(m["DODO_WEBHOOK_SECRET"], "whsec_") {
		t.Fatalf("env output: %v", m)
	}
	if len(f.hookURLs) != 1 || f.hookURLs[0] != "https://amplifly.app/webhooks/dodo" {
		t.Fatalf("webhook: %v", f.hookURLs)
	}

	// Second run: nothing new, same IDs.
	var env2 bytes.Buffer
	if err := DodoSetup(context.Background(), f, "Amplifly", "https://amplifly.app/", &env2, &log); err != nil {
		t.Fatal(err)
	}
	if len(f.created) != 4 || len(f.createdPacks) != 4 || len(f.hookURLs) != 1 {
		t.Fatalf("second run created more: %d products, %d hooks", len(f.created), len(f.hookURLs))
	}
	if env2.String() != env.String() {
		t.Fatalf("ids changed:\n%s\n%s", env.String(), env2.String())
	}
}

func TestDodoSetupNoWebhookWithoutHTTPS(t *testing.T) {
	f := &fakeDodo{}
	var env, log bytes.Buffer
	if err := DodoSetup(context.Background(), f, "Amplifly", "http://localhost:8080", &env, &log); err != nil {
		t.Fatal(err)
	}
	if len(f.hookURLs) != 0 || strings.Contains(env.String(), "WEBHOOK") {
		t.Fatal("created a webhook for a non-https URL")
	}
}

func goodConfig(dir string) config.Config {
	return config.Config{
		BaseURL: "https://amplifly.app", XRedirectURL: "https://amplifly.app/auth/x/callback", XClientID: "abc",
		XBearerToken: "bearer", TokenKey: strings.Repeat("ab", 32), SessionSecret: strings.Repeat("s", 64),
		AdminToken: strings.Repeat("a", 64), LegalName: "Mashood Khan", SupportEmail: "support@amplifly.app",
		DataDir: dir, GrokAPIKey: "xai", GrokModel: "grok-good", ResendAPIKey: "re", EmailFrom: "Amplifly <reports@amplifly.app>",
		DodoAPIKey: "dodo", DodoEnv: "live_mode",
	}
}

func fakeAPIs(t *testing.T, resendDomainStatus string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/users/by/username/XDevelopers"):
			if r.Header.Get("Authorization") != "Bearer bearer" {
				w.WriteHeader(401)
				return
			}
			fmt.Fprint(w, `{"data":{"id":"1"}}`)
		case strings.HasSuffix(r.URL.Path, "/models"):
			fmt.Fprint(w, `{"data":[{"id":"grok-good"},{"id":"grok-other"}]}`)
		case strings.HasSuffix(r.URL.Path, "/domains"):
			fmt.Fprintf(w, `{"data":[{"name":"amplifly.app","status":%q}]}`, resendDomainStatus)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestCheckAllGood(t *testing.T) {
	api := fakeAPIs(t, "verified")
	defer api.Close()
	cfg := goodConfig(t.TempDir())
	cfg.GrokBaseURL = api.URL
	f := &fakeDodo{}
	var env, log bytes.Buffer
	DodoSetup(context.Background(), f, "Amplifly", cfg.BaseURL, &env, &log)
	cfg.DodoProductFor = map[string]string{}
	cfg.DodoPackFor = map[string]string{}
	for k, v := range envMap(env.String()) {
		if k == "DODO_WEBHOOK_SECRET" {
			cfg.DodoWebhookSecret = v
			continue
		}
		if strings.HasPrefix(k, "DODO_PRODUCT_CREDITS") {
			cfg.DodoPackFor[strings.ToLower(strings.TrimPrefix(k, "DODO_PRODUCT_"))] = v
			continue
		}
		parts := strings.Split(strings.ToLower(strings.TrimPrefix(k, "DODO_PRODUCT_")), "_")
		iv := map[string]string{"monthly": "month", "yearly": "year"}[parts[1]]
		cfg.DodoProductFor[parts[0]+":"+iv] = v
	}

	c := NewChecker(cfg)
	c.XBase, c.ResendBase, c.Dodo = api.URL, api.URL, f
	c.Run(context.Background())
	var out bytes.Buffer
	c.Print(&out)
	if c.Failed() {
		t.Fatalf("expected no failures:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "Ready.") || !strings.Contains(out.String(), "all 4 products") || !strings.Contains(out.String(), "all 4 credit packs") {
		t.Fatalf("output:\n%s", out.String())
	}
}

func TestCheckCatchesProblems(t *testing.T) {
	api := fakeAPIs(t, "pending")
	defer api.Close()
	cfg := goodConfig(t.TempDir())
	cfg.GrokBaseURL = api.URL
	cfg.XClientID = "pending"
	cfg.XRedirectURL = "http://localhost:8080/auth/x/callback"
	cfg.XBearerToken = "wrong"
	cfg.GrokModel = "grok-typo"
	cfg.LegalName = "[YOUR FULL NAME]"
	cfg.DodoEnv = "test_mode"
	cfg.DodoProductFor = map[string]string{"creator:month": "pdt_missing"}

	c := NewChecker(cfg)
	c.XBase, c.ResendBase, c.Dodo = api.URL, api.URL, &fakeDodo{}
	c.Run(context.Background())
	var out bytes.Buffer
	c.Print(&out)
	s := out.String()
	for _, want := range []string{"X_CLIENT_ID is not set", "X_REDIRECT_URL is http://localhost", "X_BEARER_TOKEN rejected",
		"grok-typo not in your key's model list", "grok-good", "LEGAL_NAME is not set", "amplifly.app is pending",
		"pdt_missing", "3 of 4 product IDs not set", "DODO_WEBHOOK_SECRET missing", "test payments"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
	if !c.Failed() {
		t.Fatal("expected failures")
	}
}
