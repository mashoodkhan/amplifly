package campaign

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"amplifly/internal/grok"
	"amplifly/internal/xapi"
)

// Reader is the X API surface a campaign needs (fakeable in tests).
type Reader interface {
	PostsByIDs(ctx context.Context, ids []string) ([]xapi.PublicPost, map[string]xapi.Author, error)
	QuotePosts(ctx context.Context, postID string, max int) ([]xapi.Comment, error)
	RecentReplies(ctx context.Context, conversationID, authorID string, max int) ([]xapi.Comment, error)
	PublicPosts(ctx context.Context, userID string, start, end time.Time, max int) (xapi.PublicResult, error)
}

// Label is the AI's reading of one comment. Go does all the counting.
type Label struct {
	Sentiment string // pos | neu | neg
	Buying    bool   // signs of trying or buying
	Question  string // short topic of a question asked, or ""
}

// Classifier labels comments. Nil means no AI: the report shows comment
// counts but not sentiment or questions.
type Classifier interface {
	Classify(ctx context.Context, brand string, comments []string) ([]Label, error)
}

// Build fetches everything for a campaign and computes the result.
func Build(ctx context.Context, rd Reader, cls Classifier, c *Campaign, now time.Time) (Result, error) {
	ids := make([]string, 0, len(c.Entries))
	for _, e := range c.Entries {
		ids = append(ids, e.PostID)
	}
	posts, authors, err := rd.PostsByIDs(ctx, ids)
	if err != nil {
		return Result{}, fmt.Errorf("reading posts: %w", err)
	}

	// Each creator's usual reach: their original posts before their (first) campaign post.
	first := map[string]time.Time{}
	campaignIDs := map[string]bool{}
	for _, p := range posts {
		campaignIDs[p.ID] = true
		if t, ok := first[p.AuthorID]; !ok || p.CreatedAt.Before(t) {
			first[p.AuthorID] = p.CreatedAt
		}
	}
	usual := map[string][]int64{}
	for author, t := range first {
		pr, err := rd.PublicPosts(ctx, author, time.Time{}, t, BaselineCap)
		if err != nil {
			continue // no baseline for this creator; the report says so
		}
		for _, p := range pr.Posts {
			if !campaignIDs[p.ID] {
				usual[author] = append(usual[author], p.Impressions)
			}
		}
	}

	// What people said: replies (last 7 days only) and quote posts.
	var comments []string
	var re Reactions
	for _, p := range posts {
		quotes, err := rd.QuotePosts(ctx, p.ID, QuoteCap)
		if err == nil {
			re.Quotes += len(quotes)
			for _, q := range quotes {
				comments = append(comments, q.Text)
			}
		}
		if now.Sub(p.CreatedAt) > xapi.RepliesWindow {
			re.OldPosts++
			continue
		}
		replies, err := rd.RecentReplies(ctx, p.ConversationID, p.AuthorID, ReplyCap)
		if err == nil {
			re.Replies += len(replies)
			for _, r := range replies {
				comments = append(comments, r.Text)
			}
		}
	}
	re.Read = len(comments)

	res := Compute(Input{Entries: c.Entries, Posts: posts, Authors: authors, Usual: usual})
	if cls != nil && len(comments) > 0 {
		labels, err := cls.Classify(ctx, c.Brand, comments)
		if err == nil && len(labels) == len(comments) {
			countLabels(&re, labels)
		}
	}
	res.Reactions = re
	Finish(&res)
	return res, nil
}

func countLabels(re *Reactions, labels []Label) {
	re.Classified = true
	qs := map[string]int{}
	display := map[string]string{}
	for _, l := range labels {
		switch l.Sentiment {
		case "pos":
			re.Positive++
		case "neg":
			re.Negative++
		default:
			re.Neutral++
		}
		if l.Buying {
			re.Buying++
		}
		if q := strings.TrimSpace(l.Question); q != "" {
			k := strings.ToLower(strings.Trim(q, " ?.!\"'"))
			if k == "" {
				continue
			}
			qs[k]++
			if _, ok := display[k]; !ok {
				display[k] = strings.Trim(q, " .!\"'")
			}
		}
	}
	for k, n := range qs {
		re.Questions = append(re.Questions, Count{Label: display[k], N: n})
	}
	sort.Slice(re.Questions, func(i, j int) bool {
		if re.Questions[i].N != re.Questions[j].N {
			return re.Questions[i].N > re.Questions[j].N
		}
		return re.Questions[i].Label < re.Questions[j].Label
	})
	if len(re.Questions) > 5 {
		re.Questions = re.Questions[:5]
	}
}

// GrokClassifier labels comments with Grok, in batches.
type GrokClassifier struct {
	Client *grok.Client
}

const classifyBatch = 60

func (g GrokClassifier) Classify(ctx context.Context, brand string, comments []string) ([]Label, error) {
	out := make([]Label, 0, len(comments))
	for start := 0; start < len(comments); start += classifyBatch {
		end := min(start+classifyBatch, len(comments))
		labels, err := g.batch(ctx, brand, comments[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, labels...)
	}
	return out, nil
}

func (g GrokClassifier) batch(ctx context.Context, brand string, comments []string) ([]Label, error) {
	var sb strings.Builder
	for i, c := range comments {
		c = strings.Join(strings.Fields(c), " ")
		if len(c) > 280 {
			c = c[:280]
		}
		fmt.Fprintf(&sb, "%d: %s\n", i, c)
	}
	about := "a product"
	if brand != "" {
		about = "the brand " + brand
	}
	sys := "You label social media comments about " + about + " that creators promoted. " +
		"For every comment return: s = \"pos\", \"neu\" or \"neg\" (the commenter's feeling about the product or post); " +
		"buy = true only if the commenter says they will try, bought, signed up, or asks where to get it; " +
		"q = if the comment asks a question about the product, its topic in 1 to 4 lowercase words (e.g. \"pricing\", \"stripe support\"), else \"\". " +
		"Use the same q wording for the same topic. Return JSON only: {\"labels\":[{\"i\":0,\"s\":\"pos\",\"buy\":false,\"q\":\"\"}, ...]} with one entry per comment, in order."
	text, _, err := g.Client.ChatJSON(ctx, []grok.Message{{Role: "system", Content: sys}, {Role: "user", Content: sb.String()}})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Labels []struct {
			I   int    `json:"i"`
			S   string `json:"s"`
			Buy bool   `json:"buy"`
			Q   string `json:"q"`
		} `json:"labels"`
	}
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil, fmt.Errorf("classify: %w", err)
	}
	labels := make([]Label, len(comments))
	seen := make([]bool, len(comments))
	for _, l := range parsed.Labels {
		if l.I < 0 || l.I >= len(comments) || seen[l.I] {
			continue
		}
		seen[l.I] = true
		s := l.S
		if s != "pos" && s != "neg" {
			s = "neu"
		}
		q := strings.TrimSpace(l.Q)
		if len(q) > 40 || strings.Count(q, " ") > 4 {
			q = ""
		}
		labels[l.I] = Label{Sentiment: s, Buying: l.Buy, Question: q}
	}
	for i := range seen {
		if !seen[i] {
			return nil, fmt.Errorf("classify: comment %d not labelled", i)
		}
	}
	return labels, nil
}
