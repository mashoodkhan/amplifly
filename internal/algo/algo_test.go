package algo

import (
	"context"
	"os"
	"testing"
	"time"
)

const readme = `# X For You Feed Algorithm

## Notable Updates

### December 1st, 2026

- ***Replies weighted higher.*** The [ranking](x.rs) now values replies more.

### October 26th, 2026

- **Brazil filter removed.** Gone.

---

## Overview
text
`

func TestParseNotes(t *testing.T) {
	ns := ParseNotes(readme)
	if len(ns) != 2 || ns[0].Date != "December 1st, 2026" {
		t.Fatalf("got %+v", ns)
	}
	if p := Plain(ns[0].Text); len(p) != 1 || p[0] != "Replies weighted higher. The ranking now values replies more." {
		t.Fatalf("plain %q", p)
	}
}

func TestRealReadme(t *testing.T) {
	b, err := os.ReadFile("/home/claude/xai-org/x-algorithm/README.md")
	if err != nil {
		t.Skip("no local copy")
	}
	ns := ParseNotes(string(b))
	seed := Seed()
	if len(ns) != len(seed.Updates) {
		t.Fatalf("README has %d notes, seed has %d", len(ns), len(seed.Updates))
	}
	for i := range ns {
		if ns[i].Date != seed.Updates[i].Date {
			t.Fatalf("note %d: %s vs %s", i, ns[i].Date, seed.Updates[i].Date)
		}
	}
}

func TestCheckFindsOnlyNew(t *testing.T) {
	prev := Seed()
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	fetch := func(context.Context) (string, string, error) { return "abc", readme, nil }
	next, fresh, err := Check(context.Background(), prev, now, fetch, nil)
	if err != nil || len(fresh) != 1 || fresh[0].Date != "December 1st, 2026" {
		t.Fatalf("fresh %+v err %v", fresh, err)
	}
	if next.Updates[0].Date != "December 1st, 2026" || len(next.Updates) != len(prev.Updates)+1 {
		t.Fatal("not prepended")
	}
	// same commit: nothing new
	_, fresh, _ = Check(context.Background(), next, now, fetch, nil)
	if len(fresh) != 0 {
		t.Fatal("repeat")
	}
	if !next.Updates[0].IsNew(now) {
		t.Fatal("should be new")
	}
}

func TestParseSummaryDropsInventedNumbers(t *testing.T) {
	got := ParseSummary(`{"points":["Replies now count 3x more.","Replies matter more now."]}`, "The ranking now values replies more.")
	if len(got) != 1 || got[0] != "Replies matter more now." {
		t.Fatalf("%q", got)
	}
}
