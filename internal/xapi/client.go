// Package xapi talks to the X API v2 with a user's OAuth token.
//
// Every number in a report comes from here. Nothing is estimated.
package xapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"amplifly/internal/model"
)

// BaseURL is a var so tests can point the client at a fake server.
var BaseURL = "https://api.x.com/2"

// Cost tracks billable reads so every report records what it cost to make.
type Cost struct {
	mu        sync.Mutex
	PostReads int64   `json:"post_reads"`
	UserReads int64   `json:"user_reads"`
	PostRate  float64 `json:"post_rate_usd"`
	UserRate  float64 `json:"user_rate_usd"`
}

func (c *Cost) addPosts(n int) { c.mu.Lock(); c.PostReads += int64(n); c.mu.Unlock() }
func (c *Cost) addUsers(n int) { c.mu.Lock(); c.UserReads += int64(n); c.mu.Unlock() }

// USD is an upper-bound estimate: X dedupes repeat reads of the same resource
// within a UTC day, so the real charge can be lower.
func (c *Cost) USD() float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return float64(c.PostReads)*c.PostRate + float64(c.UserReads)*c.UserRate
}

type Client struct {
	Token string
	HTTP  *http.Client
	Cost  *Cost
	base  string
}

func New(token string, cost *Cost) *Client {
	return &Client{Token: token, HTTP: &http.Client{Timeout: 30 * time.Second}, Cost: cost, base: BaseURL}
}

// ErrUnauthorized means the token is invalid or expired and should be refreshed.
var ErrUnauthorized = errors.New("x api: unauthorized")

// ErrNoCredits means the X developer account has run out of pay-per-use
// credits (or hit its spending cap). Every call fails until it's topped up.
var ErrNoCredits = errors.New("x api: out of credits")

// OnNoCredits, when set, is called (in its own goroutine) each time X says the
// credits are used up. main uses it to email the owner.
var OnNoCredits func()

var noCreditsAt atomic.Int64 // unix seconds of the last out-of-credits answer

// CreditsPause is how long callers hold off after X says the credits are used
// up, so hundreds of queued reports don't keep asking.
const CreditsPause = 30 * time.Minute

// NoCredits reports whether X said the credits were used up in the last
// CreditsPause. A successful call clears it.
func NoCredits() bool {
	at := noCreditsAt.Load()
	return at != 0 && time.Since(time.Unix(at, 0)) < CreditsPause
}

// ResetNoCredits clears the pause (tests, or after topping up).
func ResetNoCredits() { noCreditsAt.Store(0) }

func markNoCredits() {
	noCreditsAt.Store(time.Now().Unix())
	if OnNoCredits != nil {
		go OnNoCredits()
	}
}

// outOfCredits recognises X's answers for a drained pay-per-use balance or a
// spending cap: 402, or 429/403 that name credits or a usage cap.
func outOfCredits(status int, body []byte) bool {
	if status == http.StatusPaymentRequired {
		return true
	}
	if status != http.StatusTooManyRequests && status != http.StatusForbidden {
		return false
	}
	b := strings.ToLower(string(body))
	return strings.Contains(b, "credit") || strings.Contains(b, "usagecapexceeded") || strings.Contains(b, "usage cap") || strings.Contains(b, "spend")
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	u := c.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	if NoCredits() {
		return ErrNoCredits // don't ask again until the pause is over
	}
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.Token)
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusOK:
			noCreditsAt.Store(0)
			return json.Unmarshal(body, out)
		case outOfCredits(resp.StatusCode, body):
			markNoCredits()
			return ErrNoCredits
		case resp.StatusCode == http.StatusUnauthorized:
			return ErrUnauthorized
		case resp.StatusCode == http.StatusTooManyRequests:
			wait := 60 * time.Second
			if reset, err := strconv.ParseInt(resp.Header.Get("x-rate-limit-reset"), 10, 64); err == nil {
				if d := time.Until(time.Unix(reset, 0)); d > 0 && d < 15*time.Minute {
					wait = d + time.Second
				}
			}
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return ctx.Err()
			}
		case resp.StatusCode >= 500:
			time.Sleep(time.Duration(attempt+1) * 2 * time.Second)
		default:
			return fmt.Errorf("x api %s: status %d: %s", path, resp.StatusCode, body)
		}
	}
	return fmt.Errorf("x api %s: gave up after retries", path)
}

