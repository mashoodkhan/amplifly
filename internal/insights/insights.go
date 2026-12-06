// Package insights turns computed stats into written advice.
//
// Grok writes the advice; every number it uses is checked by the validator.
// If Grok is not configured, fails, or keeps inventing numbers, a rule-based
// writer produces the advice instead, so a report always goes out.
package insights

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"amplifly/internal/grok"
	"amplifly/internal/numfmt"
	"amplifly/internal/stats"
	"amplifly/internal/tone"
	"amplifly/internal/validate"
)

type Idea struct {
	Post   string `json:"post,omitempty"` // the full ready-to-post text
	Hook   string `json:"hook"`
	Format string `json:"format"`
	Why    string `json:"why"`
	// BasedOn is the id of the winning post whose pattern this idea reuses.
	BasedOn string `json:"based_on,omitempty"`
	// Topic is the (usually adjacent) subject, e.g. "AI agents for infra".
	Topic string `json:"topic,omitempty"`
}

// TopicStat is how one topic did. The AI only names each post's topic; the
// counting and averages are done here in code.
type TopicStat struct {
	Name           string `json:"name"`
	Count          int    `json:"count"`
	AvgImpressions int64  `json:"avg_impressions"`
	Enough         bool   `json:"enough_data"`
}

type Insights struct {
	Headline     string            `json:"headline"`
	TopWhy       map[string]string `json:"top_why"`
	BottomWhy    map[string]string `json:"bottom_why"`
	Do           []string          `json:"do"`
	Dont         []string          `json:"dont"`
	Ideas        []Idea            `json:"ideas"`
	ReplyInsight string            `json:"reply_insight"`
	NicheTrends  []string          `json:"niche_trends,omitempty"`
	Niche        string            `json:"niche,omitempty"`  // main subject, from the AI
	Topics       []TopicStat       `json:"topics,omitempty"` // best first
	Source       string            `json:"source"`           // "grok" or "rules"
	Dropped      int               `json:"dropped"`          // AI lines removed by the validator
	Usage        grok.Usage        `json:"usage"`
}

// Facts is exactly what the AI sees.
type Facts struct {
	Window string      `json:"window"`
	Niche  string      `json:"niche,omitempty"`
	Stats  stats.Stats `json:"stats"`
	Tone   tone.Result `json:"tone"`
	// Posts is how many ready-to-post posts to write (the plan's Ideas).
	Posts int `json:"-"`
}

// MaxPostLen is the longest ready-to-post post we keep (X's limit is 280).
const MaxPostLen = 280

const systemPrompt = `You review a creator's week on X (Twitter) and give specific, honest advice.

HARD RULES
- Use ONLY numbers that appear in FACTS. Never estimate, round differently, or invent numbers, percentages, multipliers or dates.
- If you compare two numbers, quote both exactly as given. Prefer words over new math.
- Only explain patterns the data supports. If a group has "enough_data": false, say it is too early to tell.
- Never state how the X algorithm works as fact. Talk about what this creator's own data shows.
- The "tone" section lists exact pattern counts. Do not say any post "is AI-generated"; say it "may read as generic or AI-written".
- Be specific to their posts. No generic social media tips.
- Write casually and directly, like a smart friend. Short sentences. No hype words.
- If stats.coverage is set, the plan only read part of the week (see coverage). Don't call the totals "this week's" totals and don't compare them with last week; say they cover the posts and replies that were read.

TOPICS AND READY-TO-POST POSTS
- "niche" is what this account mostly posts about, 1-3 words.
- Label EVERY post in stats.posts with a topic of 2-4 words. Reuse the same label for posts on the same subject; use at most 6 different labels. No numbers in labels.
- Each idea is a COMPLETE post they can publish as is, in "post": their voice, their casing and style, at most 270 characters, no hashtags unless they use them, no links. The first line must hook.
- Never invent facts, results, numbers, money or personal stories in a post. Where a real number or detail is needed, write a placeholder in square brackets, e.g. "[your number]".
- Never name or describe a specific product, tool, company, launch, study or piece of news unless it appears in their own posts in stats.posts. Write "[tool name]", "[company]" or "[what launched]" instead. Never claim something new launched or changed.
- Never claim the creator did, built, tried or measured something unless their own posts say so. Use "[what you built]", "[your result]" or ask it as a question instead.
- Prefer posts that are true without any fill-in: an opinion, a question to the audience, a lesson stated plainly, a how-to from their own expertise. At least half the posts must need no placeholder at all.
- Never make a technical claim you are not sure is correct. If unsure, make it a question.
- Each idea reuses the winning pattern of one of their good posts (its structure, format and angle: e.g. an analogy, a list thread, a hot take, a meme), named in "based_on" by post id from stats.posts.
- Ideas should stretch into ADJACENT topics their audience also cares about, not repeat the same niche. DevOps -> AI agents for infra, cloud costs, developer careers, platform engineering. Marketing -> AI marketing, brand case studies, creator economy. At most 1 idea on exactly the niche itself. Each idea's "topic" names its subject in 2-4 words.

Return ONLY a JSON object:
{
  "headline": "one sentence summary of the week",
  "niche": "1-3 words",
  "topics": [{"id": "<post id from stats.posts>", "topic": "2-4 words"}],
  "top": [{"id": "<post id from top_posts>", "why": "why it worked, 1-2 sentences"}],
  "bottom": [{"id": "<post id from bottom_posts>", "why": "why it underperformed, 1-2 sentences"}],
  "do": ["3 specific things to do more of"],
  "dont": ["3 specific things to stop or change"],
  "ideas": [{"post": "the full post, ready to publish", "format": "text|image|video|thread|poll", "topic": "2-4 words", "based_on": "<post id from stats.posts>", "why": "which pattern it borrows and why it should work, 1 sentence"}],
  "reply_insight": "1-2 sentences on what their replies did for them"
}
Give exactly POSTS_N ideas.`

