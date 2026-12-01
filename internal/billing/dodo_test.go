package billing

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"testing"
	"time"
)

var secret = "whsec_" + base64.StdEncoding.EncodeToString([]byte("super-secret-signing-key-123456"))

func headers(id string, ts time.Time, sig string) http.Header {
	h := http.Header{}
	h.Set("webhook-id", id)
	h.Set("webhook-timestamp", fmt.Sprint(ts.Unix()))
	h.Set("webhook-signature", sig)
	return h
}

func TestVerify(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	body := []byte(`{"type":"subscription.active"}`)
	good := Sign(secret, "msg_1", fmt.Sprint(now.Unix()), body)

	if err := Verify(secret, headers("msg_1", now, good), body, now); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	// several signatures, one valid (key rotation)
	if err := Verify(secret, headers("msg_1", now, "v1,AAAA "+good), body, now); err != nil {
		t.Fatalf("multi-signature header rejected: %v", err)
	}
	if err := Verify(secret, headers("msg_1", now, good), []byte(`{"type":"subscription.cancelled"}`), now); err == nil {
		t.Fatal("tampered body accepted")
	}
	if err := Verify(secret, headers("msg_2", now, good), body, now); err == nil {
		t.Fatal("signature reused for another message id accepted")
	}
	if err := Verify(secret, headers("msg_1", now, good), body, now.Add(6*time.Minute)); err == nil {
		t.Fatal("stale timestamp accepted (replay)")
	}
	if err := Verify(secret, http.Header{}, body, now); err == nil {
		t.Fatal("missing headers accepted")
	}
}

func TestDecide(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	products := map[string]string{"pdt_creator": "creator"}
	next := now.Add(10 * 24 * time.Hour)
	cases := []struct {
		name     string
		s        Subscription
		plan     string
		ends     time.Time
		decision bool
	}{
		{"active", Subscription{ProductID: "pdt_creator", Status: "active"}, "creator", time.Time{}, true},
		{"grace period keeps access", Subscription{ProductID: "pdt_creator", Status: "past_due"}, "creator", time.Time{}, true},
		{"cancel at period end", Subscription{ProductID: "pdt_creator", Status: "active", CancelAtNextBillingDate: true, NextBillingDate: next}, "creator", next, true},
		{"cancelled, still paid up", Subscription{ProductID: "pdt_creator", Status: "cancelled", NextBillingDate: next}, "creator", next, true},
		{"cancelled, period over", Subscription{ProductID: "pdt_creator", Status: "cancelled", NextBillingDate: now.Add(-time.Hour)}, "free", time.Time{}, true},
		{"on hold", Subscription{ProductID: "pdt_creator", Status: "on_hold"}, "free", time.Time{}, true},
		{"expired", Subscription{ProductID: "pdt_creator", Status: "expired"}, "free", time.Time{}, true},
		{"pending changes nothing", Subscription{ProductID: "pdt_creator", Status: "pending"}, "", time.Time{}, false},
		{"unknown product changes nothing", Subscription{ProductID: "pdt_other", Status: "active"}, "", time.Time{}, false},
	}
	for _, c := range cases {
		d, ok := Decide(c.s, products, now)
		if ok != c.decision || d.Plan != c.plan || !d.PlanEndsAt.Equal(c.ends) {
			t.Errorf("%s: got plan=%q ends=%v ok=%v, want plan=%q ends=%v ok=%v", c.name, d.Plan, d.PlanEndsAt, ok, c.plan, c.ends, c.decision)
		}
	}
}
