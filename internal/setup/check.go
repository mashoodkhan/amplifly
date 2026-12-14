package setup

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"amplifly/internal/billing"
	"amplifly/internal/config"
	"amplifly/internal/crypto"
	"amplifly/internal/plans"
)

// Status of one check line.
type Status string

const (
	OK   Status = "ok"
	Warn Status = "warn"
	Fail Status = "FAIL"
	Skip Status = "skip"
)

// Line is one result of `server check`.
type Line struct {
	Status Status
	Area   string
	Msg    string
	Fix    string // what to do, for Warn and Fail
}

// Checker tests the configuration and the API keys against the real services.
type Checker struct {
	Cfg        config.Config
	HTTP       *http.Client
	XBase      string       // https://api.x.com/2
	ResendBase string       // https://api.resend.com
	Dodo       DodoProducts // nil: built from Cfg
	Lines      []Line
}

func NewChecker(cfg config.Config) *Checker {
	return &Checker{Cfg: cfg, HTTP: &http.Client{Timeout: 20 * time.Second},
		XBase: "https://api.x.com/2", ResendBase: "https://api.resend.com"}
}

func (c *Checker) add(s Status, area, msg, fix string) {
	c.Lines = append(c.Lines, Line{s, area, msg, fix})
}

// Failed reports whether any check failed.
func (c *Checker) Failed() bool {
	for _, l := range c.Lines {
		if l.Status == Fail {
			return true
		}
	}
	return false
}

// Run does every check. It costs one X user read (~$0.01) when X_BEARER_TOKEN is set.
func (c *Checker) Run(ctx context.Context) {
	c.core()
	c.x(ctx)
	c.ai(ctx)
	c.email(ctx)
	c.dodo(ctx)
	c.monid(ctx)
}

// monid checks the key used for creator search (public X data).
func (c *Checker) monid(ctx context.Context) {
	const a = "Creator search (Monid)"
	key := c.Cfg.MonidAPIKey
	if key == "" {
		c.add(Warn, a, "MONID_API_KEY not set: creator search is switched off", "monid.ai → API keys → Create, then ./deploy/configure.sh → 7")
		return
	}
	var out map[string]any
	status, body, err := c.get(ctx, "https://api.monid.ai/v1/wallet/balance", key, &out)
	switch {
	case err != nil && status == 0:
		c.add(Fail, a, "can't reach Monid: "+err.Error(), "check the server's internet access")
	case status == 401 || status == 403:
		c.add(Fail, a, "Monid API key rejected", "create a new key at monid.ai and run ./deploy/configure.sh → 7")
	case status >= 300:
		c.add(Fail, a, fmt.Sprintf("Monid answered %d: %s", status, body), "")
	default:
		c.add(OK, a, "API key works, wallet "+walletText(out), "")
	}
}

func walletText(m map[string]any) string {
	for _, k := range []string{"balance", "available", "amount"} {
		switch v := m[k].(type) {
		case float64:
			return fmt.Sprintf("$%.2f", v)
		case map[string]any:
			if f, ok := v["value"].(float64); ok {
				return fmt.Sprintf("$%.2f", f)
			}
		}
	}
	return "readable"
}

// Print writes the results for a terminal.
func (c *Checker) Print(w io.Writer) {
	area := ""
	for _, l := range c.Lines {
		if l.Area != area {
			area = l.Area
			fmt.Fprintf(w, "\n%s\n", area)
		}
		mark := map[Status]string{OK: "  ✓", Warn: "  !", Fail: "  ✗", Skip: "  -"}[l.Status]
		fmt.Fprintf(w, "%s %s\n", mark, l.Msg)
		if l.Fix != "" && l.Status != OK {
			fmt.Fprintf(w, "      → %s\n", l.Fix)
		}
	}
	fails, warns := 0, 0
	for _, l := range c.Lines {
		switch l.Status {
		case Fail:
			fails++
		case Warn:
			warns++
		}
	}
	fmt.Fprintf(w, "\n%d problem(s), %d warning(s).\n", fails, warns)
	if fails == 0 {
		fmt.Fprintln(w, "Ready.")
	}
}

func placeholder(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	return v == "" || v == "pending" || strings.Contains(v, "your") || strings.Contains(v, "example")
}

