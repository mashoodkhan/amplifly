// Command server runs the web app and the Friday scheduler in one binary.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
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
	"amplifly/internal/store"
	"amplifly/internal/web"
	"amplifly/internal/xapi"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg := config.Load()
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

	runner := &pipeline.Runner{Cfg: cfg, Store: st, OAuth: oauth, Box: box, Grok: g, Mailer: mailer, Log: log,
		Writer: &insights.Writer{Grok: g, MaxRetries: cfg.GrokMaxRetries, Log: log}}
	srv := &web.Server{Cfg: cfg, Store: st, OAuth: oauth, Box: box, Runner: runner, Log: log}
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

	sched := &scheduler.Scheduler{Store: st, Runner: runner, SendHour: cfg.SendHour, Log: log}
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
