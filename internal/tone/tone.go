// Package tone flags posts and replies that may come across as generic,
// AI-written or spammy.
//
// It never claims a post "is AI". AI-text detection is unreliable, so this
// only reports concrete, checkable patterns (phrases, repetition, link and
// hashtag density) with examples, and every count is exact.
package tone

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"amplifly/internal/model"
)

// Phrases that are heavily overused in AI-generated social copy.
var aiPhrases = []string{
	"delve", "game-changer", "game changer", "in today's fast-paced", "in today’s fast-paced",
	"ever-evolving", "unlock the power", "unleash", "elevate your", "seamlessly",
	"let that sink in", "here's the thing", "here’s the thing", "it's not just", "it’s not just",
	"a testament to", "navigate the complexities", "rich tapestry", "in the realm of",
	"revolutionize", "supercharge", "level up your", "the future is here", "buckle up",
	"embark on", "harness the power", "dive deep", "deep dive into",
}

// Short generic replies that add nothing specific.
var genericReplies = []string{
	"great point", "so true", "well said", "couldn't agree more", "couldn’t agree more",
	"this is gold", "love this", "facts", "100%", "absolutely", "spot on", "this is huge",
	"great insights", "thanks for sharing", "amazing", "nailed it", "big if true", "agreed",
	"this 👆", "real", "underrated", "great thread", "insightful",
}

var (
	reURL     = regexp.MustCompile(`https?://\S+`)
	reMention = regexp.MustCompile(`@\w+`)
	reHashtag = regexp.MustCompile(`#\w+`)
	reNonWord = regexp.MustCompile(`[^\p{L}\p{N}\s]+`)
	reSpace   = regexp.MustCompile(`\s+`)
)

type Flag struct {
	PostID string `json:"post_id"`
	Kind   string `json:"kind"` // post | reply
	Text   string `json:"text"`
	Reason string `json:"reason"`
}

type Result struct {
	// Score is 0–100: share of checked posts with no flags. Higher is better.
	Score           int    `json:"score"`
	Checked         int    `json:"checked"`
	Flagged         int    `json:"flagged"`
	AIPhrasePosts   int    `json:"ai_phrase_posts"`
	GenericReplies  int    `json:"generic_replies"`
	RepeatedReplies int    `json:"repeated_replies"` // replies in near-duplicate clusters
	HashtagHeavy    int    `json:"hashtag_heavy"`
	LinkInReplies   int    `json:"link_in_replies"`
	EmDashHeavy     int    `json:"em_dash_heavy"`
	Examples        []Flag `json:"examples"` // up to 6, most important first
}

func normalize(s string) string {
	s = strings.ToLower(s)
	s = reURL.ReplaceAllString(s, " ")
	s = reMention.ReplaceAllString(s, " ")
	s = reNonWord.ReplaceAllString(s, " ")
	return strings.TrimSpace(reSpace.ReplaceAllString(s, " "))
}

// stripLeadingMentions removes the "@a @b" prefix X adds to replies.
func stripLeadingMentions(s string) string {
	f := strings.Fields(s)
	i := 0
	for i < len(f) && strings.HasPrefix(f[i], "@") {
		i++
	}
	return strings.Join(f[i:], " ")
}

func shingles(s string) map[string]bool {
	w := strings.Fields(s)
	out := map[string]bool{}
	if len(w) < 3 {
		if len(w) > 0 {
			out[strings.Join(w, " ")] = true
		}
		return out
	}
	for i := 0; i+3 <= len(w); i++ {
		out[strings.Join(w[i:i+3], " ")] = true
	}
	return out
}

func jaccard(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if b[k] {
			inter++
		}
	}
	return float64(inter) / float64(len(a)+len(b)-inter)
}