type grokOut struct {
	Headline string `json:"headline"`
	Top      []struct {
		ID  string `json:"id"`
		Why string `json:"why"`
	} `json:"top"`
	Bottom []struct {
		ID  string `json:"id"`
		Why string `json:"why"`
	} `json:"bottom"`
	Do           []string `json:"do"`
	Dont         []string `json:"dont"`
	Ideas        []Idea   `json:"ideas"`
	ReplyInsight string   `json:"reply_insight"`
	Niche        string   `json:"niche"`
	Topics       []struct {
		ID    string `json:"id"`
		Topic string `json:"topic"`
	} `json:"topics"`
}

// Writer produces insights with Grok when available, otherwise with rules.
type Writer struct {
	Grok       *grok.Client // nil = rules only
	MaxRetries int
	Log        *slog.Logger
}

// Write produces validated insights for the given facts.
func (w *Writer) Write(ctx context.Context, f Facts) (Insights, error) {
	checker, err := validate.FromAny(f)
	if err != nil {
		return Insights{}, err
	}
	addDateValues(checker, f.Window)
	addRatioGroups(checker, f.Stats)

	if w.Grok != nil {
		in, err := w.writeGrok(ctx, f, checker)
		if err == nil {
			return in, nil
		}
		if w.Log != nil {
			w.Log.Warn("grok insights failed, using rules", "err", err)
		}
	}
	in := Rules(f)
	// Rules only use facts, but check anyway so a bug can never ship a bad number.
	if n := clean(&in, checker, f); n > 0 {
		return in, fmt.Errorf("rules produced %d unverifiable lines (bug)", n)
	}
	return in, nil
}

// addRatioGroups lists the comparisons a "Nx" claim may be based on.
func addRatioGroups(c *validate.Facts, s stats.Stats) {
	var g []float64
	for _, x := range s.Formats {
		g = append(g, float64(x.AvgImpressions))
	}
	c.AddRatioGroup(g...)
	g = nil
	for _, x := range s.Kinds {
		g = append(g, float64(x.AvgImpressions))
	}
	c.AddRatioGroup(g...)
	g = nil
	for _, x := range s.Hours {
		if x.Count > 0 {
			g = append(g, float64(x.AvgImpressions))
		}
	}
	c.AddRatioGroup(g...)
	g = []float64{float64(s.Summary.AvgOriginalImpressions)}
	for _, p := range append(append([]stats.PostStat{}, s.Top...), s.Bottom...) {
		g = append(g, float64(p.Impressions))
	}
	c.AddRatioGroup(g...)
	c.AddRatioGroup(float64(s.Summary.OriginalImpressions), float64(s.Summary.ReplyImpressions))
	if s.Prev != nil {
		c.AddRatioGroup(float64(s.Prev.Impressions), float64(s.Summary.Impressions))
	}
}

