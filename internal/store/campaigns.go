package store

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"

	"amplifly/internal/campaign"
)

// Campaigns stores campaign reports. FileStore implements it.
type Campaigns interface {
	SaveCampaign(c *campaign.Campaign) error
	GetCampaign(id string) (*campaign.Campaign, bool, error)
	ListCampaigns(ownerID string) ([]*campaign.Campaign, error)
	DeleteCampaign(id string) error
	// CampaignPostsSince counts plan-allowance posts in the owner's campaigns
	// created since t (failed ones and posts paid with credits don't count),
	// for the monthly plan limit.
	CampaignPostsSince(ownerID string, t time.Time) int
}

func (s *FileStore) campaignDir() string { return filepath.Join(s.dir, "campaigns") }

func (s *FileStore) SaveCampaign(c *campaign.Campaign) error {
	if err := os.MkdirAll(s.campaignDir(), 0o700); err != nil {
		return err
	}
	p, err := s.path("campaigns", c.ID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSON(p, c)
}

func (s *FileStore) GetCampaign(id string) (*campaign.Campaign, bool, error) {
	p, err := s.path("campaigns", id)
	if err != nil {
		return nil, false, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var c campaign.Campaign
	ok, err := readJSON(p, &c)
	if !ok || err != nil {
		return nil, ok, err
	}
	return &c, true, nil
}

// ListCampaigns returns the owner's campaigns, newest first.
func (s *FileStore) ListCampaigns(ownerID string) ([]*campaign.Campaign, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	files, err := filepath.Glob(filepath.Join(s.campaignDir(), "*.json"))
	if err != nil {
		return nil, err
	}
	var out []*campaign.Campaign
	for _, f := range files {
		var c campaign.Campaign
		if ok, err := readJSON(f, &c); err == nil && ok && c.OwnerID == ownerID {
			out = append(out, &c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *FileStore) DeleteCampaign(id string) error {
	p, err := s.path("campaigns", id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *FileStore) CampaignPostsSince(ownerID string, t time.Time) int {
	cs, err := s.ListCampaigns(ownerID)
	if err != nil {
		return 0
	}
	n := 0
	for _, c := range cs {
		if c.Status != campaign.StatusFailed && !c.CreatedAt.Before(t) {
			n += c.PlanPosts()
		}
	}
	return n
}

// deleteOwnerCampaigns removes every campaign of a user (account deletion).
func (s *FileStore) deleteOwnerCampaigns(ownerID string) error {
	cs, err := s.ListCampaigns(ownerID)
	if err != nil {
		return err
	}
	for _, c := range cs {
		if err := s.DeleteCampaign(c.ID); err != nil {
			return err
		}
	}
	return nil
}
