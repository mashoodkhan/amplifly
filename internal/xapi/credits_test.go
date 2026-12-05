package xapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestOutOfCreditsPausesCalls(t *testing.T) {
	defer ResetNoCredits()
	var calls, alerts atomic.Int32
	status := atomic.Int32{}
	status.Store(http.StatusPaymentRequired)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(int(status.Load()))
		w.Write([]byte(`{"data":{"id":"1","username":"a"}}`))
	}))
	defer srv.Close()
	done := make(chan struct{}, 1)
	OnNoCredits = func() { alerts.Add(1); done <- struct{}{} }
	defer func() { OnNoCredits = nil }()

	c := New("t", nil)
	c.base = srv.URL
	if _, err := c.Me(context.Background()); !errors.Is(err, ErrNoCredits) {
		t.Fatalf("want ErrNoCredits, got %v", err)
	}
	<-done
	if !NoCredits() || alerts.Load() != 1 {
		t.Fatal("not paused or no alert")
	}
	// While paused, X isn't asked again.
	if _, err := c.Me(context.Background()); !errors.Is(err, ErrNoCredits) || calls.Load() != 1 {
		t.Fatalf("called X while paused: %d calls, %v", calls.Load(), err)
	}
	// After the pause (simulated) a good answer clears it.
	ResetNoCredits()
	status.Store(http.StatusOK)
	if _, err := c.Me(context.Background()); err != nil || NoCredits() {
		t.Fatalf("after top-up: %v", err)
	}
}

func TestOutOfCreditsRecognised(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   bool
	}{
		{402, `{}`, true},
		{429, `{"title":"UsageCapExceeded"}`, true},
		{403, `{"detail":"Your account has no credits"}`, true},
		{429, `{"title":"Too Many Requests"}`, false},
		{403, `{"detail":"Forbidden"}`, false},
		{404, `credits`, false},
	}
	for _, c := range cases {
		if got := outOfCredits(c.status, []byte(c.body)); got != c.want {
			t.Errorf("%d %s: got %v", c.status, c.body, got)
		}
	}
}