func (c *Checker) core() {
	const a = "Site"
	cfg := c.Cfg
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		c.add(Fail, a, "BASE_URL is "+cfg.BaseURL, "Set BASE_URL=https://amplifly.app")
	} else {
		c.add(OK, a, "BASE_URL "+cfg.BaseURL, "")
	}
	if key, err := crypto.ParseKey(cfg.TokenKey); err != nil || len(key) != 32 {
		c.add(Fail, a, "TOKEN_ENC_KEY is missing or invalid", "Generate one: openssl rand -hex 32 (and back it up)")
	} else {
		c.add(OK, a, "TOKEN_ENC_KEY set", "")
	}
	for _, s := range []struct{ name, v string }{{"SESSION_SECRET", cfg.SessionSecret}, {"ADMIN_TOKEN", cfg.AdminToken}} {
		if len(s.v) < 32 {
			c.add(Fail, a, s.name+" is missing or shorter than 32 characters", "Generate one: openssl rand -hex 32")
		} else {
			c.add(OK, a, s.name+" set", "")
		}
	}
	if placeholder(cfg.LegalName) {
		c.add(Fail, a, "LEGAL_NAME is not set", "Your full name or company, shown on Privacy and Terms")
	} else {
		c.add(OK, a, "LEGAL_NAME "+cfg.LegalName, "")
	}
	if _, err := mail.ParseAddress(cfg.SupportEmail); err != nil || placeholder(cfg.SupportEmail) {
		c.add(Fail, a, "SUPPORT_EMAIL is not a real address", "Set SUPPORT_EMAIL=support@amplifly.app and forward it to your inbox")
	} else {
		c.add(OK, a, "SUPPORT_EMAIL "+cfg.SupportEmail, "")
	}
	probe := filepath.Join(cfg.DataDir, ".write-test")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		c.add(Fail, a, "data folder "+cfg.DataDir+" is not writable", err.Error())
	} else {
		os.Remove(probe)
		c.add(OK, a, "data folder writable", "")
	}
}

func (c *Checker) get(ctx context.Context, rawURL, bearer string, out any) (int, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 300 && out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			return resp.StatusCode, string(b), err
		}
	}
	snippet := string(b)
	if len(snippet) > 200 {
		snippet = snippet[:200]
	}
	return resp.StatusCode, snippet, nil
}

func (c *Checker) x(ctx context.Context) {
	const a = "X"
	cfg := c.Cfg
	if placeholder(cfg.XClientID) {
		c.add(Fail, a, "X_CLIENT_ID is not set, so sign-in is closed", "X developer portal → your app → Keys and tokens → OAuth 2.0 Client ID")
	} else {
		c.add(OK, a, "X_CLIENT_ID set", "")
	}
	want := strings.TrimRight(cfg.BaseURL, "/") + "/auth/x/callback"
	if cfg.XRedirectURL != want {
		c.add(Fail, a, "X_REDIRECT_URL is "+cfg.XRedirectURL, "Set X_REDIRECT_URL="+want+" here and as the callback URL in the X app")
	} else {
		c.add(OK, a, "X_REDIRECT_URL "+want+" (must match the X app's callback URL exactly)", "")
	}
	if cfg.XClientSecret == "" {
		c.add(Warn, a, "X_CLIENT_SECRET empty", "Fine for a public client. If the X app type is 'Web App' (confidential), paste its Client Secret")
	} else {
		c.add(OK, a, "X_CLIENT_SECRET set", "")
	}
	if cfg.XBearerToken == "" {
		c.add(Warn, a, "X_BEARER_TOKEN not set: campaign reports read posts with each user's own token instead", "Keys and tokens → Bearer Token")
		return
	}
	code, body, err := c.get(ctx, strings.TrimRight(c.XBase, "/")+"/users/by/username/XDevelopers", cfg.XBearerToken, nil)
	switch {
	case err != nil:
		c.add(Fail, a, "could not reach the X API: "+err.Error(), "Check the server's internet access")
	case code == 200:
		c.add(OK, a, "X_BEARER_TOKEN works (test read cost ~$0.01)", "")
	case code == 401:
		c.add(Fail, a, "X_BEARER_TOKEN rejected (401)", "Regenerate the Bearer Token in the X developer portal and paste it again")
	case code == 402:
		c.add(Fail, a, "X API says no credits (402)", "Add credits in the X developer portal → Billing")
	default:
		c.add(Fail, a, fmt.Sprintf("X API error %d: %s", code, body), "Check the app is inside a Project with API access")
	}
}

