// Package plan is a brand's campaign workspace: the brief, the creators picked
// for it (usually from a finder shortlist), where each one is in the deal,
// what was agreed, their tracking link and clicks, and their post once live.
// After launch the posted links feed a campaign report.
package plan

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Creator statuses, in deal order.
const (
	Shortlisted = "shortlisted"
	Contacted   = "contacted"
	Agreed      = "agreed"
	Posted      = "posted"
	Paid        = "paid"
	Dropped     = "dropped"
)

// Statuses lists every status with its label, in order.
var Statuses = []struct{ Key, Label string }{
	{Shortlisted, "Shortlisted"}, {Contacted, "Contacted"}, {Agreed, "Agreed"},
	{Posted, "Posted"}, {Paid, "Paid"}, {Dropped, "Dropped"},
}

const MaxCreators = 200

// Plan is one campaign being planned and run.
type Plan struct {
	ID         string    `json:"id"`
	OwnerID    string    `json:"owner_id"`
	Name       string    `json:"name"`
	Product    string    `json:"product,omitempty"`     // what's being promoted, one line
	Link       string    `json:"link,omitempty"`        // where tracking links send people
	Goal       string    `json:"goal,omitempty"`        // e.g. sign-ups for the launch
	Brief      string    `json:"brief,omitempty"`       // key messages, do's and don'ts
	LaunchDate string    `json:"launch_date,omitempty"` // YYYY-MM-DD
	Budget     float64   `json:"budget,omitempty"`      // USD
	Creators   []Creator `json:"creators"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	ReportID   string    `json:"report_id,omitempty"` // campaign report made from it
	CheckedAt  time.Time `json:"checked_at,omitempty"` // last live check of posts
}

// Creator is one creator in the plan.
type Creator struct {
	Handle      string    `json:"handle"`
	Name        string    `json:"name,omitempty"`
	Avatar      string    `json:"avatar,omitempty"`
	Followers   int64     `json:"followers,omitempty"`
	MedianViews int64     `json:"median_views,omitempty"`
	Score       int       `json:"score,omitempty"`
	PriceLow    int       `json:"price_low,omitempty"`
	PriceHigh   int       `json:"price_high,omitempty"`
	Flags       []string  `json:"flags,omitempty"`
	Status      string    `json:"status"`
	Fee         float64   `json:"fee,omitempty"` // agreed, USD
	PostURL     string    `json:"post_url,omitempty"`
	Code        string    `json:"code"` // tracking link code
	Clicks      int       `json:"clicks,omitempty"`
	LastClick   time.Time `json:"last_click,omitempty"`
	Note        string    `json:"note,omitempty"`
	Bio         string    `json:"bio,omitempty"`
	Angle       string    `json:"angle,omitempty"` // suggested post angle for them
	Live        *Live     `json:"live,omitempty"` // their post's numbers, last check
	// Draft approval: the creator opens /d/{DraftToken}, sees the brief and
	// sends their draft; the brand approves it or asks for changes.
	DraftToken  string    `json:"draft_token,omitempty"`
	Draft       string    `json:"draft,omitempty"`
	DraftAt     time.Time `json:"draft_at,omitempty"`
	DraftStatus string    `json:"draft_status,omitempty"` // submitted, approved, changes
	DraftNote   string    `json:"draft_note,omitempty"`   // brand's feedback
}

// Draft states.
const (
	DraftSubmitted = "submitted"
	DraftApproved  = "approved"
	DraftChanges   = "changes"
)

// NewToken is an unguessable token for a creator's draft page.
func NewToken() string {
	b := make([]byte, 18)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// ValidToken reports whether t looks like a NewToken value.
func ValidToken(t string) bool {
	if len(t) != 36 {
		return false
	}
	for _, r := range t {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// FindToken returns the creator with this draft token.
func (p *Plan) FindToken(tok string) (int, bool) {
	for i, c := range p.Creators {
		if c.DraftToken != "" && c.DraftToken == tok {
			return i, true
		}
	}
	return -1, false
}

// DraftsWaiting counts drafts the brand hasn't answered.
func (p *Plan) DraftsWaiting() int {
	n := 0
	for _, c := range p.Creators {
		if c.DraftStatus == DraftSubmitted && c.Status != Dropped {
			n++
		}
	}
	return n
}

// Live is a posted creator's campaign post as of the last check.
type Live struct {
	Views, Likes, Reposts, Replies, Quotes int64
	Disclosed                              bool      // #ad, #sponsored, "paid partnership"...
	Missing                                bool      // post not found (deleted or private)
	CheckedAt                              time.Time `json:"checked_at"`
}

// VsUsual is views divided by the creator's typical views (0 if unknown).
func (c Creator) VsUsual() float64 {
	if c.Live == nil || c.MedianViews <= 0 {
		return 0
	}
	return float64(c.Live.Views) / float64(c.MedianViews)
}

// PostID is the numeric ID at the end of the creator's post URL.
func (c Creator) PostID() string {
	i := strings.LastIndex(c.PostURL, "/status/")
	if i < 0 {
		return ""
	}
	id := c.PostURL[i+len("/status/"):]
	if j := strings.IndexAny(id, "/?#"); j >= 0 {
		id = id[:j]
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return id
}

var disclosureRE = regexp.MustCompile(`(?i)(#(ad|ads|sponsored|spon|paid|partner|partnership|collab|gifted)\b|\bad:|\[ad\]|\bsponsored\b|\bpaid partnership\b|\bin partnership with\b|\bpartnered with\b|\bthanks to @\w+ for sponsoring\b)`)

// HasDisclosure reports whether the post text says it's paid.
func HasDisclosure(text string) bool { return disclosureRE.MatchString(text) }

// Totals sums up where the plan stands.
type Totals struct {
	Creators, Agreed, Posted int
	Committed                float64 // fees of agreed, posted and paid creators
	Paid                     float64
	ExpectedViews            int64 // their typical views, summed
	CPM                      float64
	Clicks                   int
	Left                     float64 // budget minus committed
	OverBudget               bool
	LiveViews                int64   // views on posted creators' posts, last check
	LivePosts                int     // posts with live numbers
	LiveCPM                  float64 // fees of those creators per 1,000 real views
	Undisclosed              int     // live posts with no #ad or similar
}

func (p *Plan) Totals() Totals {
	var t Totals
	for _, c := range p.Creators {
		if c.Status == Dropped {
			continue
		}
		t.Creators++
		t.Clicks += c.Clicks
		switch c.Status {
		case Agreed, Posted, Paid:
			t.Agreed++
			t.Committed += c.Fee
			t.ExpectedViews += c.MedianViews
		}
		if c.Status == Posted || c.Status == Paid {
			t.Posted++
		}
		if c.Status == Paid {
			t.Paid += c.Fee
		}
	}
	var liveFees float64
	for _, c := range p.Creators {
		if c.Status == Dropped || c.Live == nil || c.Live.Missing {
			continue
		}
		t.LivePosts++
		t.LiveViews += c.Live.Views
		liveFees += c.Fee
		if !c.Live.Disclosed {
			t.Undisclosed++
		}
	}
	if t.LiveViews > 0 && liveFees > 0 {
		t.LiveCPM = liveFees / float64(t.LiveViews) * 1000
	}
	if t.ExpectedViews > 0 && t.Committed > 0 {
		t.CPM = t.Committed / float64(t.ExpectedViews) * 1000
	}
	if p.Budget > 0 {
		t.Left = p.Budget - t.Committed
		t.OverBudget = t.Left < 0
	}
	return t
}

// Find returns the creator with this handle (case-insensitive).
func (p *Plan) Find(handle string) (int, bool) {
	for i, c := range p.Creators {
		if strings.EqualFold(c.Handle, handle) {
			return i, true
		}
	}
	return -1, false
}

// Add puts a creator in the plan (no duplicates), giving it a tracking code.
func (p *Plan) Add(c Creator) error {
	c.Handle = strings.TrimPrefix(strings.TrimSpace(c.Handle), "@")
	if !handleRE.MatchString(c.Handle) {
		return fmt.Errorf("%q isn't an X handle", c.Handle)
	}
	if _, ok := p.Find(c.Handle); ok {
		return nil
	}
	if len(p.Creators) >= MaxCreators {
		return fmt.Errorf("a campaign holds up to %d creators", MaxCreators)
	}
	if c.Status == "" {
		c.Status = Shortlisted
	}
	c.Code = NewCode()
	p.Creators = append(p.Creators, c)
	return nil
}

var (
	handleRE = regexp.MustCompile(`^[A-Za-z0-9_]{1,15}$`)
	dateRE   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// ValidStatus reports whether s is a known status.
func ValidStatus(s string) bool {
	for _, st := range Statuses {
		if st.Key == s {
			return true
		}
	}
	return false
}

// CleanLink accepts an http(s) link for tracking links to send people to.
func CleanLink(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || !strings.Contains(u.Host, ".") || u.User != nil {
		return "", errors.New("the link should look like https://yourproduct.com")
	}
	if len(raw) > 500 {
		return "", errors.New("the link is too long")
	}
	return u.String(), nil
}

// CleanDate accepts YYYY-MM-DD or nothing.
func CleanDate(s string) string {
	s = strings.TrimSpace(s)
	if !dateRE.MatchString(s) {
		return ""
	}
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return ""
	}
	return s
}

// Destination is where a creator's tracking link sends people, with UTM tags
// so the brand's own analytics see which creator brought each visit.
func (p *Plan) Destination(c Creator) string {
	u, err := url.Parse(p.Link)
	if err != nil || p.Link == "" {
		return ""
	}
	q := u.Query()
	if q.Get("utm_source") == "" {
		q.Set("utm_source", "x")
	}
	q.Set("utm_medium", "creator")
	q.Set("utm_campaign", slug(p.Name))
	q.Set("utm_content", strings.ToLower(c.Handle))
	u.RawQuery = q.Encode()
	return u.String()
}

func slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "campaign"
	}
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

// NewCode is a short random tracking code.
func NewCode() string {
	const letters = "abcdefghjkmnpqrstuvwxyz23456789"
	b := make([]byte, 7)
	rand.Read(b)
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	return string(b)
}

// NewID is a plan id.
func NewID() string {
	b := make([]byte, 12)
	rand.Read(b)
	return "p" + hex.EncodeToString(b)
}

// OutreachDM is a starting DM for a creator. A person edits and sends it:
// X doesn't allow automated DMs.
func (p *Plan) OutreachDM(c Creator) string {
	name := c.Name
	if name == "" {
		name = "@" + c.Handle
	}
	if i := strings.IndexByte(name, ' '); i > 0 {
		name = name[:i]
	}
	what := p.Product
	if what == "" {
		what = p.Name
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Hey %s, loved your recent posts. We're launching %s", name, what)
	if p.LaunchDate != "" {
		if d, err := time.Parse("2006-01-02", p.LaunchDate); err == nil {
			fmt.Fprintf(&b, " on %s", d.Format("Jan 2"))
		}
	}
	b.WriteString(" and think your audience would genuinely like it.")
	if c.Angle != "" {
		b.WriteString("\n\nAn idea for your angle: " + strings.TrimSpace(c.Angle))
	}
	b.WriteString("\n\nWould you be open to a paid post about it? ")
	if c.PriceHigh > 0 {
		fmt.Fprintf(&b, "Happy to discuss a fee in the $%d–%d range. ", c.PriceLow, c.PriceHigh)
	}
	b.WriteString("We'll share a short brief and you keep your own voice; it'll be marked as an ad.")
	return b.String()
}

// PostLinks is the creators' posted links with fees, one per line, in the
// format campaign reports read.
func (p *Plan) PostLinks() string {
	var lines []string
	for _, c := range p.Creators {
		if c.PostURL == "" || c.Status == Dropped {
			continue
		}
		line := c.PostURL
		if c.Fee > 0 {
			line += fmt.Sprintf(" $%g", c.Fee)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
