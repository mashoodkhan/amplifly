// Package plans defines what each plan includes and the hard limits that keep
// every plan profitable even for a user who maxes out everything.
//
// Worst-case monthly cost per user (X API at $0.005/post read, up to 3 Grok
// calls per report, 4.33 reports/month), against worst-case net revenue after
// payment fees and sales tax (see docs/pricing.md):
//
//	Starter  $1.60/mo   ($7  -> ~$5.01 net, 68% margin)
//	Creator  $5.72/mo   ($15 -> 49% margin, yearly $150 -> 41%)
//
// Creators pay a fixed price: Starter (report + what worked / what to avoid)
// or Creator (+ 14 ready-to-post posts a week, 2 a day). Agencies don't
// subscribe: they buy credits and pay per use (see Credit* below), which keeps
// every action at 69%+ worst-case margin even on the cheapest credit.
//
// A campaign post costs at most about $0.32 (campaign.ReadsPerPost = 56 post
// reads, one user read, comment labelling). python3 tools/margin.py has the math.
//
// If X or xAI raise prices, lower these caps or raise prices, then re-run the
// margin check before changing anything here.
package plans

import (
	"fmt"
	"time"

	"amplifly/internal/model"
)

type Limits struct {
	Name           string
	WeeklyReports  bool
	OriginalCap    int // max original posts analysed per report
	ReplyCap       int // max replies analysed per report
	MaxPostReads   int // hard stop on billable (unique) X post reads per report: caps + 10 slack for thread parts
	NicheTrends    bool
	Ideas          int  // ready-to-post posts in each report (0 = none)
	Competitors    int  // accounts compared in each weekly report
	MidWeekCheck   bool // Tuesday check on the week so far
	HistoryMonths  int  // 0 = unlimited
	WeekOverWeek   bool
	FullReplyStats bool
	Accounts       int // X accounts on one subscription (0 or 1 = just your own)
	// CampaignPosts is how many creator posts can go into campaign reports per
	// calendar month (UTC). Each post costs at most campaign.ReadsPerPost reads.
	CampaignPosts int
	WhiteLabel    bool // own name, logo and colour on client-facing reports
	// PayPerUse: no subscription; weekly reports are paid with credits.
	PayPerUse bool
	// AlgoUpdates: X algorithm guide + updates in reports and the app, and an
	// email when X changes it. Costs nothing per user (one shared check).
	AlgoUpdates bool
}

// What each pay-per-use action costs in credits. Worst-case X + AI cost per
// action is kept under $0.55 per credit; at the cheapest credit ($1.75 net
// after tax and fees on the 200-pack) that's a 69%+ margin.
const (
	CreditsWeeklyReport = 2   // one account's weekly report incl. its 14 ready posts (~$1.08 worst)
	CreditsLaunch       = 3   // launch report, up to LaunchBaseQuotes quotes (~$1.56 worst)
	LaunchBaseQuotes    = 100 // quotes included in a launch report
	LaunchQuotesPerCred = 25  // each extra credit reads this many more quotes (~$0.38 worst)
	LaunchMaxQuotes     = 500
	CreditsFinder       = 1 // creator shortlist (~$0.02 of public data via Monid)
	CreditsCampaignPost = 1 // one creator post in a campaign report (~$0.32 worst)
)

// LaunchCredits is the credit cost of a launch report reading up to quotes quotes.
func LaunchCredits(quotes int) int {
	if quotes <= LaunchBaseQuotes {
		return CreditsLaunch
	}
	extra := quotes - LaunchBaseQuotes
	return CreditsLaunch + (extra+LaunchQuotesPerCred-1)/LaunchQuotesPerCred
}

var All = map[string]Limits{
	"free": {Name: "Free", WeeklyReports: false, OriginalCap: 30, ReplyCap: 30, MaxPostReads: 70,
		Ideas: 0, HistoryMonths: 1},
	"starter": {Name: "Starter", WeeklyReports: true, OriginalCap: 30, ReplyCap: 30, MaxPostReads: 70,
		Ideas: 0, HistoryMonths: 3, WeekOverWeek: true},
	"creator": {Name: "Creator", WeeklyReports: true, OriginalCap: 50, ReplyCap: 150, MaxPostReads: 210,
		NicheTrends: true, Ideas: 14, HistoryMonths: 12, WeekOverWeek: true, FullReplyStats: true, AlgoUpdates: true},
	// Agency: pay as you go. No subscription; every weekly report (per
	// account), launch report and campaign post is paid with credits.
	"agency": {Name: "Agency", WeeklyReports: true, OriginalCap: 40, ReplyCap: 100, MaxPostReads: 150,
		NicheTrends: true, Ideas: 14, HistoryMonths: 12, WeekOverWeek: true, FullReplyStats: true, Accounts: 25,
		WhiteLabel: true, PayPerUse: true, AlgoUpdates: true},
}

// CompetitorPostCap is how many of each competitor's posts one report reads.
const CompetitorPostCap = 30

// Get returns the limits for a plan; unknown plans get Free limits.
func Get(plan string) Limits {
	if l, ok := All[plan]; ok {
		return l
	}
	return All["free"]
}

// Effective returns the plan a user has right now: a cancelled plan stays
// active until PlanEndsAt, then falls back to free.
func Effective(u model.User, now time.Time) string {
	if u.Plan == "" {
		return "free"
	}
	if !u.PlanEndsAt.IsZero() && !now.Before(u.PlanEndsAt) {
		return "free"
	}
	return u.Plan
}

// ForAccount returns the plan for an X account. An account added by an Agency
// customer gets the owner's plan while the owner is on a multi-account plan,
// and free otherwise. owner may be nil if it could not be found.
func ForAccount(u model.User, owner *model.User, now time.Time) string {
	if u.OwnerID == "" {
		return Effective(u, now)
	}
	if owner == nil {
		return "free"
	}
	if p := Effective(*owner, now); Get(p).Accounts > 1 {
		return p
	}
	return "free"
}

// Order lists the individual paid plans for pricing pages (Agency is shown separately).
var Order = []string{"starter", "creator"}

// Paid lists every plan that can be bought.
var Paid = []string{"starter", "creator"}

// PriceUSD is the monthly / yearly price shown on the site. Keep in sync with
// the Dodo products and docs/pricing.md.
var PriceUSD = map[string][2]int{
	"starter": {7, 70},
	"creator": {15, 150},
}

// Pack is a one-time credit pack. Credits pay for agency weekly reports,
// launch reports and campaign posts (see Credits* above) and last 12 months
// (see internal/credits). Keep prices in sync with the Dodo products.
type Pack struct {
	Key      string // used in forms and Dodo metadata, e.g. "credits50"
	Credits  int
	PriceUSD int
}

var Packs = []Pack{
	{Key: "credits5", Credits: 5, PriceUSD: 19},
	{Key: "credits10", Credits: 10, PriceUSD: 39},
	{Key: "credits50", Credits: 50, PriceUSD: 149},
	{Key: "credits200", Credits: 200, PriceUSD: 449},
}

// PackByKey finds a pack.
func PackByKey(key string) (Pack, bool) {
	for _, p := range Packs {
		if p.Key == key {
			return p, true
		}
	}
	return Pack{}, false
}

// PerCreditCents is the pack price per credit in cents, rounded.
func (p Pack) PerCreditCents() int { return (p.PriceUSD*100 + p.Credits/2) / p.Credits }

// PerCredit is the price per credit for display, e.g. "$2.98".
func (p Pack) PerCredit() string {
	c := p.PerCreditCents()
	return fmt.Sprintf("$%d.%02d", c/100, c%100)
}