// Me returns the signed-in user's profile and follower counts.
func (c *Client) Me(ctx context.Context) (model.Account, error) {
	var r struct {
		Data struct {
			ID            string    `json:"id"`
			Name          string    `json:"name"`
			Username      string    `json:"username"`
			CreatedAt     time.Time `json:"created_at"`
			Avatar        string    `json:"profile_image_url"`
			PublicMetrics struct {
				Followers int64 `json:"followers_count"`
				Following int64 `json:"following_count"`
			} `json:"public_metrics"`
		} `json:"data"`
	}
	q := url.Values{"user.fields": {"public_metrics,created_at,profile_image_url"}}
	if err := c.get(ctx, "/users/me", q, &r); err != nil {
		return model.Account{}, err
	}
	if c.Cost != nil {
		c.Cost.addUsers(1)
	}
	d := r.Data
	return model.Account{ID: d.ID, Username: d.Username, Name: d.Name,
		Followers: d.PublicMetrics.Followers, Following: d.PublicMetrics.Following, CreatedAt: d.CreatedAt,
		AvatarURL: BigAvatar(d.Avatar)}, nil
}

// BigAvatar turns X's small "_normal" profile photo URL into the 200px one,
// and drops anything that isn't an https image on X's own image host.
func BigAvatar(u string) string {
	if !strings.HasPrefix(u, "https://pbs.twimg.com/") {
		return ""
	}
	return strings.Replace(u, "_normal.", "_200x200.", 1)
}

// tweet mirrors the X API v2 tweet object (only fields we request).
type tweet struct {
	ID               string    `json:"id"`
	Text             string    `json:"text"`
	CreatedAt        time.Time `json:"created_at"`
	ConversationID   string    `json:"conversation_id"`
	InReplyToUserID  string    `json:"in_reply_to_user_id"`
	ReferencedTweets []struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	} `json:"referenced_tweets"`
	Attachments struct {
		MediaKeys []string `json:"media_keys"`
		PollIDs   []string `json:"poll_ids"`
	} `json:"attachments"`
	Entities struct {
		URLs []struct {
			ExpandedURL string `json:"expanded_url"`
		} `json:"urls"`
	} `json:"entities"`
	PublicMetrics struct {
		Retweets    int64 `json:"retweet_count"`
		Replies     int64 `json:"reply_count"`
		Likes       int64 `json:"like_count"`
		Quotes      int64 `json:"quote_count"`
		Bookmarks   int64 `json:"bookmark_count"`
		Impressions int64 `json:"impression_count"`
	} `json:"public_metrics"`
	NonPublicMetrics *struct {
		Impressions   int64 `json:"impression_count"`
		LinkClicks    int64 `json:"url_link_clicks"`
		ProfileClicks int64 `json:"user_profile_clicks"`
	} `json:"non_public_metrics"`
}

type timelinePage struct {
	Data     []tweet `json:"data"`
	Includes struct {
		Media []struct {
			Key  string `json:"media_key"`
			Type string `json:"type"`
		} `json:"media"`
		Users []struct {
			ID       string `json:"id"`
			Username string `json:"username"`
		} `json:"users"`
	} `json:"includes"`
	Meta struct {
		ResultCount int    `json:"result_count"`
		NextToken   string `json:"next_token"`
	} `json:"meta"`
}

// FetchOptions controls a timeline fetch. The caps keep every plan profitable.
type FetchOptions struct {
	Start, End   time.Time
	OriginalCap  int // max original posts kept (0 = unlimited)
	ReplyCap     int // max replies to others kept (0 = unlimited)
	MaxPostReads int // hard stop on billable post reads across both passes (0 = unlimited)
}

// FetchResult is everything the stats engine needs.
type FetchResult struct {
	Posts           []model.Post
	OriginalsCapped bool // plan cap cut off older original posts
	RepliesCapped   bool // plan cap cut off older replies
	BudgetHit       bool // MaxPostReads stopped the fetch early
	RepliesFetched  int
	PostReads       int // billable (unique) post reads for this fetch
}

