package xapi

// Public reads used by campaign reports: look up posts by id (with their
// authors), read quote posts, and read recent replies. All of these work with
// an app-only bearer token and return public metrics only.

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// PublicPost is a post looked up by id, with public metrics and its author.
type PublicPost struct {
	ID             string    `json:"id"`
	Text           string    `json:"text"`
	CreatedAt      time.Time `json:"created_at"`
	ConversationID string    `json:"conversation_id"`
	AuthorID       string    `json:"author_id"`
	Impressions    int64     `json:"impressions"`
	Likes          int64     `json:"likes"`
	Reposts        int64     `json:"reposts"`
	Replies        int64     `json:"replies"`
	Quotes         int64     `json:"quotes"`
	Bookmarks      int64     `json:"bookmarks"`
}

// Engagements is the sum of public interactions.
func (p PublicPost) Engagements() int64 {
	return p.Likes + p.Reposts + p.Replies + p.Quotes + p.Bookmarks
}

// Author is the public profile of a post's author.
type Author struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Name      string `json:"name"`
	Followers int64  `json:"followers"`
}

// Comment is a reply or quote post, text only (used to read reactions).
type Comment struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	AuthorID string `json:"author_id"`
}

type pubTweet struct {
	ID             string    `json:"id"`
	Text           string    `json:"text"`
	CreatedAt      time.Time `json:"created_at"`
	ConversationID string    `json:"conversation_id"`
	AuthorID       string    `json:"author_id"`
	PublicMetrics  struct {
		Impressions int64 `json:"impression_count"`
		Likes       int64 `json:"like_count"`
		Reposts     int64 `json:"retweet_count"`
		Replies     int64 `json:"reply_count"`
		Quotes      int64 `json:"quote_count"`
		Bookmarks   int64 `json:"bookmark_count"`
	} `json:"public_metrics"`
}

type pubUser struct {
	ID            string `json:"id"`
	Username      string `json:"username"`
	Name          string `json:"name"`
	PublicMetrics struct {
		Followers int64 `json:"followers_count"`
	} `json:"public_metrics"`
}

// PostsByIDs looks up to 100 posts and their authors in one call. Missing,
// deleted or protected posts are simply absent from the result.
func (c *Client) PostsByIDs(ctx context.Context, ids []string) ([]PublicPost, map[string]Author, error) {
	if len(ids) == 0 {
		return nil, map[string]Author{}, nil
	}
	if len(ids) > 100 {
		return nil, nil, fmt.Errorf("x api: at most 100 ids per lookup")
	}
	q := url.Values{
		"ids":          {strings.Join(ids, ",")},
		"tweet.fields": {"created_at,public_metrics,conversation_id,author_id"},
		"expansions":   {"author_id"},
		"user.fields":  {"public_metrics,username,name"},
	}
	var r struct {
		Data     []pubTweet `json:"data"`
		Includes struct {
			Users []pubUser `json:"users"`
		} `json:"includes"`
	}
	if err := c.get(ctx, "/tweets", q, &r); err != nil {
		return nil, nil, err
	}
	if c.Cost != nil {
		c.Cost.addPosts(len(r.Data))
		c.Cost.addUsers(len(r.Includes.Users))
	}
	authors := map[string]Author{}
	for _, u := range r.Includes.Users {
		authors[u.ID] = Author{ID: u.ID, Username: u.Username, Name: u.Name, Followers: u.PublicMetrics.Followers}
	}
	out := make([]PublicPost, 0, len(r.Data))
	for _, t := range r.Data {
		m := t.PublicMetrics
		out = append(out, PublicPost{ID: t.ID, Text: t.Text, CreatedAt: t.CreatedAt, ConversationID: t.ConversationID,
			AuthorID: t.AuthorID, Impressions: m.Impressions, Likes: m.Likes, Reposts: m.Reposts,
			Replies: m.Replies, Quotes: m.Quotes, Bookmarks: m.Bookmarks})
	}
	return out, authors, nil
}

func pageSize(max int) string {
	if max < 10 {
		max = 10 // X minimum for these endpoints
	}
	if max > 100 {
		max = 100
	}
	return fmt.Sprint(max)
}

