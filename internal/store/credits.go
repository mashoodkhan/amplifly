package store

import (
	"os"
	"path/filepath"
	"time"

	"amplifly/internal/campaign"
	"amplifly/internal/credits"
)

// Credits stores each user's bought campaign credits, apart from the user
// record so a stale copy of the user can never overwrite a purchase.
// FileStore implements it.
type Credits interface {
	GetCredits(userID string) (credits.Ledger, error)
	// UpdateCredits runs fn on the ledger under the store lock and saves it
	// if fn returns nil.
	UpdateCredits(userID string, fn func(*credits.Ledger) error) error
	// CreditPaymentOwner finds the user who bought credits in a payment.
	CreditPaymentOwner(paymentID string) (string, bool)
}

func (s *FileStore) creditDir() string { return filepath.Join(s.dir, "credits") }

func (s *FileStore) GetCredits(userID string) (credits.Ledger, error) {
	var l credits.Ledger
	p, err := s.path("credits", userID)
	if err != nil {
		return l, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, err = readJSON(p, &l)
	return l, err
}

func (s *FileStore) UpdateCredits(userID string, fn func(*credits.Ledger) error) error {
	p, err := s.path("credits", userID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.creditDir(), 0o700); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var l credits.Ledger
	if _, err := readJSON(p, &l); err != nil {
		return err
	}
	if err := fn(&l); err != nil {
		return err
	}
	return writeJSON(p, &l)
}

func (s *FileStore) CreditPaymentOwner(paymentID string) (string, bool) {
	if paymentID == "" {
		return "", false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	files, _ := filepath.Glob(filepath.Join(s.creditDir(), "*.json"))
	for _, f := range files {
		var l credits.Ledger
		if ok, err := readJSON(f, &l); err == nil && ok && l.HasPayment(paymentID) {
			return filepath.Base(f[:len(f)-len(".json")]), true
		}
	}
	return "", false
}

// deleteCredits removes a user's credits (account deletion). Caller holds s.mu.
func (s *FileStore) deleteCreditsLocked(userID string) error {
	p, err := s.path("credits", userID)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// RefundCampaign gives back the credits a campaign report paid with (when it
// failed or was deleted before finishing) and clears them from the campaign.
// The caller saves the campaign afterwards.
func RefundCampaign(s Store, c *campaign.Campaign, now time.Time) error {
	if len(c.CreditsUsed) == 0 {
		return nil
	}
	cs, ok := s.(Credits)
	if !ok {
		return nil
	}
	if err := cs.UpdateCredits(c.OwnerID, func(l *credits.Ledger) error {
		l.Refund(c.CreditsUsed, now)
		return nil
	}); err != nil {
		return err
	}
	c.CreditsUsed = nil
	return nil
}

// FreeUsage remembers which X accounts already had their free report, as
// one-way fingerprints, so deleting and re-creating an account doesn't give
// another one. FileStore implements it.
type FreeUsage interface {
	FreeUsed(fingerprint string) bool
	MarkFreeUsed(fingerprint string) error
}

func (s *FileStore) FreeUsed(fp string) bool {
	p, err := s.path("free_used", fp)
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

func (s *FileStore) MarkFreeUsed(fp string) error {
	p, err := s.path("free_used", fp)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSON(p, map[string]string{"at": time.Now().UTC().Format(time.RFC3339)})
}