func addDateValues(c *validate.Facts, label string) {
	// allow the day numbers shown in the window label ("Nov 20 – Nov 26")
	for _, tok := range strings.Fields(label) {
		var n int
		if _, err := fmt.Sscanf(tok, "%d", &n); err == nil {
			c.AddValues(float64(n))
		}
	}
}

func (w *Writer) writeGrok(ctx context.Context, f Facts, checker *validate.Facts) (Insights, error) {
	factsJSON, err := json.Marshal(f)
	if err != nil {
		return Insights{}, err
	}
	msgs := []grok.Message{
		{Role: "system", Content: promptFor(f.Posts)},
		{Role: "user", Content: "FACTS:\n" + string(factsJSON)},
	}
	var best *Insights
	var usage grok.Usage
	for attempt := 0; attempt <= w.MaxRetries; attempt++ {
		raw, u, err := w.Grok.ChatJSON(ctx, msgs)
		usage.PromptTokens += u.PromptTokens
		usage.CompletionTokens += u.CompletionTokens
		if err != nil {
			return Insights{}, err
		}
		var out grokOut
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			msgs = append(msgs, grok.Message{Role: "assistant", Content: raw},
				grok.Message{Role: "user", Content: "That was not valid JSON. Return only the JSON object."})
			continue
		}
		in := fromGrok(out, f)
		problems := collectProblems(in, checker)
		dropped := clean(&in, checker, f)
		in.Dropped = dropped
		in.Source = "grok"
		if best == nil || dropped < best.Dropped {
			c := in
			best = &c
		}
		if dropped == 0 {
			break
		}
		// Tell Grok exactly which numbers were wrong and try again.
		msgs = append(msgs, grok.Message{Role: "assistant", Content: raw},
			grok.Message{Role: "user", Content: "These numbers are not in FACTS and must not be used: " +
				strings.Join(problems, "; ") + ". Rewrite the full JSON using only numbers from FACTS."})
	}
	if best == nil {
		return Insights{}, fmt.Errorf("grok returned no usable output")
	}
	if best.Headline == "" || len(best.Do) == 0 {
		return Insights{}, fmt.Errorf("grok output failed validation (%d lines dropped)", best.Dropped)
	}
	best.Usage = usage
	return *best, nil
}

func fromGrok(o grokOut, f Facts) Insights {
	in := Insights{Headline: o.Headline, Do: o.Do, Dont: o.Dont, Ideas: o.Ideas,
		ReplyInsight: o.ReplyInsight, TopWhy: map[string]string{}, BottomWhy: map[string]string{}}
	valid := map[string]bool{}
	for _, p := range f.Stats.Top {
		valid["t"+p.ID] = true
	}
	for _, p := range f.Stats.Bottom {
		valid["b"+p.ID] = true
	}
	for _, t := range o.Top {
		if valid["t"+t.ID] {
			in.TopWhy[t.ID] = t.Why
		}
	}
	for _, b := range o.Bottom {
		if valid["b"+b.ID] {
			in.BottomWhy[b.ID] = b.Why
		}
	}
	var posts []Idea
	for _, i := range in.Ideas {
		i.Post = strings.TrimSpace(i.Post)
		if i.Post == "" {
			i.Post = strings.TrimSpace(i.Hook)
		}
		if i.Post == "" || len([]rune(i.Post)) > MaxPostLen {
			continue
		}
		i.Hook = firstLine(i.Post)
		posts = append(posts, i)
	}
	in.Ideas = posts
	if len(in.Ideas) > max(f.Posts, 0) {
		in.Ideas = in.Ideas[:max(f.Posts, 0)]
	}
	known := map[string]bool{}
	for _, p := range f.Stats.Posts {
		known[p.ID] = true
	}
	for i := range in.Ideas {
		if !known[in.Ideas[i].BasedOn] {
			in.Ideas[i].BasedOn = ""
		}
		in.Ideas[i].Topic = cleanLabel(in.Ideas[i].Topic)
	}
	in.Niche = cleanLabel(o.Niche)
	labels := map[string]string{}
	for _, t := range o.Topics {
		if l := cleanLabel(t.Topic); l != "" && known[t.ID] {
			labels[t.ID] = l
		}
	}
	in.Topics = TopicStats(labels, f.Stats.Posts)
	return in
}

