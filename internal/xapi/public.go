package xapi

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"time"

	"amplifly/internal/model"
)

// ErrNotFound means the account doesn't exist, is suspended, or is protected.
var ErrNotFound = errors.New("x account not found or not public")

var handleRE = regexp.MustCompile(`^[A-Za-z0-9_]{1,15}$`)

// ValidHandle reports whether s is a valid X username (without @).
func ValidHandle(s string) bool { return handleRE.MatchString(s) }

// UserByUsername looks up a public account. Billed as one user read.
func (c *Client) UserByUsername(ctx context.Context, username string) (model.Account, error) {
	if !ValidHandle(username) {
		return model.Account{}, ErrNotFound
	}
	var r struct {
		Data *struct {
			ID            string    `json:"id"`
			Name          string    `json:"name"`
			Username      string    `json:"username"`
			Protected     bool      `json:"protected"`
			CreatedAt     time.Time `json:"created_at"`
			PublicMetrics struct {
				Followers int64 `json:"followers_count"`
				Following int64 `json:"following_count"`
			} `json:"public_metrics"`
		} `json:"data"`
	}
	q := url.Values{"user.fields": {"public_metrics,created_at,protected"}}
	if err := c.get(ctx, "/users/by/username/"+username, q, &r); err != nil {
		return model.Account{}, err
	}
	if r.Data == nil || r.Data.ID == "" {
		return model.Account{}, ErrNotFound // X answers 200 with an "errors" list for unknown users
	}
	if c.Cost != nil {
		c.Cost.addUsers(1)
	}
	if r.Data.Protected {
		return model.Account{}, ErrNotFound
	}
	d := r.Data
	return model.Account{ID: d.ID, Username: d.Username, Name: d.Name, CreatedAt: d.CreatedAt,
		Followers: d.PublicMetrics.Followers, Following: d.PublicMetrics.Following}, nil
}

// publicFields leaves out non_public_metrics: X rejects them for other people's posts.
const publicFields = "created_at,public_metrics,conversation_id,referenced_tweets,attachments,entities"

// PublicResult is someone's recent original posts with public metrics only.
type PublicResult struct {
	Posts     []model.Post
	PostReads int  // billable reads
	Capped    bool // more posts existed than max
}

// PublicPosts fetches up to max original posts (no replies or reposts) an
// account published in [start, end), newest first. Pass a zero start for
// "most recent, any date". Every returned post is a billable read, so pages
// are sized to what's still needed.
func (c *Client) PublicPosts(ctx context.Context, userID string, start, end time.Time, max int) (PublicResult, error) {
	var res PublicResult
	if max < 5 {
		max = 5
	}
	q := url.Values{}
	if !start.IsZero() {
		q.Set("start_time", start.UTC().Format(time.RFC3339))
	}
	if !end.IsZero() {
		q.Set("end_time", end.UTC().Format(time.RFC3339))
	}
	q.Set("exclude", "replies,retweets")
	q.Set("tweet.fields", publicFields)
	q.Set("expansions", "attachments.media_keys")
	q.Set("media.fields", "type")
	for page := 0; page < 10; page++ {
		need := max - len(res.Posts)
		size := min(need, 100)
		if size < 5 {
			size = 5 // X minimum page size
		}
		q.Set("max_results", fmt.Sprint(size))
		var p timelinePage
		if err := c.get(ctx, "/users/"+userID+"/tweets", q, &p); err != nil {
			return res, err
		}
		res.PostReads += len(p.Data)
		if c.Cost != nil {
			c.Cost.addPosts(len(p.Data))
		}
		media := map[string]string{}
		for _, m := range p.Includes.Media {
			media[m.Key] = m.Type
		}
		for _, t := range p.Data {
			if len(res.Posts) >= max {
				res.Capped = true
				break
			}
			post := convert(t, media, nil)
			if post.Kind == model.KindReply {
				continue
			}
			res.Posts = append(res.Posts, post)
		}
		if res.Capped || len(res.Posts) >= max {
			res.Capped = res.Capped || p.Meta.NextToken != ""
			return res, nil
		}
		if p.Meta.NextToken == "" {
			return res, nil
		}
		q.Set("pagination_token", p.Meta.NextToken)
	}
	return res, nil
}
