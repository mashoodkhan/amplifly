package scheduler

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"amplifly/internal/store"
)

func TestCheckAlgoSavesNewUpdate(t *testing.T) {
	st, _ := store.NewFileStore(t.TempDir())
	calls := 0
	s := &Scheduler{Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		AlgoFetch: func(context.Context) (string, string, error) {
			calls++
			return "sha1", "## Notable Updates\n\n### December 4th, 2026\n\n- **Replies matter more.** Details.\n\n## Overview\n", nil
		}}
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	s.checkAlgo(context.Background(), now)
	got := st.AlgoState()
	if l, _ := got.Latest(); l.Date != "December 4th, 2026" || len(got.Updates) != 7 {
		t.Fatalf("latest %+v, %d updates", l, len(got.Updates))
	}
	s.checkAlgo(context.Background(), now.Add(time.Hour)) // too soon: no fetch
	if calls != 1 {
		t.Fatalf("fetched %d times", calls)
	}
}