// cleanLabel keeps a short label: trimmed, at most 4 words and 40 characters,
// and nothing with digits (a label must never carry a number).
func cleanLabel(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || validate.HasNumbers(s) {
		return ""
	}
	if w := strings.Fields(s); len(w) > 4 {
		s = strings.Join(w[:4], " ")
	}
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	return s
}

// TopicStats groups posts by the topic labels (post id -> label) and counts
// them in code. Topics with fewer than stats.MinSample posts are kept but
// marked, best average first. Labels match case-insensitively.
func TopicStats(labels map[string]string, posts []stats.PostLite) []TopicStat {
	type acc struct {
		name string
		n    int
		sum  int64
	}
	m := map[string]*acc{}
	var order []string
	for _, p := range posts {
		l, ok := labels[p.ID]
		if !ok {
			continue
		}
		k := strings.ToLower(l)
		if m[k] == nil {
			m[k] = &acc{name: l}
			order = append(order, k)
		}
		m[k].n++
		m[k].sum += p.Impressions
	}
	var out []TopicStat
	for _, k := range order {
		a := m[k]
		out = append(out, TopicStat{Name: a.name, Count: a.n, AvgImpressions: (a.sum + int64(a.n)/2) / int64(a.n), Enough: a.n >= stats.MinSample})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].AvgImpressions > out[j].AvgImpressions })
	if len(out) > 6 {
		out = out[:6]
	}
	return out
}

func collectProblems(in Insights, c *validate.Facts) []string {
	var out []string
	for _, s := range allClaims(in) {
		for _, p := range c.Check(s) {
			out = append(out, p.String())
		}
	}
	return out
}

func allClaims(in Insights) []string {
	s := []string{in.Headline, in.ReplyInsight}
	for _, v := range in.TopWhy {
		s = append(s, v)
	}
	for _, v := range in.BottomWhy {
		s = append(s, v)
	}
	s = append(s, in.Do...)
	s = append(s, in.Dont...)
	for _, i := range in.Ideas {
		s = append(s, i.Why) // hooks are creative copy, not claims, so not checked
	}
	return s
}

// clean removes every line with an unverifiable number. Returns lines removed.
func clean(in *Insights, c *validate.Facts, f Facts) int {
	dropped := 0
	ok := func(s string) bool {
		if len(c.Check(s)) > 0 {
			dropped++
			return false
		}
		return true
	}
	if in.Headline != "" && !ok(in.Headline) {
		in.Headline = ""
	}
	if in.ReplyInsight != "" && !ok(in.ReplyInsight) {
		in.ReplyInsight = ""
	}
	for k, v := range in.TopWhy {
		if !ok(v) {
			delete(in.TopWhy, k)
		}
	}
	for k, v := range in.BottomWhy {
		if !ok(v) {
			delete(in.BottomWhy, k)
		}
	}
	in.Do = filter(in.Do, ok)
	in.Dont = filter(in.Dont, ok)
	var ideas []Idea
	for _, i := range in.Ideas {
		if ok(i.Why) {
			ideas = append(ideas, i)
		}
	}
	in.Ideas = ideas
	// Niche trends are qualitative: any number there is dropped.
	var trends []string
	for _, t := range in.NicheTrends {
		if validate.HasNumbers(t) {
			dropped++
			continue
		}
		trends = append(trends, t)
	}
	in.NicheTrends = trends
	return dropped
}

func filter(xs []string, keep func(string) bool) []string {
	var out []string
	for _, x := range xs {
		if strings.TrimSpace(x) != "" && keep(x) {
			out = append(out, x)
		}
	}
	return out
}

// ---------- rule-based writer (no AI) ----------

var formatName = map[string]string{
	"text": "text-only", "image": "image", "video": "video", "link": "link", "poll": "poll",
	"post": "single", "thread": "thread", "quote": "quote", "reply": "reply",
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func stripMentions(s string) string {
	f := strings.Fields(s)
	i := 0
	for i < len(f) && strings.HasPrefix(f[i], "@") {
		i++
	}
	return strings.Join(f[i:], " ")
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n])) + "…"
}