// QuotePosts reads up to max quote posts of a post (any age), newest first.
func (c *Client) QuotePosts(ctx context.Context, postID string, max int) ([]Comment, error) {
	if max <= 0 {
		return nil, nil
	}
	q := url.Values{"max_results": {pageSize(max)}, "tweet.fields": {"author_id"}}
	var r struct {
		Data []pubTweet `json:"data"`
	}
	if err := c.get(ctx, "/tweets/"+url.PathEscape(postID)+"/quote_tweets", q, &r); err != nil {
		return nil, err
	}
	if c.Cost != nil {
		c.Cost.addPosts(len(r.Data))
	}
	return toComments(r.Data, "", max), nil
}

// RepliesWindow is how far back X's recent search reaches.
const RepliesWindow = 7 * 24 * time.Hour

// RecentReplies reads up to max replies in a post's conversation, leaving out
// the post author's own replies. X only searches the last 7 days, so callers
// should not ask for posts older than RepliesWindow.
func (c *Client) RecentReplies(ctx context.Context, conversationID, authorID string, max int) ([]Comment, error) {
	if max <= 0 {
		return nil, nil
	}
	q := url.Values{
		"query":        {"conversation_id:" + conversationID + " is:reply -is:retweet"},
		"max_results":  {pageSize(max)},
		"tweet.fields": {"author_id"},
	}
	var r struct {
		Data []pubTweet `json:"data"`
	}
	if err := c.get(ctx, "/tweets/search/recent", q, &r); err != nil {
		return nil, err
	}
	if c.Cost != nil {
		c.Cost.addPosts(len(r.Data))
	}
	return toComments(r.Data, authorID, max), nil
}

func toComments(ts []pubTweet, skipAuthor string, max int) []Comment {
	var out []Comment
	for _, t := range ts {
		if skipAuthor != "" && t.AuthorID == skipAuthor {
			continue
		}
		out = append(out, Comment{ID: t.ID, Text: t.Text, AuthorID: t.AuthorID})
		if len(out) >= max {
			break
		}
	}
	return out
}

// QuoteWithAuthor is a quote post with its public metrics and author.
type QuoteWithAuthor struct {
	Post   PublicPost
	Author Author
}

// QuotesWithMetrics reads up to max quote posts of a post with their public
// metrics and authors, 100 per page. more is true when X has more quotes
// than were read.
func (c *Client) QuotesWithMetrics(ctx context.Context, postID string, max int) (out []QuoteWithAuthor, more bool, err error) {
	token := ""
	for len(out) < max {
		q := url.Values{
			"max_results":  {pageSize(max - len(out))},
			"tweet.fields": {"created_at,public_metrics,author_id"},
			"expansions":   {"author_id"},
			"user.fields":  {"public_metrics,username,name"},
		}
		if token != "" {
			q.Set("pagination_token", token)
		}
		var r struct {
			Data     []pubTweet `json:"data"`
			Includes struct {
				Users []pubUser `json:"users"`
			} `json:"includes"`
			Meta struct {
				NextToken string `json:"next_token"`
			} `json:"meta"`
		}
		if err := c.get(ctx, "/tweets/"+url.PathEscape(postID)+"/quote_tweets", q, &r); err != nil {
			return out, false, err
		}
		if c.Cost != nil {
			c.Cost.addPosts(len(r.Data))
			c.Cost.addUsers(len(r.Includes.Users))
		}
		users := map[string]pubUser{}
		for _, u := range r.Includes.Users {
			users[u.ID] = u
		}
		for _, t := range r.Data {
			if len(out) >= max {
				return out, true, nil
			}
			m, u := t.PublicMetrics, users[t.AuthorID]
			out = append(out, QuoteWithAuthor{
				Post: PublicPost{ID: t.ID, Text: t.Text, CreatedAt: t.CreatedAt, AuthorID: t.AuthorID, Impressions: m.Impressions,
					Likes: m.Likes, Reposts: m.Reposts, Replies: m.Replies, Quotes: m.Quotes, Bookmarks: m.Bookmarks},
				Author: Author{ID: u.ID, Username: u.Username, Name: u.Name, Followers: u.PublicMetrics.Followers},
			})
		}
		if r.Meta.NextToken == "" || len(r.Data) == 0 {
			return out, false, nil
		}
		token = r.Meta.NextToken
	}
	return out, token != "", nil
}