func isGeneric(body string) bool {
	n := normalize(body)
	raw := strings.ToLower(strings.TrimSpace(body))
	if len(strings.Fields(n)) > 6 {
		return false
	}
	for _, g := range genericReplies {
		gn := normalize(g)
		if gn == "" { // emoji/symbol-only phrases
			if strings.Contains(raw, g) {
				return true
			}
			continue
		}
		if n == gn || strings.HasPrefix(n, gn+" ") || strings.HasSuffix(n, " "+gn) {
			return true
		}
	}
	// emoji/punctuation-only replies
	letters := 0
	for _, r := range body {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			letters++
		}
	}
	return letters == 0 && strings.TrimSpace(body) != ""
}

// Analyze checks the user's own posts and replies (thread parts included as posts).
func Analyze(posts []model.Post) Result {
	var r Result
	flagged := map[string]bool{}
	var examples []Flag
	add := func(p model.Post, reason string) {
		kind := "post"
		if p.Kind == model.KindReply {
			kind = "reply"
		}
		flagged[p.ID] = true
		examples = append(examples, Flag{PostID: p.ID, Kind: kind, Text: p.Text, Reason: reason})
	}

	type rep struct {
		p  model.Post
		sh map[string]bool
	}
	var reps []rep

	for _, p := range posts {
		r.Checked++
		body := p.Text
		if p.Kind == model.KindReply {
			body = stripLeadingMentions(body)
		}
		low := strings.ToLower(body)

		for _, ph := range aiPhrases {
			if strings.Contains(low, ph) {
				r.AIPhrasePosts++
				add(p, `Uses "`+ph+`", a phrase common in AI-written posts`)
				break
			}
		}
		if words := len(strings.Fields(body)); words > 0 {
			dashes := strings.Count(body, "—")
			if dashes >= 2 && float64(dashes)/math.Max(1, float64(words)/40) >= 2 {
				r.EmDashHeavy++
				add(p, "Several em-dashes (—), a pattern people often read as AI-written")
			}
		}
		if len(reHashtag.FindAllString(body, -1)) >= 4 {
			r.HashtagHeavy++
			add(p, "4+ hashtags, which tends to read as spammy on X")
		}
		if p.Kind == model.KindReply {
			if isGeneric(body) {
				r.GenericReplies++
				add(p, "Generic reply with no specific detail or opinion")
			}
			if reURL.MatchString(body) {
				r.LinkInReplies++
				add(p, "Link inside a reply, which can look promotional")
			}
			if n := normalize(body); len(strings.Fields(n)) >= 4 {
				reps = append(reps, rep{p: p, sh: shingles(n)})
			}
		}
	}

	// Near-duplicate replies: same structure reused across many replies.
	inCluster := map[string]bool{}
	for i := range reps {
		for j := i + 1; j < len(reps); j++ {
			if jaccard(reps[i].sh, reps[j].sh) >= 0.6 {
				inCluster[reps[i].p.ID] = true
				inCluster[reps[j].p.ID] = true
			}
		}
	}
	r.RepeatedReplies = len(inCluster)
	for _, rp := range reps {
		if inCluster[rp.p.ID] {
			add(rp.p, "Very similar wording to other replies you posted this week")
		}
	}

	r.Flagged = len(flagged)
	if r.Checked > 0 {
		r.Score = int(math.Round(float64(r.Checked-r.Flagged) / float64(r.Checked) * 100))
	} else {
		r.Score = 100
	}

	// Keep one example per post, prioritising repetition and AI phrases.
	prio := func(reason string) int {
		switch {
		case strings.HasPrefix(reason, "Very similar"):
			return 0
		case strings.HasPrefix(reason, "Uses"):
			return 1
		case strings.HasPrefix(reason, "Generic"):
			return 2
		}
		return 3
	}
	sort.SliceStable(examples, func(i, j int) bool { return prio(examples[i].Reason) < prio(examples[j].Reason) })
	seen := map[string]bool{}
	for _, e := range examples {
		if seen[e.PostID] {
			continue
		}
		seen[e.PostID] = true
		r.Examples = append(r.Examples, e)
		if len(r.Examples) == 6 {
			break
		}
	}
	return r
}
