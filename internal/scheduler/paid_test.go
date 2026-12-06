package scheduler

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"amplifly/internal/config"
	"amplifly/internal/credits"
	"amplifly/internal/model"
	"amplifly/internal/pipeline"
	"amplifly/internal/plans"
	"amplifly/internal/store"
	"amplifly/internal/window"
)

func TestPaidRunChargesAndRefunds(t *testing.T) {
	st, err := store.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	owner := model.User{ID: "1", Username: "agency", Plan: "agency", Timezone: "UTC"}
	client := model.User{ID: "2", Username: "client", OwnerID: "1", Timezone: "UTC"}
	st.UpsertUser(owner)
	st.UpsertUser(client)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &Scheduler{Store: st, Log: log, Runner: &pipeline.Runner{Cfg: config.Config{}, Store: st, Log: log}}
	w := window.Weekly(time.Now(), time.UTC)

	// No credits: nothing runs, nothing spent.
	if _, err := s.paidRun(client)(context.Background(), client.ID, w); err != errNoCredits {
		t.Fatalf("want errNoCredits, got %v", err)
	}
	// With credits: charged to the agency, refunded because the run fails
	// (the test client has no X tokens).
	st.UpdateCredits("1", func(l *credits.Ledger) error { l.AddPurchase("g", "pay", 10, time.Now()); return nil })
	if _, err := s.paidRun(client)(context.Background(), client.ID, w); err == nil || err == errNoCredits {
		t.Fatalf("expected the run itself to fail, got %v", err)
	}
	l, _ := st.GetCredits("1")
	if l.Balance(time.Now()) != 10 {
		t.Fatalf("failed report kept credits: %d", l.Balance(time.Now()))
	}
	if plans.CreditsWeeklyReport != 2 {
		t.Fatal("weekly report should cost 2 credits")
	}
}
