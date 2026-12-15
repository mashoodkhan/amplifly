// Package finder builds a creator shortlist for a campaign: it searches X for
// people posting about the brand's niche, reads each candidate's recent posts,
// and ranks them by real reach, engagement, consistency and fit, with quality
// flags and a fair price range. All numbers come from public X metrics and are
// counted here in code; nothing is estimated by AI.
package finder

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	StatusRunning = "running"
	StatusDone    = "done"
	StatusFailed  = "failed"

	MaxKeywords     = 5
	pagesPerKeyword = 2  // ~20 posts a page
	MaxCandidates   = 30 // recent posts are read for this many
	ShortlistSize   = 20

	// Fair price per 1,000 median views, in USD. A starting assumption for
	// sponsored X posts in tech niches; campaigns will tune it later.
	CPMLow  = 6.0
	CPMHigh = 15.0
)

// Request is what the agency asks for.
type Request struct {
	Keywords     []string `json:"keywords"`
	MinFollowers int      `json:"min_followers"`
	MaxFollowers int      `json:"max_followers"`
	Lang         string   `json:"lang,omitempty"` // "en" or ""
	// Progress, if set, hears how the run is going (for a live progress page).
	Progress func(Progress) `json:"-"`
}

// Progress is where a run is: searching keywords, reading candidates, done.
type Progress struct {
	Stage       string `json:"stage"` // "search", "read", "rank"
	Done, Total int
	Seen, Found int // accounts found posting about it; creators that passed
}

func (r Request) report(p Progress) {
	if r.Progress != nil {
		r.Progress(p)
	}
}