const tweetFields = "created_at,public_metrics,non_public_metrics,conversation_id,in_reply_to_user_id,referenced_tweets,attachments,entities"

// FetchWindow pulls the user's posts and replies created in [Start, End),
// newest first, within the plan's caps.
//
// Pass 1 fetches originals only (exclude=replies,retweets). Pass 2 fetches the
// timeline with replies. Originals seen in pass 1 come back in pass 2, but X
// bills a resource once per UTC day, so only new posts count as reads. If
// pass 1 hit the originals cap, pass 2 only covers the same time span, so
// both lists describe the same period.
func (c *Client) FetchWindow(ctx context.Context, userID string, opt FetchOptions) (FetchResult, error) {
	var res FetchResult
	seen := map[string]bool{}
	budget := func() int { // remaining billable reads, -1 = unlimited
		if opt.MaxPostReads <= 0 {
			return -1
		}
		return opt.MaxPostReads - res.PostReads
	}

	// Pass 1: originals. Page size never exceeds what the cap still allows,
	// so we don't pay for originals we would throw away.
	origCount := 0
	origNeed := func() int {
		if opt.OriginalCap <= 0 {
			return -1
		}
		return opt.OriginalCap - origCount
	}
	err := c.walk(ctx, userID, opt.Start, opt.End, "replies,retweets", budget, origNeed, func(p model.Post) bool {
		seen[p.ID] = true
		res.PostReads++ // every returned post is billed
		res.Posts = append(res.Posts, p)
		origCount++
		return true
	}, &res.BudgetHit)
	if opt.OriginalCap > 0 && origCount >= opt.OriginalCap {
		res.OriginalsCapped = true
	}
	if err != nil {
		return res, fmt.Errorf("fetch originals: %w", err)
	}

	// Pass 2: replies (and thread parts), limited to the span pass 1 covered.
	start := opt.Start
	if res.OriginalsCapped && len(res.Posts) > 0 {
		start = res.Posts[len(res.Posts)-1].CreatedAt
	}
	replies := 0
	if !res.BudgetHit {
		err = c.walk(ctx, userID, start, opt.End, "retweets", budget, nil, func(p model.Post) bool {
			if seen[p.ID] {
				return true // already have it, not billed again
			}
			res.PostReads++ // new resource: billed whether we keep it or not
			if p.Kind != model.KindReply {
				return true // an original outside pass 1's cap: billed, not kept
			}
			toOthers := p.InReplyToUserID != userID
			if toOthers && opt.ReplyCap > 0 && replies >= opt.ReplyCap {
				res.RepliesCapped = true
				return false
			}
			seen[p.ID] = true
			res.Posts = append(res.Posts, p)
			if toOthers {
				replies++
			}
			return true
		}, &res.BudgetHit)
		if err != nil {
			return res, fmt.Errorf("fetch replies: %w", err)
		}
	}

	classify(userID, res.Posts)
	for _, p := range res.Posts {
		if p.Kind == model.KindReply {
			res.RepliesFetched++
		}
	}
	return res, nil
}

