// Command server runs the web app and the Friday scheduler in one binary.
package main

import (
	"amplifly/internal/brief"
	"amplifly/internal/finder"
	"amplifly/internal/monid"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	_ "time/tzdata" // timezones work even in minimal containers

	"amplifly/internal/billing"
	"amplifly/internal/config"
	"amplifly/internal/crypto"
	"amplifly/internal/email"
	"amplifly/internal/grok"
	"amplifly/internal/insights"
	"amplifly/internal/pipeline"
	"amplifly/internal/scheduler"
	"amplifly/internal/setup"
	"amplifly/internal/store"
	"amplifly/internal/web"
	"amplifly/internal/xapi"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg := config.Load()
	if len(os.Args) > 1 {
		os.Exit(command(cfg, os.Args[1]))
	}
	if err := cfg.Validate(); err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}
	key, err := crypto.ParseKey(cfg.TokenKey)
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}
	box, err := crypto.NewBox(key)
	if err != nil {
		log.Error("crypto", "err", err)
		os.Exit(1)
	}
	st, err := store.NewFileStore(cfg.DataDir)
	if err != nil {
		log.Error("store", "err", err)
		os.Exit(1)
	}

	oauth := &xapi.OAuth{ClientID: cfg.XClientID, ClientSecret: cfg.XClientSecret, RedirectURL: cfg.XRedirectURL}
	var g *grok.Client
	if cfg.GrokAPIKey != "" {
		g = grok.New(cfg.GrokAPIKey, cfg.GrokModel)
		g.BaseURL = cfg.GrokBaseURL
		if !strings.Contains(cfg.GrokBaseURL, "api.x.ai") && cfg.GrokNicheScan {
			cfg.GrokNicheScan = false // X Search is an xAI-only tool
			log.Warn("niche scan turned off: it needs xAI (LLM_BASE_URL is not api.x.ai)")
		}
		log.Info("AI writer", "base_url", cfg.GrokBaseURL, "model", cfg.GrokModel)
	} else {
		log.Warn("no AI API key set: insights will use the rule-based writer")
	}
	var mailer *email.Resend
	if cfg.ResendAPIKey != "" {
		mailer = email.NewResend(cfg.ResendAPIKey, cfg.EmailFrom)
	}

	// When X credits run out, reports pause and catch up later; tell the owner
	// (at most every 3 hours) so they can top up.
	var lastAlert atomic.Int64
	xapi.OnNoCredits = func() {
		now := time.Now().Unix()
		last := lastAlert.Load()
		if now-last < 3*3600 || !lastAlert.CompareAndSwap(last, now) {
			return
		}
		log.Error("X API credits are used up: top up at console.x.com. Reports are paused and catch up once topped up.")
		if mailer == nil || cfg.SupportEmail == "" {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		body := `<p>X says the API credits for ` + cfg.ProductName + ` are used up (or the spending cap was hit).</p>
<p>Until you top up: weekly reports, first reports for new sign-ups and campaign reports wait. Nothing is lost: they retry every hour and catch up on their own once there are credits again. Campaign reports that failed gave their credits back.</p>
<p>Top up in the X developer console, then wait up to 30 minutes.</p>`
		if err := mailer.Send(ctx, cfg.SupportEmail, cfg.ProductName+": X API credits are used up", body); err != nil {
			log.Error("credits alert email", "err", err)
		}
	}

	runner := &pipeline.Runner{Cfg: cfg, Store: st, OAuth: oauth, Box: box, Grok: g, Mailer: mailer, Log: log,
		Writer: &insights.Writer{Grok: g, MaxRetries: cfg.GrokMaxRetries, Log: log}}
	srv := &web.Server{Cfg: cfg, Store: st, OAuth: oauth, Box: box, Runner: runner, Log: log}
	if cfg.MonidAPIKey != "" {
		srv.Finder = finder.MonidSource{C: monid.New(cfg.MonidAPIKey)}
	}
	if g != nil {
		srv.Briefs = brief.Grok{C: g}
	}
	if mailer != nil {
		srv.Mail = mailer // turns on email sign-in
	}
	if cfg.BillingEnabled() {
		srv.Billing = billing.New(cfg.DodoAPIKey, cfg.DodoEnv)
		log.Info("billing enabled", "env", cfg.DodoEnv, "products", len(cfg.DodoProducts))
	} else {
		log.Warn("Dodo not configured: checkout disabled, plans can only be set via /admin/plan")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sched := &scheduler.Scheduler{Store: st, Runner: runner, SendHour: cfg.SendHour, Log: log, TrackAlgo: true}
	go sched.Start(ctx)

	httpSrv := &http.Server{Addr: cfg.Addr, Handler: srv.Routes(),
		ReadHeaderTimeout: 10 * time.Second, WriteTimeout: 11 * time.Minute, IdleTimeout: 60 * time.Second}
	go func() {
		log.Info("listening", "addr", cfg.Addr, "base_url", cfg.BaseURL)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("http", "err", err)
			stop()
		}
	}()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	httpSrv.Shutdown(shutdown)
	log.Info("stopped")
}

// command runs a one-off tool instead of the server, e.g.
//
//	docker compose exec app /server check
func command(cfg config.Config, name string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	switch name {
	case "check":
		c := setup.NewChecker(cfg)
		c.Run(ctx)
		c.Print(os.Stdout)
		if c.Failed() {
			return 1
		}
		return 0
	case "dodo-setup":
		if cfg.DodoAPIKey == "" {
			fmt.Fprintln(os.Stderr, "Set DODO_API_KEY (and DODO_ENV) first.")
			return 1
		}
		fmt.Fprintf(os.Stderr, "Dodo %s: making sure all plans and the webhook exist...\n", cfg.DodoEnv)
		err := setup.DodoSetup(ctx, billing.New(cfg.DodoAPIKey, cfg.DodoEnv), cfg.ProductName, cfg.BaseURL, os.Stdout, os.Stderr)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		return 0
	case "health":
		port := cfg.Addr
		if strings.HasPrefix(port, ":") {
			port = "127.0.0.1" + port
		}
		resp, err := (&http.Client{Timeout: 3 * time.Second}).Get("http://" + port + "/healthz")
		if err != nil || resp.StatusCode != 200 {
			return 1
		}
		resp.Body.Close()
		return 0
	case "waitlist":
		return web.PrintWaitlist(cfg.DataDir, os.Stdout)
	default:
		fmt.Fprintln(os.Stderr, "commands: check, dodo-setup, health, waitlist")
		return 2
	}
}
