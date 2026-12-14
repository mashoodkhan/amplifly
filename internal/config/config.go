// Package config loads settings from environment variables.
package config

import (
	"amplifly/internal/plans"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Addr    string // HTTP listen address
	BaseURL string // public URL, e.g. https://xreport.app

	XClientID     string
	XClientSecret string // empty for public clients
	XRedirectURL  string

	// Free account checker (public page). Needs the app-only bearer token.
	XBearerToken      string
	CheckerEnabled    bool // the free no-sign-in account checker (/check); off by default
	CheckerDailyLimit int  // fresh checks per day, all visitors (each ~$0.11)
	CheckerPerIP      int  // fresh checks per visitor per day

	// AI writer: xAI Grok by default, or any OpenAI-compatible API via LLM_*.
	GrokAPIKey     string
	GrokModel      string
	GrokBaseURL    string
	GrokNicheScan  bool // enable Grok X Search niche scan (costs per post fetched)
	AIForFree      bool // use AI on free first reports too (off: free reports cost no AI)
	GrokMaxRetries int

	ResendAPIKey string
	// MonidAPIKey reads other people's public X data (creator finder).
	MonidAPIKey string
	EmailFrom   string

	DataDir       string // file store location
	TokenKey      string // 32-byte key (hex or base64) for encrypting OAuth tokens
	SessionSecret string // HMAC key for session cookies
	AdminToken    string // protects /admin endpoints

	SendHour int // local hour on Friday to send reports

	// Branding and legal (shown on the site and legal pages).
	ProductName  string
	LegalName    string // person or company operating the service
	LegalCountry string
	SupportEmail string

	// Dodo Payments
	DodoAPIKey        string
	DodoWebhookSecret string            // whsec_...
	DodoEnv           string            // test_mode | live_mode
	DodoProducts      map[string]string // product_id -> plan
	DodoProductFor    map[string]string // "creator:month" -> product_id
	DodoPacks         map[string]string // product_id -> credit pack key (one-time)
	DodoPackFor       map[string]string // "credits50" -> product_id

	// Free signup reports: abuse guards (each costs ~$0.37 worst case).
	MaxFreeReportsPerDay int // global cap per UTC day
	MinAccountAgeDays    int // X accounts younger than this get no free report

	// X API rates in USD, so cost tracking follows price changes.
	XPostReadUSD float64
	XUserReadUSD float64
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envFloat(k string, def float64) float64 {
	if v := os.Getenv(k); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return def
}

// Load reads config from the environment. Required values are checked by Validate.
func Load() Config {
	c := Config{
		Addr:                 env("ADDR", ":8080"),
		BaseURL:              env("BASE_URL", "http://localhost:8080"),
		XClientID:            os.Getenv("X_CLIENT_ID"),
		XClientSecret:        os.Getenv("X_CLIENT_SECRET"),
		XRedirectURL:         env("X_REDIRECT_URL", "http://localhost:8080/auth/x/callback"),
		XBearerToken:         os.Getenv("X_BEARER_TOKEN"),
		CheckerEnabled:       os.Getenv("CHECKER_ENABLED") == "true",
		CheckerDailyLimit:    envInt("CHECKER_DAILY_LIMIT", 30),
		CheckerPerIP:         envInt("CHECKER_PER_IP", 3),
		GrokAPIKey:           env("LLM_API_KEY", os.Getenv("XAI_API_KEY")),
		GrokModel:            env("LLM_MODEL", os.Getenv("GROK_MODEL")),
		GrokBaseURL:          env("LLM_BASE_URL", "https://api.x.ai/v1"),
		GrokNicheScan:        env("GROK_NICHE_SCAN", "false") == "true",
		AIForFree:            env("AI_FOR_FREE", "false") == "true",
		GrokMaxRetries:       envInt("GROK_MAX_RETRIES", 2),
		ResendAPIKey:         os.Getenv("RESEND_API_KEY"),
		MonidAPIKey:          os.Getenv("MONID_API_KEY"),
		EmailFrom:            env("EMAIL_FROM", "reports@example.com"),
		DataDir:              env("DATA_DIR", "./data"),
		TokenKey:             os.Getenv("TOKEN_ENC_KEY"),
		SessionSecret:        os.Getenv("SESSION_SECRET"),
		AdminToken:           os.Getenv("ADMIN_TOKEN"),
		SendHour:             envInt("SEND_HOUR", 9),
		ProductName:          env("PRODUCT_NAME", "Amplifly"),
		LegalName:            env("LEGAL_NAME", "[YOUR FULL NAME]"),
		LegalCountry:         env("LEGAL_COUNTRY", "India"),
		SupportEmail:         env("SUPPORT_EMAIL", "support@example.com"),
		DodoAPIKey:           os.Getenv("DODO_API_KEY"),
		DodoWebhookSecret:    os.Getenv("DODO_WEBHOOK_SECRET"),
		DodoEnv:              env("DODO_ENV", "test_mode"),
		MaxFreeReportsPerDay: envInt("MAX_FREE_REPORTS_PER_DAY", 50), // worst case ~$19/day
		MinAccountAgeDays:    envInt("MIN_ACCOUNT_AGE_DAYS", 30),
		XPostReadUSD:         envFloat("X_POST_READ_USD", 0.005),
		XUserReadUSD:         envFloat("X_USER_READ_USD", 0.010),
	}
	c.loadProducts()
	return c
}

// loadProducts reads DODO_PRODUCT_<PLAN>_<MONTHLY|YEARLY> and DODO_PRODUCT_CREDITS<N> env vars.
func (c *Config) loadProducts() {
	c.DodoProducts = map[string]string{}
	c.DodoProductFor = map[string]string{}
	for _, plan := range []string{"starter", "creator", "agency"} {
		for _, iv := range []struct{ env, key string }{{"MONTHLY", "month"}, {"YEARLY", "year"}} {
			id := strings.TrimSpace(os.Getenv("DODO_PRODUCT_" + strings.ToUpper(plan) + "_" + iv.env))
			if id != "" {
				c.DodoProducts[id] = plan
				c.DodoProductFor[plan+":"+iv.key] = id
			}
		}
	}
	c.DodoPacks = map[string]string{}
	c.DodoPackFor = map[string]string{}
	for _, p := range plans.Packs {
		if id := strings.TrimSpace(os.Getenv(PackEnv(p.Key))); id != "" {
			c.DodoPacks[id] = p.Key
			c.DodoPackFor[p.Key] = id
		}
	}
}

// PackEnv is the env var holding a credit pack's product id, e.g. DODO_PRODUCT_CREDITS50.
func PackEnv(key string) string { return "DODO_PRODUCT_" + strings.ToUpper(key) }

// BillingEnabled reports whether Dodo is configured.
func (c Config) BillingEnabled() bool {
	return c.DodoAPIKey != "" && c.DodoWebhookSecret != "" && len(c.DodoProducts) > 0
}

// Validate checks values the server cannot run without.
func (c Config) Validate() error {
	missing := []string{}
	for k, v := range map[string]string{
		"X_CLIENT_ID":    c.XClientID,
		"TOKEN_ENC_KEY":  c.TokenKey,
		"SESSION_SECRET": c.SessionSecret,
	} {
		if v == "" {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required env vars: %v", missing)
	}
	if c.GrokAPIKey != "" && c.GrokModel == "" {
		return fmt.Errorf("set GROK_MODEL (or LLM_MODEL) when an AI API key is set (check your provider's docs for model names)")
	}
	return nil
}