// Shortlist is one finder run.
type Shortlist struct {
	ID        string    `json:"id"`
	OwnerID   string    `json:"owner_id"`
	Name      string    `json:"name"`
	Request   Request   `json:"request"`
	Status    string    `json:"status"`
	Error     string    `json:"error,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	DoneAt    time.Time `json:"done_at,omitempty"`
	Creators  []Creator `json:"creators,omitempty"`
	Seen      int       `json:"seen"`     // distinct accounts found in search
	CostUSD   float64   `json:"cost_usd"` // data cost, for our own accounting
	Credits   int       `json:"credits"`
}

// Creator is one ranked candidate.
type Creator struct {
	Handle          string   `json:"handle"`
	Name            string   `json:"name"`
	Avatar          string   `json:"avatar,omitempty"`
	Bio             string   `json:"bio,omitempty"`
	Followers       int64    `json:"followers"`
	Verified        bool     `json:"verified,omitempty"`
	NichePosts      int      `json:"niche_posts"`  // their posts that matched the search
	NicheViews      int64    `json:"niche_views"`  // views on those posts
	Posts           int      `json:"posts"`        // original posts in the sample
	MedianViews     int64    `json:"median_views"` // per original post
	EngRate         float64  `json:"eng_rate"`     // engagements / views, %
	ReachPct        float64  `json:"reach_pct"`    // median views / followers, %
	PerWeek         float64  `json:"per_week"`     // original posts a week
	Sponsored       int      `json:"sponsored"`    // posts that look like ads
	SponsoredMedian int64    `json:"sponsored_median,omitempty"`
	Score           int      `json:"score"` // 0-100
	PriceLow        int      `json:"price_low"`
	PriceHigh       int      `json:"price_high"`
	Flags           []string `json:"flags,omitempty"`
	BestPost        string   `json:"best_post,omitempty"` // url
	BestViews       int64    `json:"best_views,omitempty"`
}

// Post is one public post, as the data source returns it.
type Post struct {
	ID        string
	URL       string
	Text      string
	Created   time.Time
	Views     int64
	Likes     int64
	Reposts   int64
	Replies   int64
	Quotes    int64
	Bookmarks int64
	IsReply   bool
	IsRepost  bool
	IsPinned  bool
	Author    Author
}

// Author is the posting account.
type Author struct {
	Handle    string
	Name      string
	Avatar    string
	Bio       string
	Followers int64
	Following int64
	Verified  bool
	Created   time.Time
}

// Source is where posts come from (Monid in production, a fake in tests).
type Source interface {
	Search(ctx context.Context, query string, pages int) ([]Post, error)
	UserPosts(ctx context.Context, handle string) ([]Post, error)
}

// PostLookup fetches posts by ID, for checking creators' campaign posts.
type PostLookup interface {
	Tweets(ctx context.Context, ids []string) ([]Post, error)
}

// Run fills the shortlist. It never returns more than ShortlistSize creators.
func Run(ctx context.Context, src Source, req Request, now time.Time) ([]Creator, int, error) {
	if len(req.Keywords) == 0 {
		return nil, 0, errors.New("add at least one keyword")
	}
	type cand struct {
		a          Author
		nichePosts int
		nicheViews int64
		nicheLikes int64
	}
	byHandle := map[string]*cand{}
	var searchErr error
	for i, kw := range req.Keywords {
		req.report(Progress{Stage: "search", Done: i, Total: len(req.Keywords), Seen: len(byHandle)})
		q := Query(kw, req.Lang)
		posts, err := src.Search(ctx, q, pagesPerKeyword)
		if err != nil {
			searchErr = err
			if len(posts) == 0 {
				continue
			}
		}
		for _, p := range posts {
			h := strings.ToLower(p.Author.Handle)
			if h == "" || p.IsRepost {
				continue
			}
			c := byHandle[h]
			if c == nil {
				c = &cand{a: p.Author}
				byHandle[h] = c
			}
			c.nichePosts++
			c.nicheViews += p.Views
			c.nicheLikes += p.Likes
		}
	}
	if len(byHandle) == 0 {
		if searchErr != nil {
			return nil, 0, fmt.Errorf("search failed: %w", searchErr)
		}
		return nil, 0, errors.New("no posts found for those keywords; try broader ones")
	}
	seen := len(byHandle)
	var cands []*cand
	for _, c := range byHandle {
		if req.MinFollowers > 0 && c.a.Followers < int64(req.MinFollowers) {
			continue
		}
		if req.MaxFollowers > 0 && c.a.Followers > int64(req.MaxFollowers) {
			continue
		}
		cands = append(cands, c)
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].nichePosts != cands[j].nichePosts {
			return cands[i].nichePosts > cands[j].nichePosts
		}
		return cands[i].nicheLikes+cands[i].nicheViews > cands[j].nicheLikes+cands[j].nicheViews
	})
	if len(cands) > MaxCandidates {
		cands = cands[:MaxCandidates]
	}
	var out []Creator
	for i, c := range cands {
		req.report(Progress{Stage: "read", Done: i, Total: len(cands), Seen: seen, Found: len(out)})
		if ctx.Err() != nil {
			return nil, seen, ctx.Err()
		}
		posts, err := src.UserPosts(ctx, c.a.Handle)
		if err != nil || len(posts) == 0 {
			continue // skip one unreadable account, keep going
		}
		cr := Score(c.a, posts, now)
		cr.NicheViews = c.nicheViews
		// Fit: how many of their own recent posts are on the topic (the search
		// hit counts once), and whether their bio says it.
		topic := TopicPosts(posts, req.Keywords)
		if topic < c.nichePosts {
			topic = c.nichePosts
		}
		cr.NichePosts = topic
		bioFit := Matches(c.a.Bio, req.Keywords)
		if cr.Posts < MinPosts {
			continue // too little to judge
		}
		if cr.MedianViews < MinMedianViews {
			continue // too small to be worth a paid post
		}
		if topic < 2 && !bioFit {
			continue // one lucky post on the topic isn't a niche creator
		}
		if bioFit && cr.NichePosts < 3 {
			cr.NichePosts++ // bio counts as one signal of fit
		}
		cr.Score = scoreOf(cr)
		out = append(out, cr)
	}
	req.report(Progress{Stage: "rank", Done: 1, Total: 1, Seen: seen, Found: len(out)})
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > ShortlistSize {
		out = out[:ShortlistSize]
	}
	if len(out) == 0 {
		return nil, seen, errors.New("no creator in that follower range had enough recent posts to judge")
	}
	return out, seen, nil
}

// MinPosts is the fewest settled original posts we judge an account on;
// MinMedianViews drops accounts too small for a paid post.
const (
	MinPosts       = 5
	MinMedianViews = 500
	// SettleTime: posts younger than this are still collecting views, so
	// they'd drag the typical-views number down.
	SettleTime = 24 * time.Hour
)

var stopWords = map[string]bool{"the": true, "and": true, "for": true, "with": true, "tools": true, "tool": true, "app": true, "apps": true, "best": true, "new": true}

// Matches reports whether text is about one of the keywords: the whole
// phrase, or (for multi-word keywords) at least two of its main words.
func Matches(text string, keywords []string) bool {
	t := " " + strings.ToLower(nonWord.ReplaceAllString(text, " ")) + " "
	for _, kw := range keywords {
		k := strings.ToLower(strings.Trim(kw, `" `))
		words := strings.Fields(nonWord.ReplaceAllString(k, " "))
		if len(words) == 0 {
			continue
		}
		if strings.Contains(t, " "+strings.Join(words, " ")+" ") {
			return true
		}
		var main []string
		for _, w := range words {
			if !stopWords[w] && w != "or" {
				main = append(main, w)
			}
		}
		if len(main) < 2 {
			continue
		}
		hit := 0
		for _, w := range main {
			if strings.Contains(t, " "+w+" ") || strings.Contains(t, " "+w+"s ") {
				hit++
			}
		}
		if hit >= 2 {
			return true
		}
	}
	return false
}

