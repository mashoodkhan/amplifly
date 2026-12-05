package credits

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func TestSpendSoonestFirstAndRefund(t *testing.T) {
	var l Ledger
	l.AddPurchase("b", "pay_b", 50, t0.AddDate(0, 1, 0)) // expires later
	l.AddPurchase("a", "pay_a", 10, t0)
	now := t0.AddDate(0, 2, 0)
	if got := l.Balance(now); got != 60 {
		t.Fatalf("balance %d", got)
	}
	used, err := l.Spend(15, now)
	if err != nil || used["a"] != 10 || used["b"] != 5 {
		t.Fatalf("spend %v %v", used, err)
	}
	if _, err := l.Spend(46, now); err != ErrNotEnough {
		t.Fatalf("want ErrNotEnough, got %v", err)
	}
	if l.Balance(now) != 45 {
		t.Fatalf("failed spend changed balance: %d", l.Balance(now))
	}
	if back := l.Refund(used, now); back != 15 || l.Balance(now) != 60 {
		t.Fatalf("refund %d balance %d", back, l.Balance(now))
	}
}

func TestExpiry(t *testing.T) {
	var l Ledger
	l.AddPurchase("a", "pay_a", 10, t0)
	if l.Balance(t0.AddDate(0, Months, 0)) != 0 {
		t.Fatal("credits should expire after 12 months")
	}
	at, n := l.NextExpiry(t0)
	if n != 10 || !at.Equal(t0.AddDate(0, Months, 0)) {
		t.Fatalf("next expiry %v %d", at, n)
	}
	// A failed report refunded after expiry gets 30 more days.
	used, _ := l.Spend(4, t0.AddDate(0, 11, 29))
	late := t0.AddDate(0, Months, 5)
	l.Refund(used, late)
	if l.Balance(late) != 4 {
		t.Fatalf("refunded credits after expiry: %d", l.Balance(late))
	}
}

func TestRevokeAndIdempotency(t *testing.T) {
	var l Ledger
	l.AddPurchase("a", "pay_a", 10, t0)
	if !l.HasPayment("pay_a") || l.HasPayment("") || l.HasPayment("pay_x") {
		t.Fatal("HasPayment")
	}
	used, _ := l.Spend(3, t0)
	if n := l.RevokePayment("pay_a"); n != 7 {
		t.Fatalf("revoked %d", n)
	}
	if l.Refund(used, t0) != 0 || l.Balance(t0) != 0 {
		t.Fatal("revoked credits must not come back")
	}
	if l.RevokePayment("pay_a") != 0 {
		t.Fatal("second revoke")
	}
}