// Rules writes insights purely from the facts. Every number comes from
// stats and is formatted with numfmt, so it always passes validation.
func Rules(f Facts) Insights {
	s := f.Stats
	sum := s.Summary
	in := Insights{Source: "rules", TopWhy: map[string]string{}, BottomWhy: map[string]string{}}

	in.Headline = fmt.Sprintf("You got %s impressions from %d posts and %d replies this week.",
		numfmt.Compact(sum.Impressions), sum.Originals, sum.Replies)
	if s.Coverage != "" {
		in.Headline = fmt.Sprintf("You got %s impressions from the %d posts and %d replies we read.",
			numfmt.Compact(sum.Impressions), sum.Originals, sum.Replies)
	}
	for _, d := range s.Deltas {
		if s.Coverage != "" {
			break // a partial week can't be compared with last week
		}
		if d.Metric == "impressions" && d.Pct != nil && *d.Pct != 0 {
			dir := "up"
			v := *d.Pct
			if v < 0 {
				dir, v = "down", -v
			}
			in.Headline = fmt.Sprintf("You got %s impressions this week, %s %s%% on last week.",
				numfmt.Compact(sum.Impressions), dir, numfmt.Int(int64(v)))
		}
	}

	for _, p := range s.Top {
		label := formatName[p.Format] + " post"
		if p.Kind == "thread" {
			label = "thread"
		}
		why := fmt.Sprintf("This %s reached %s people", label, numfmt.Int(p.Impressions))
		if p.ERPct > sum.OriginalERPct {
			why += fmt.Sprintf(" with a %s engagement rate, above your weekly %s.", numfmt.Pct(p.ERPct), numfmt.Pct(sum.OriginalERPct))
		} else {
			why += fmt.Sprintf(", well above your average of %s per post.", numfmt.Int(sum.AvgOriginalImpressions))
		}
		if p.Bookmarks > 0 && p.Bookmarks >= p.Likes/5 {
			why += fmt.Sprintf(" %s bookmarks means people saved it to come back to.", numfmt.Int(p.Bookmarks))
		}
		in.TopWhy[p.ID] = why
	}
	for _, p := range s.Bottom {
		in.BottomWhy[p.ID] = fmt.Sprintf("Got %s impressions against your average of %s. Posted %s; compare the hook with your top posts.",
			numfmt.Int(p.Impressions), numfmt.Int(sum.AvgOriginalImpressions), p.Posted)
	}

	// Formats: only compare groups with enough data.
	var enough []stats.Group
	for _, g := range s.Formats {
		if g.Enough {
			enough = append(enough, g)
		}
	}
	if len(enough) >= 2 {
		best, worst := enough[0], enough[len(enough)-1]
		in.Do = append(in.Do, fmt.Sprintf("Post more %s posts: they averaged %s impressions vs %s for %s posts.",
			formatName[best.Name], numfmt.Int(best.AvgImpressions), numfmt.Int(worst.AvgImpressions), formatName[worst.Name]))
		in.Dont = append(in.Dont, fmt.Sprintf("Rethink your %s posts. They were your weakest format with enough data: %d of them averaged %s impressions.",
			formatName[worst.Name], worst.Count, numfmt.Int(worst.AvgImpressions)))
	}
	if b := s.BestHours; b != nil {
		in.Do = append(in.Do, fmt.Sprintf("Schedule your best ideas for %s. Your %d posts in that slot averaged %s impressions.",
			b.Label, b.Count, numfmt.Int(b.AvgImpressions)))
	}
	if len(s.ReplyTargets) > 0 && s.ReplyTargets[0].ProfileClicks > 0 {
		t := s.ReplyTargets[0]
		in.Do = append(in.Do, fmt.Sprintf("Keep replying to @%s. Your %d replies there brought %s profile clicks.",
			t.Username, t.Replies, numfmt.Int(t.ProfileClicks)))
	}
	if f.Tone.GenericReplies > 0 {
		in.Dont = append(in.Dont, fmt.Sprintf("Skip generic replies. %d of your replies were short and generic; add one specific detail or opinion instead.",
			f.Tone.GenericReplies))
	}
	if f.Tone.RepeatedReplies > 0 {
		in.Dont = append(in.Dont, fmt.Sprintf("Stop reusing the same reply wording. %d replies looked near-identical, which can read as automated.",
			f.Tone.RepeatedReplies))
	}
	if f.Tone.AIPhrasePosts > 0 {
		in.Dont = append(in.Dont, fmt.Sprintf("Drop the stock phrases. %d %s used wording that often reads as AI-written.",
			f.Tone.AIPhrasePosts, plural(f.Tone.AIPhrasePosts, "post", "posts")))
	}
	// Replies that take effort but bring nobody to your profile.
	var dead *stats.ReplyTarget
	for i := range s.ReplyTargets {
		t := s.ReplyTargets[i]
		if t.ProfileClicks == 0 && t.Replies >= 5 && (dead == nil || t.Replies > dead.Replies) {
			dead = &t
		}
	}
	if dead != nil {
		in.Dont = append(in.Dont, fmt.Sprintf("Spend less time replying to @%s. Your %d replies there brought 0 profile clicks.",
			dead.Username, dead.Replies))
	}
	if len(in.Do) == 0 {
		in.Do = append(in.Do, "Post a few more original posts next week so the report can compare formats and times.")
	}

	if sum.Replies > 0 {
		in.ReplyInsight = fmt.Sprintf("Replies brought %s impressions (%s of your total) and %s profile clicks.",
			numfmt.Int(sum.ReplyImpressions), numfmt.Pct(sum.ReplyImpressionSharePct), numfmt.Int(sum.ReplyProfileClicks))
	}

	if len(s.Top) > 0 {
		t := s.Top[0]
		in.Ideas = append(in.Ideas,
			Idea{Hook: "Part two of: " + short(t.Text, 70), Format: t.Format, BasedOn: t.ID, Why: "Follow up on your best post while people still remember it."},
			Idea{Hook: "The question I got most about \"" + short(t.Text, 40) + "\"", Format: "text", BasedOn: t.ID, Why: "Turns the replies on your top post into new content."},
		)
	}
	if len(s.TopReplies) > 0 {
		in.Ideas = append(in.Ideas, Idea{Hook: short(stripMentions(s.TopReplies[0].Text), 90), Format: "text",
			Why: "Your best reply worked as a take, so post it as its own post."})
	}
	for i := range in.Ideas {
		in.Ideas[i].Post = in.Ideas[i].Hook
	}
	if len(in.Ideas) > max(f.Posts, 0) {
		in.Ideas = in.Ideas[:max(f.Posts, 0)]
	}
	return in
}

