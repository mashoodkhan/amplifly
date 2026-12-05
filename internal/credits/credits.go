// Package credits is the pay-per-use side of billing: credit packs bought once,
// spent one credit per creator post in a campaign report.
//
// Rules:
//   - A plan's monthly campaign posts are used first; credits only cover posts
//     beyond them.
//   - Credits last 12 months from purchase. The soonest-expiring credits are
//     spent first.
//   - A report that fails gives its credits back.
//   - A refunded payment removes whatever is left of the credits it bought.
package credits

import (
	"errors"
	"sort"
	"time"
)

// Months is how long bought credits last.
const Months = 12

// ErrNotEnough means the balance can't cover the spend.
var ErrNotEnough = errors.New("credits: not enough credits")

// Grant is one batch of credits, usually one pack purchase.
type Grant struct {
	ID        string    `json:"id"`
	PaymentID string    `json:"payment_id,omitempty"`
	Amount    int       `json:"amount"`
	Left      int       `json:"left"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (g Grant) live(now time.Time) bool { return g.Left > 0 && now.Before(g.ExpiresAt) }

// Ledger is every credit grant a user has.
type Ledger struct {
	Grants []Grant `json:"grants"`
}

// Balance is the number of unexpired credits.
func (l Ledger) Balance(now time.Time) int {
	n := 0
	for _, g := range l.Grants {
		if g.live(now) {
			n += g.Left
		}
	}
	return n
}

// NextExpiry returns when the soonest-expiring live credits run out and how many.
func (l Ledger) NextExpiry(now time.Time) (time.Time, int) {
	var at time.Time
	n := 0
	for _, g := range l.Grants {
		if !g.live(now) {
			continue
		}
		switch {
		case at.IsZero() || g.ExpiresAt.Before(at):
			at, n = g.ExpiresAt, g.Left
		case g.ExpiresAt.Equal(at):
			n += g.Left
		}
	}
	return at, n
}

// HasPayment reports whether credits for this payment were already added
// (webhooks can arrive more than once).
func (l Ledger) HasPayment(paymentID string) bool {
	for _, g := range l.Grants {
		if paymentID != "" && g.PaymentID == paymentID {
			return true
		}
	}
	return false
}

// AddPurchase adds credits bought in a payment, valid for Months.
func (l *Ledger) AddPurchase(id, paymentID string, n int, now time.Time) {
	if n <= 0 {
		return
	}
	l.Grants = append(l.Grants, Grant{ID: id, PaymentID: paymentID, Amount: n, Left: n,
		CreatedAt: now.UTC(), ExpiresAt: now.UTC().AddDate(0, Months, 0)})
}

// Spend takes n credits, soonest-expiring first, and returns how many came
// from each grant so they can be given back.
func (l *Ledger) Spend(n int, now time.Time) (map[string]int, error) {
	if n <= 0 {
		return nil, nil
	}
	if l.Balance(now) < n {
		return nil, ErrNotEnough
	}
	idx := make([]int, 0, len(l.Grants))
	for i, g := range l.Grants {
		if g.live(now) {
			idx = append(idx, i)
		}
	}
	sort.SliceStable(idx, func(a, b int) bool { return l.Grants[idx[a]].ExpiresAt.Before(l.Grants[idx[b]].ExpiresAt) })
	used := map[string]int{}
	for _, i := range idx {
		if n == 0 {
			break
		}
		take := min(n, l.Grants[i].Left)
		l.Grants[i].Left -= take
		used[l.Grants[i].ID] += take
		n -= take
	}
	return used, nil
}

// Refund gives back credits taken by Spend. If their grant has expired in the
// meantime they come back as a new 30-day grant, so a failed report never
// costs anything. Credits from a refunded payment are not given back.
func (l *Ledger) Refund(used map[string]int, now time.Time) int {
	back := 0
	var extra []Grant
	for i := range l.Grants {
		g := &l.Grants[i]
		n := used[g.ID]
		if n <= 0 || g.Left < 0 {
			continue
		}
		if spent := g.Amount - g.Left; n > spent {
			n = spent
		}
		if n <= 0 {
			continue
		}
		if now.Before(g.ExpiresAt) {
			g.Left += n
		} else {
			g.Amount -= n // these credits move to the new grant
			extra = append(extra, Grant{ID: g.ID + "-r" + now.UTC().Format("20060102150405"), PaymentID: g.PaymentID,
				Amount: n, Left: n, CreatedAt: now.UTC(), ExpiresAt: now.UTC().AddDate(0, 0, 30)})
		}
		back += n
	}
	l.Grants = append(l.Grants, extra...)
	return back
}

// RevokePayment removes the unspent credits of a refunded payment and marks
// the grant so a later failed report can't give them back. It returns how many
// credits were removed.
func (l *Ledger) RevokePayment(paymentID string) int {
	n := 0
	for i := range l.Grants {
		if paymentID != "" && l.Grants[i].PaymentID == paymentID && l.Grants[i].Left >= 0 {
			n += l.Grants[i].Left
			l.Grants[i].Left = -1 // revoked
		}
	}
	return n
}

// Total adds up a Spend result.
func Total(used map[string]int) int {
	n := 0
	for _, v := range used {
		n += v
	}
	return n
}