// walk pages through the timeline newest-first, calling keep for each post
// until keep returns false, the window ends, or the read budget runs out.
// Page size is shrunk to the remaining budget so we never pay for posts we
// would throw away.
func (c *Client) walk(ctx context.Context, userID string, start, end time.Time, exclude string,
	budget, need func() int, keep func(model.Post) bool, budgetHit *bool) error {
	q := url.Values{}
	q.Set("start_time", start.UTC().Format(time.RFC3339))
	q.Set("end_time", end.UTC().Format(time.RFC3339))
	q.Set("exclude", exclude)
	q.Set("tweet.fields", tweetFields)
	q.Set("expansions", "attachments.media_keys,in_reply_to_user_id")
	q.Set("media.fields", "type")
	q.Set("user.fields", "username")

	for page := 0; page < 50; page++ {
		size := 100
		if need != nil {
			n := need()
			if n == 0 {
				return nil // cap reached
			}
			if n > 0 && n < size {
				size = n
			}
		}
		if b := budget(); b >= 0 {
			if b < 5 { // X's minimum page size is 5
				*budgetHit = true
				return nil
			}
			if b < size {
				size = b
			}
		}
		if size < 5 {
			size = 5 // X minimum; at most 4 extra reads, covered by the 10-read slack
		}
		q.Set("max_results", fmt.Sprint(size))

		var p timelinePage
		if err := c.get(ctx, "/users/"+userID+"/tweets", q, &p); err != nil {
			return err
		}
		if c.Cost != nil {
			c.Cost.addPosts(len(p.Data)) // upper bound: X may dedupe repeats within a UTC day
		}
		media := map[string]string{}
		for _, m := range p.Includes.Media {
			media[m.Key] = m.Type
		}
		users := map[string]string{}
		for _, u := range p.Includes.Users {
			users[u.ID] = u.Username
		}
		for _, t := range p.Data {
			if !keep(convert(t, media, users)) {
				return nil
			}
		}
		if p.Meta.NextToken == "" {
			return nil
		}
		q.Set("pagination_token", p.Meta.NextToken)
	}
	return nil
}

func isReply(t tweet) bool {
	for _, r := range t.ReferencedTweets {
		if r.Type == "replied_to" {
			return true
		}
	}
	return false
}

func isQuote(t tweet) bool {
	for _, r := range t.ReferencedTweets {
		if r.Type == "quoted" {
			return true
		}
	}
	return false
}

func convert(t tweet, media, users map[string]string) model.Post {
	p := model.Post{
		ID:                t.ID,
		Text:              t.Text,
		CreatedAt:         t.CreatedAt,
		ConversationID:    t.ConversationID,
		InReplyToUserID:   t.InReplyToUserID,
		InReplyToUsername: users[t.InReplyToUserID],
		Impressions:       t.PublicMetrics.Impressions,
		Likes:             t.PublicMetrics.Likes,
		Reposts:           t.PublicMetrics.Retweets,
		Replies:           t.PublicMetrics.Replies,
		Quotes:            t.PublicMetrics.Quotes,
		Bookmarks:         t.PublicMetrics.Bookmarks,
		Format:            format(t, media),
	}
	if np := t.NonPublicMetrics; np != nil {
		p.HasPrivateMetrics = true
		if np.Impressions > 0 {
			p.Impressions = np.Impressions
		}
		p.ProfileClicks = np.ProfileClicks
		p.LinkClicks = np.LinkClicks
	}
	switch {
	case isReply(t):
		p.Kind = model.KindReply // refined to thread_part in classify
	case isQuote(t):
		p.Kind = model.KindQuote
	default:
		p.Kind = model.KindPost
	}
	return p
}

func format(t tweet, media map[string]string) model.Format {
	if len(t.Attachments.PollIDs) > 0 {
		return model.FormatPoll
	}
	hasImage := false
	for _, k := range t.Attachments.MediaKeys {
		switch media[k] {
		case "video", "animated_gif":
			return model.FormatVideo
		case "photo":
			hasImage = true
		}
	}
	if hasImage {
		return model.FormatImage
	}
	for _, u := range t.Entities.URLs {
		host := u.ExpandedURL
		if pu, err := url.Parse(u.ExpandedURL); err == nil {
			host = strings.ToLower(pu.Host)
		}
		if host != "" && !strings.HasSuffix(host, "x.com") && !strings.HasSuffix(host, "twitter.com") {
			return model.FormatLink
		}
	}
	return model.FormatText
}

// classify marks self-replies as thread parts and their roots as threads.
func classify(selfID string, posts []model.Post) {
	threadRoots := map[string]bool{}
	for i := range posts {
		if posts[i].Kind == model.KindReply && posts[i].InReplyToUserID == selfID {
			posts[i].Kind = model.KindThreadPart
			threadRoots[posts[i].ConversationID] = true
		}
	}
	for i := range posts {
		if posts[i].Kind == model.KindPost && threadRoots[posts[i].ID] {
			posts[i].Kind = model.KindThread
		}
	}
}
