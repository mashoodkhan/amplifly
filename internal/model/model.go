// Package model holds the core data types shared across the app.
package model

import "time"

// Kind is what a post is in relation to the author's own timeline.
type Kind string

const (
	KindPost       Kind = "post"        // original top-level post
	KindThread     Kind = "thread"      // top-level post the author continued with self-replies
	KindThreadPart Kind = "thread_part" // self-reply that continues a thread
	KindReply      Kind = "reply"       // reply to someone else
	KindQuote      Kind = "quote"       // quote post
)

// Format is the main media type of a post.
type Format string

const (
	FormatText  Format = "text"
	FormatImage Format = "image"
	FormatVideo Format = "video"
	FormatLink  Format = "link"
	FormatPoll  Format = "poll"
)

// Post is one post or reply with its metrics, exactly as returned by the X API.
type Post struct {
	ID                string    `json:"id"`
	Text              string    `json:"text"`
	CreatedAt         time.Time `json:"created_at"`
	Kind              Kind      `json:"kind"`
	Format            Format    `json:"format"`
	ConversationID    string    `json:"conversation_id"`
	InReplyToUserID   string    `json:"in_reply_to_user_id,omitempty"`
	InReplyToUsername string    `json:"in_reply_to_username,omitempty"`

	Impressions   int64 `json:"impressions"`
	Likes         int64 `json:"likes"`
	Reposts       int64 `json:"reposts"`
	Replies       int64 `json:"replies"`
	Quotes        int64 `json:"quotes"`
	Bookmarks     int64 `json:"bookmarks"`
	ProfileClicks int64 `json:"profile_clicks"` // private metric, needs user OAuth
	LinkClicks    int64 `json:"link_clicks"`    // private metric, needs user OAuth

	// HasPrivateMetrics is false when X did not return non_public_metrics
	// (e.g. post older than 30 days). Reports must not show 0 as if it were real.
	HasPrivateMetrics bool `json:"has_private_metrics"`
}

// Engagements is the sum of public interactions.
func (p Post) Engagements() int64 {
	return p.Likes + p.Reposts + p.Replies + p.Quotes + p.Bookmarks
}

// EngagementRate is engagements / impressions (0..1). 0 when no impressions.
func (p Post) EngagementRate() float64 {
	if p.Impressions == 0 {
		return 0
	}
	return float64(p.Engagements()) / float64(p.Impressions)
}

// IsOriginal reports whether the post is something the author published on
// their own timeline (not a reply to others, not a thread continuation).
func (p Post) IsOriginal() bool {
	return p.Kind == KindPost || p.Kind == KindThread || p.Kind == KindQuote
}

// User is a customer who signed in with X.
type User struct {
	ID       string `json:"id"` // X user id
	Username string `json:"username"`
	Name     string `json:"name"`
	Email    string `json:"email,omitempty"`
	// EmailVerified: the user proved they own Email with a sign-in link. Only
	// verified addresses can be used to sign in.
	EmailVerified bool   `json:"email_verified,omitempty"`
	Timezone      string `json:"timezone"` // IANA, e.g. Asia/Kolkata
	Niche         string `json:"niche,omitempty"`
	Plan          string `json:"plan"` // free | starter | creator | pro | agency
	// OwnerID is set when this X account was added by an Agency customer.
	// It has no billing of its own: its plan comes from the owner, and its
	// reports are emailed to the owner.
	OwnerID string `json:"owner_id,omitempty"`
	// Brand is the agency's own branding for client-facing reports (white-label).
	Brand *Brand `json:"brand,omitempty"`
	// Competitors are X usernames (without @) tracked on plans that include it.
	Competitors []string `json:"competitors,omitempty"`
	// Billing (Dodo Payments). Plan is set only by verified webhooks.
	PlanEndsAt         time.Time `json:"plan_ends_at,omitempty"` // cancelled: paid access lasts until then
	DodoCustomerID     string    `json:"dodo_customer_id,omitempty"`
	DodoSubscriptionID string    `json:"dodo_subscription_id,omitempty"`
	LastBillingEventAt time.Time `json:"last_billing_event_at,omitempty"` // ignore out-of-order webhooks

	// FreeReportNote explains why no free report was made (abuse guards).
	FreeReportNote string `json:"free_report_note,omitempty"`
	// SignupPending: the first report couldn't be made yet (X credits ran
	// out); the scheduler retries it every hour.
	SignupPending bool `json:"signup_pending,omitempty"`
	// FinderFreeUsed: the account's one free creator shortlist is used.
	FinderFreeUsed bool      `json:"finder_free_used,omitempty"`
	CreatedAt      time.Time `json:"created_at"`

	// Encrypted OAuth tokens (see internal/crypto).
	AccessTokenEnc  string    `json:"access_token_enc,omitempty"`
	RefreshTokenEnc string    `json:"refresh_token_enc,omitempty"`
	TokenExpiry     time.Time `json:"token_expiry"`
	// SessionsAfter: sign-in cookies issued before this time are refused
	// (set on log out, so a copied cookie stops working).
	SessionsAfter time.Time `json:"sessions_after,omitempty"`
}

// Brand replaces Amplifly's name, logo and accent colour on reports an agency
// sends to its clients.
type Brand struct {
	Name  string `json:"name"`
	Color string `json:"color,omitempty"` // #RRGGBB
	Logo  string `json:"logo,omitempty"`  // data:image/png;base64,... (PNG or JPEG, small)
}

// Account is a point-in-time snapshot of the X profile.
type Account struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	Name      string    `json:"name"`
	Followers int64     `json:"followers"`
	Following int64     `json:"following"`
	CreatedAt time.Time `json:"created_at"` // when the X account was created
	AvatarURL string    `json:"avatar_url,omitempty"`
}

// Window is the date range a report covers: [Start, End).
type Window struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	// Key uniquely identifies the window for idempotency, e.g. "2026-11-20".
	Key string `json:"key"`
	// Partial is true for a signup report where the newest posts may still grow.
	Partial bool `json:"partial"`
}