// Niche runs the shared niche scan for a niche. Call once per niche per week and cache.
func Niche(ctx context.Context, g *grok.Client, niche string, handles []string) ([]string, error) {
	prompt := `Look at what posts are getting strong engagement on X this past week from accounts in this niche: ` + niche + `.
List 5 short, specific patterns (topics, formats, hook styles) that are working right now.
Do NOT include any numbers, counts, percentages or dates. One pattern per line, no bullets.`
	text, err := g.SearchX(ctx, prompt, handles)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(strings.TrimLeft(l, "-•*0123456789.) "))
		if l != "" && !validate.HasNumbers(l) {
			out = append(out, l)
		}
		if len(out) == 5 {
			break
		}
	}
	return out, nil
}

// promptFor fills in how many posts to write; with none, the AI skips ideas.
func promptFor(n int) string {
	if n <= 0 {
		return strings.Replace(systemPrompt, "Give exactly POSTS_N ideas.", `Return "ideas": [] (no posts on this plan).`, 1)
	}
	return strings.Replace(systemPrompt, "POSTS_N", fmt.Sprint(n), 1) + algoRules
}

// algoRules is how X's public ranking code scores posts, so ready posts are
// written for it. Kept free of numbers so the number check stays strict.
const algoRules = `

WRITE THE POSTS FOR HOW X RANKS (from X's public ranking code)
- Replies and quotes count far more than likes: end some posts with a real question people want to answer.
- Posts people share by DM or copy-link travel far: make some posts worth sending to a friend.
- Time spent reading counts, and X favours posts read to the end: strong first line, no filler.
- "Not interested", mutes and reports hurt a lot: no bait, no mass-tagging, nothing off-topic.
- A bare link earns little: put the value in the post itself, never only a link.
- Posts only live about two days in For You, so every post must stand on its own.`

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > 100 {
		s = string(r[:100]) + "…"
	}
	return s
}