func (c *Checker) ai(ctx context.Context) {
	const a = "AI writer"
	cfg := c.Cfg
	if cfg.GrokAPIKey == "" {
		c.add(Warn, a, "no AI key: reports use the simpler rule-based advice", "Set XAI_API_KEY and GROK_MODEL (console.x.ai)")
		return
	}
	if cfg.GrokModel == "" {
		c.add(Fail, a, "GROK_MODEL is empty", "Set it to a model name from the list your key can use")
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	code, body, err := c.get(ctx, strings.TrimRight(cfg.GrokBaseURL, "/")+"/models", cfg.GrokAPIKey, &out)
	switch {
	case err != nil && code == 0:
		c.add(Fail, a, "could not reach "+cfg.GrokBaseURL+": "+err.Error(), "Check LLM_BASE_URL / network")
		return
	case code == 401 || code == 403:
		c.add(Fail, a, fmt.Sprintf("API key rejected (%d)", code), "Create a new key at console.x.ai and paste it again")
		return
	case code >= 300:
		c.add(Fail, a, fmt.Sprintf("models list error %d: %s", code, body), "")
		return
	}
	ids := []string{}
	found := false
	for _, m := range out.Data {
		ids = append(ids, m.ID)
		if m.ID == cfg.GrokModel {
			found = true
		}
	}
	c.add(OK, a, "API key works", "")
	if cfg.GrokModel != "" {
		if found {
			c.add(OK, a, "model "+cfg.GrokModel+" available", "")
		} else {
			if len(ids) > 10 {
				ids = ids[:10]
			}
			c.add(Fail, a, "model "+cfg.GrokModel+" not in your key's model list", "Pick one of: "+strings.Join(ids, ", "))
		}
	}
	if !cfg.GrokNicheScan {
		c.add(Skip, a, "niche scan off (GROK_NICHE_SCAN=false)", "")
	}
}

func (c *Checker) email(ctx context.Context) {
	const a = "Email"
	cfg := c.Cfg
	if cfg.ResendAPIKey == "" {
		c.add(Fail, a, "RESEND_API_KEY not set: no report emails and no email sign-in", "resend.com → API Keys → Create (Full access, so this check can see the domain)")
		return
	}
	from, err := mail.ParseAddress(cfg.EmailFrom)
	if err != nil {
		c.add(Fail, a, "EMAIL_FROM is not a valid address: "+cfg.EmailFrom, `Set EMAIL_FROM=Amplifly <reports@amplifly.app>`)
		return
	}
	domain := strings.ToLower(from.Address[strings.LastIndex(from.Address, "@")+1:])
	var out struct {
		Data []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"data"`
	}
	code, body, err := c.get(ctx, strings.TrimRight(c.ResendBase, "/")+"/domains", cfg.ResendAPIKey, &out)
	switch {
	case err != nil && code == 0:
		c.add(Fail, a, "could not reach Resend: "+err.Error(), "")
		return
	case code == 401 && strings.Contains(body, "restricted"):
		c.add(Warn, a, "RESEND_API_KEY is a sending-only key, so the domain can't be checked from here", "Check resend.com → Domains shows "+domain+" as Verified")
		return
	case code == 401 || code == 403:
		c.add(Fail, a, fmt.Sprintf("RESEND_API_KEY rejected (%d)", code), "Create a new key at resend.com → API Keys")
		return
	case code >= 300:
		c.add(Fail, a, fmt.Sprintf("Resend error %d: %s", code, body), "")
		return
	}
	for _, d := range out.Data {
		if strings.EqualFold(d.Name, domain) {
			if d.Status == "verified" {
				c.add(OK, a, domain+" verified in Resend, sending as "+from.Address, "")
			} else {
				c.add(Fail, a, domain+" is "+d.Status+" in Resend", "Resend → Domains → "+domain+" → check the DNS records at Namecheap, then Verify")
			}
			return
		}
	}
	c.add(Fail, a, domain+" is not added in Resend", "Resend → Domains → Add "+domain+" (check the spelling)")
}

func (c *Checker) dodo(ctx context.Context) {
	const a = "Payments (Dodo)"
	cfg := c.Cfg
	if cfg.DodoAPIKey == "" {
		c.add(Fail, a, "DODO_API_KEY not set: checkout is off", "Dodo → Developer → API keys. Then run the Dodo setup to create products and the webhook")
		return
	}
	if cfg.DodoEnv != "live_mode" {
		c.add(Warn, a, "DODO_ENV is "+cfg.DodoEnv+": payments are test payments", "At launch: live API key, DODO_ENV=live_mode, run the Dodo setup again")
	} else {
		c.add(OK, a, "live mode", "")
	}
	d := c.Dodo
	if d == nil {
		d = billing.New(cfg.DodoAPIKey, cfg.DodoEnv)
	}
	products, err := d.ListRecurringProducts(ctx)
	if err != nil {
		c.add(Fail, a, "Dodo API: "+err.Error(), "Check the key belongs to "+cfg.DodoEnv+" (test and live keys are different)")
		return
	}
	c.add(OK, a, "API key works", "")
	byID := map[string]billing.Product{}
	for _, p := range products {
		byID[p.ProductID] = p
	}
	missing, bad := 0, 0
	for _, plan := range plans.Paid {
		for i, iv := range []string{"month", "year"} {
			env := ProductEnv(plan, iv)
			id := cfg.DodoProductFor[plan+":"+iv]
			want := plans.PriceUSD[plan][i] * 100
			p, ok := byID[id]
			switch {
			case id == "":
				missing++
			case !ok:
				bad++
				c.add(Fail, a, env+" ("+id+") not found in this Dodo mode", "Run the Dodo setup again")
			case p.Cents() != want:
				bad++
				c.add(Fail, a, fmt.Sprintf("%s costs %d cents, the site shows %d", env, p.Cents(), want), "Fix the price in Dodo")
			case p.Interval() != "" && !strings.EqualFold(p.Interval(), iv):
				bad++
				c.add(Fail, a, env+" bills every "+p.Interval(), "It should bill every "+iv)
			}
		}
	}
	if missing > 0 {
		c.add(Fail, a, fmt.Sprintf("%d of %d product IDs not set", missing, 2*len(plans.Paid)), "Run the Dodo setup (creates them and prints the IDs)")
	} else if bad == 0 {
		c.add(OK, a, fmt.Sprintf("all %d products exist with the right prices", 2*len(plans.Paid)), "")
	}
	c.dodoPacks(ctx, d)
	secret := strings.TrimPrefix(cfg.DodoWebhookSecret, "whsec_")
	if b, err := base64.StdEncoding.DecodeString(secret); cfg.DodoWebhookSecret == "" || err != nil || len(b) < 16 {
		c.add(Fail, a, "DODO_WEBHOOK_SECRET missing or malformed: plans won't update after payment", "Run the Dodo setup (creates the webhook and prints the secret)")
	} else {
		c.add(OK, a, "webhook secret set", "")
	}
}

// dodoPacks checks the credit pack products.
func (c *Checker) dodoPacks(ctx context.Context, d DodoProducts) {
	const a = "Payments (Dodo)"
	cfg := c.Cfg
	products, err := d.ListOneTimeProducts(ctx)
	if err != nil {
		c.add(Fail, a, "listing credit packs: "+err.Error(), "")
		return
	}
	byID := map[string]billing.Product{}
	for _, p := range products {
		byID[p.ProductID] = p
	}
	missing, bad := 0, 0
	for _, pk := range plans.Packs {
		env, id := config.PackEnv(pk.Key), cfg.DodoPackFor[pk.Key]
		p, ok := byID[id]
		switch {
		case id == "":
			missing++
		case !ok:
			bad++
			c.add(Fail, a, env+" ("+id+") not found in this Dodo mode", "Run the Dodo setup again")
		case p.Cents() != pk.PriceUSD*100:
			bad++
			c.add(Fail, a, fmt.Sprintf("%s costs %d cents, the site shows %d", env, p.Cents(), pk.PriceUSD*100), "Fix the price in Dodo")
		}
	}
	if missing > 0 {
		c.add(Fail, a, fmt.Sprintf("%d of %d credit pack IDs not set: credit packs can't be bought", missing, len(plans.Packs)), "Run the Dodo setup (creates them and prints the IDs)")
	} else if bad == 0 {
		c.add(OK, a, fmt.Sprintf("all %d credit packs exist with the right prices", len(plans.Packs)), "")
	}
}
