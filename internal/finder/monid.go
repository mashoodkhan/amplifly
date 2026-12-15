package finder

import (
	"context"
	"strings"
	"time"

	"amplifly/internal/monid"
)

// MonidSource reads public X data through Monid (AnyAPI routes).
type MonidSource struct{ C *monid.Client }

type anyTweet struct {
	ID            string `json:"id"`
	URL           string `json:"url"`
	Text          string `json:"text"`
	CreatedUtc    int64  `json:"createdUtc"`
	IsReply       bool   `json:"isReply"`
	IsPinned      bool   `json:"isPinned"`
	InReplyToID   string `json:"inReplyToId"`
	RetweetedPost any    `json:"retweetedPost"`
	// search naming
	ViewCount     int64 `json:"viewCount"`
	LikeCount     int64 `json:"likeCount"`
	RetweetCount  int64 `json:"retweetCount"`
	ReplyCount    int64 `json:"replyCount"`
	QuoteCount    int64 `json:"quoteCount"`
	BookmarkCount int64 `json:"bookmarkCount"`
	// user_tweets naming
	Views     int64 `json:"views"`
	Likes     int64 `json:"likes"`
	Retweets  int64 `json:"retweets"`
	Replies   int64 `json:"replies"`
	Quotes    int64 `json:"quotes"`
	Bookmarks int64 `json:"bookmarks"`
	// author (search)
	AuthorUsername  string `json:"authorUsername"`
	AuthorHandle    string `json:"authorHandle"`
	AuthorName      string `json:"authorName"`
	AuthorImage     string `json:"authorImage"`
	AuthorBio       string `json:"authorBio"`
	AuthorFollowers int64  `json:"authorFollowers"`
	AuthorFollowing int64  `json:"authorFollowing"`
	AuthorVerified  bool   `json:"authorVerified"`
	AuthorCreated   int64  `json:"authorCreatedUtc"`
}

func (t anyTweet) post() Post {
	reply := t.IsReply || t.InReplyToID != "" || strings.HasPrefix(t.Text, "@")
	p := Post{ID: t.ID, URL: t.URL, Text: t.Text, IsReply: reply, IsRepost: t.RetweetedPost != nil, IsPinned: t.IsPinned,
		Views: t.ViewCount + t.Views, Likes: t.LikeCount + t.Likes, Reposts: t.RetweetCount + t.Retweets,
		Replies: t.ReplyCount + t.Replies, Quotes: t.QuoteCount + t.Quotes, Bookmarks: t.BookmarkCount + t.Bookmarks}
	if t.CreatedUtc > 0 {
		p.Created = time.Unix(t.CreatedUtc, 0)
	}
	h := t.AuthorUsername
	if h == "" {
		h = t.AuthorHandle
	}
	p.Author = Author{Handle: h, Name: t.AuthorName, Avatar: t.AuthorImage, Bio: t.AuthorBio,
		Followers: t.AuthorFollowers, Following: t.AuthorFollowing, Verified: t.AuthorVerified}
	if t.AuthorCreated > 0 {
		p.Author.Created = time.Unix(t.AuthorCreated, 0)
	}
	return p
}

// Search returns up to pages pages (~20 posts each) of popular posts.
// Big searches (over 4 pages) split pages between Top and Latest posts, since
// X's Top results run out after a few pages.
func (s MonidSource) Search(ctx context.Context, query string, pages int) ([]Post, error) {
	if pages <= 4 {
		return s.search(ctx, query, "Top", pages, nil)
	}
	seen := map[string]bool{}
	out, err := s.search(ctx, query, "Top", pages/2, seen)
	if err != nil && len(out) == 0 {
		return out, err
	}
	more, err2 := s.search(ctx, query, "Latest", pages-pages/2, seen)
	out = append(out, more...)
	if err == nil {
		err = err2
	}
	return out, err
}

func (s MonidSource) search(ctx context.Context, query, kind string, pages int, seen map[string]bool) ([]Post, error) {
	var out []Post
	if seen == nil {
		seen = map[string]bool{}
	}
	cursor := ""
	for i := 0; i < pages; i++ {
		in := map[string]any{"query": query, "queryType": kind}
		if cursor != "" {
			in["cursor"] = cursor
		}
		var r struct {
			Data struct {
				Items      []anyTweet `json:"items"`
				NextCursor string     `json:"nextCursor"`
			} `json:"data"`
		}
		if err := s.C.Run(ctx, "anyapi", "/twitter.search", in, 0.003, &r); err != nil {
			return out, err
		}
		added := 0
		for _, t := range r.Data.Items {
			if seen[t.ID] {
				continue
			}
			seen[t.ID] = true
			out = append(out, t.post())
			added++
		}
		if added == 0 || r.Data.NextCursor == "" {
			break
		}
		cursor = r.Data.NextCursor
	}
	return out, nil
}

// userRoutes return view counts (the default route leaves them at 0).
var userRoutes = []string{"getxapi", "twittrapi"}

// UserPosts returns the account's latest ~20 posts.
func (s MonidSource) UserPosts(ctx context.Context, handle string) ([]Post, error) {
	var r struct {
		Data struct {
			Tweets []anyTweet `json:"tweets"`
		} `json:"data"`
	}
	var err error
	for _, route := range userRoutes {
		if err = s.C.Run(ctx, "anyapi", "/twitter.user_tweets", map[string]any{"handle": handle, "route": route}, 0.003, &r); err == nil {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	out := make([]Post, 0, len(r.Data.Tweets))
	for _, t := range r.Data.Tweets {
		out = append(out, t.post())
	}
	return out, nil
}

// Tweets looks up to 100 posts by ID (twitterdata.io, $0.00025 a call).
func (s MonidSource) Tweets(ctx context.Context, ids []string) ([]Post, error) {
	var out []Post
	for len(ids) > 0 {
		n := len(ids)
		if n > 100 {
			n = 100
		}
		var r struct {
			Data []struct {
				ID        string `json:"tweet_id"`
				Text      string `json:"text"`
				URL       string `json:"url"`
				CreatedAt int64  `json:"created_at"`
				Author    struct {
					Username string `json:"username"`
					Name     string `json:"name"`
					Avatar   string `json:"avatar"`
				} `json:"author"`
				Stats struct {
					Views    int64 `json:"views"`
					Likes    int64 `json:"likes"`
					Reposts  int64 `json:"reposts"`
					Replies  int64 `json:"replies"`
					Quotes   int64 `json:"quotes"`
					Bookmark int64 `json:"bookmarks"`
				} `json:"stats"`
			} `json:"data"`
		}
		in := map[string]any{"queryParams": map[string]any{"tweet_ids": ids[:n]}}
		if err := s.C.Run(ctx, "twitterdata.io", "/tweets", in, 0.002, &r); err != nil {
			return out, err
		}
		for _, t := range r.Data {
			p := Post{ID: t.ID, URL: t.URL, Text: t.Text, Views: t.Stats.Views, Likes: t.Stats.Likes, Reposts: t.Stats.Reposts,
				Replies: t.Stats.Replies, Quotes: t.Stats.Quotes, Bookmarks: t.Stats.Bookmark,
				Author: Author{Handle: t.Author.Username, Name: t.Author.Name, Avatar: t.Author.Avatar}}
			if t.CreatedAt > 0 {
				p.Created = time.Unix(t.CreatedAt, 0)
			}
			out = append(out, p)
		}
		ids = ids[n:]
	}
	return out, nil
}