var nonWord = regexp.MustCompile(`[^\p{L}\p{N}#]+`)

// TopicPosts counts original posts that match the keywords.
func TopicPosts(posts []Post, keywords []string) int {
	n := 0
	for _, p := range posts {
		if !p.IsReply && !p.IsRepost && Matches(p.Text, keywords) {
			n++
		}
	}
	return n
}

// Query builds an X advanced search for one keyword: popular original posts.
func Query(kw, lang string) string {
	kw = strings.TrimSpace(kw)
	if strings.Contains(kw, " ") && !strings.Contains(kw, `"`) && !strings.Contains(strings.ToUpper(kw), " OR ") {
		kw = `"` + kw + `"`
	}
	q := kw + " -filter:replies -filter:retweets min_faves:10"
	if lang != "" {
		q += " lang:" + lang
	}
	return q
}

var adWords = []string{"#ad", "#sponsored", "sponsored", "#partner", "paid partnership", "#promo", "in partnership with"}

func isAd(text string) bool {
	t := strings.ToLower(text)
	for _, w := range adWords {
		if strings.Contains(t, w) {
			return true
		}
	}
	return false
}

// Score measures one account from its recent posts (replies and reposts
// are left out: only original posts show what a sponsored post would get).
func Score(a Author, posts []Post, now time.Time) Creator {
	c := Creator{Handle: a.Handle, Name: a.Name, Avatar: a.Avatar, Bio: a.Bio, Followers: a.Followers, Verified: a.Verified}
	var views, adViews []int64
	var eng, viewSum int64
	var first, last time.Time
	recent := 0
	for _, p := range posts {
		if p.IsReply || p.IsRepost || p.IsPinned {
			continue // a pinned post can be months old and skew the numbers
		}
		if c.Name == "" && p.Author.Name != "" {
			c.Name, c.Avatar = p.Author.Name, p.Author.Avatar
		}
		if !p.Created.IsZero() && now.Sub(p.Created) < SettleTime {
			recent++ // still collecting views: counts for how often they post only
			if p.Created.After(last) {
				last = p.Created
			}
			continue
		}
		views = append(views, p.Views)
		viewSum += p.Views
		eng += p.Likes + p.Reposts + p.Replies + p.Quotes + p.Bookmarks
		if p.Views > c.BestViews {
			c.BestViews, c.BestPost = p.Views, p.URL
		}
		if isAd(p.Text) {
			c.Sponsored++
			adViews = append(adViews, p.Views)
		}
		if first.IsZero() || p.Created.Before(first) {
			first = p.Created
		}
		if p.Created.After(last) {
			last = p.Created
		}
	}
	c.Posts = len(views)
	if c.Posts == 0 {
		return c
	}
	c.MedianViews = median(views)
	if viewSum > 0 {
		c.EngRate = round1(float64(eng) / float64(viewSum) * 100)
	}
	if a.Followers > 0 {
		c.ReachPct = round1(float64(c.MedianViews) / float64(a.Followers) * 100)
	}
	span := now.Sub(first)
	if !last.IsZero() && span < 7*24*time.Hour {
		span = 7 * 24 * time.Hour
	}
	if span > 0 {
		c.PerWeek = round1(float64(c.Posts+recent) / (span.Hours() / (24 * 7)))
	}
	if len(adViews) > 0 {
		c.SponsoredMedian = median(adViews)
	}
	c.PriceLow = roundPrice(float64(c.MedianViews) / 1000 * CPMLow)
	c.PriceHigh = roundPrice(float64(c.MedianViews) / 1000 * CPMHigh)
	if c.PriceHigh <= c.PriceLow {
		c.PriceHigh = c.PriceLow + 5
	}
	c.Flags = flags(a, c, now)
	return c
}

func flags(a Author, c Creator, now time.Time) []string {
	var f []string
	if a.Followers >= 5000 && c.ReachPct < 1 {
		f = append(f, "Low reach for their size: posts reach under 1% of followers (bought or inactive followers?)")
	}
	if c.MedianViews >= 1000 && c.EngRate < 0.3 {
		f = append(f, "Very low engagement for their views")
	}
	if c.EngRate > 15 {
		f = append(f, "Unusually high engagement: check for engagement groups")
	}
	if !a.Created.IsZero() && now.Sub(a.Created) < 180*24*time.Hour {
		f = append(f, "Account is under 6 months old")
	}
	if a.Following > 0 && a.Followers > 0 && float64(a.Following) > float64(a.Followers)*1.5 && a.Followers > 2000 {
		f = append(f, "Follows far more accounts than follow them (follow-back growth)")
	}
	if c.Posts < 8 {
		f = append(f, "Few recent posts to judge from, so these numbers are rough")
	}
	if c.MedianViews > 0 && c.BestViews > c.MedianViews*20 {
		f = append(f, "One post went far bigger than the rest; don't price them on it")
	}
	if c.PerWeek < 1 {
		f = append(f, "Posts less than once a week")
	}
	if c.Sponsored > 0 && c.SponsoredMedian > 0 && c.MedianViews > 0 && float64(c.SponsoredMedian) < float64(c.MedianViews)*0.5 {
		f = append(f, "Their sponsored posts got under half their usual views")
	}
	return f
}

// scoreOf weighs reach, engagement, consistency and niche fit (0-100), minus
// quality flags.
func scoreOf(c Creator) int {
	reach := math.Min(1, math.Log10(float64(c.MedianViews)+1)/5) // 100k median views = full
	engage := math.Min(1, c.EngRate/4)                           // 4%+ = full
	steady := math.Min(1, c.PerWeek/5)                           // 5 posts a week = full
	fit := math.Min(1, float64(c.NichePosts)/3)                  // 3 matching posts = full
	s := 45*reach + 20*engage + 15*steady + 20*fit
	s -= 8 * float64(len(c.Flags))
	return int(math.Max(0, math.Min(100, math.Round(s))))
}

func median(v []int64) int64 {
	s := append([]int64(nil), v...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	n := len(s)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

// roundPrice rounds to a sensible quote: $5 steps under $100, $10 under $1k,
// $50 above.
func roundPrice(f float64) int {
	step := 5.0
	switch {
	case f >= 1000:
		step = 50
	case f >= 100:
		step = 10
	}
	p := int(math.Round(f/step) * step)
	if p < 5 {
		p = 5
	}
	return p
}

// ParseKeywords reads up to MaxKeywords comma- or line-separated keywords.
func ParseKeywords(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, k := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' }) {
		k = strings.TrimSpace(k)
		if len(k) < 2 || len(k) > 60 || seen[strings.ToLower(k)] {
			continue
		}
		seen[strings.ToLower(k)] = true
		out = append(out, k)
		if len(out) == MaxKeywords {
			break
		}
	}
	return out
}
