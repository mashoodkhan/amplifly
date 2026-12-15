// Package brief writes a campaign brief and one post angle per creator with
// AI. It never invents facts about the product: it only rewords what the
// brand wrote, and angles come from each creator's bio.
package brief

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"amplifly/internal/grok"
)

// Input is what the brand told us.
type Input struct {
	Product, Link, Goal, Notes string
	Creators                   []Creator
}

// Creator is one creator to write an angle for.
type Creator struct{ Handle, Name, Bio string }

// Output is the written brief and angles keyed by lowercase handle.
type Output struct {
	Brief  string
	Angles map[string]string
}

// Writer produces briefs.
type Writer interface {
	Write(ctx context.Context, in Input) (Output, error)
}

// Grok writes with xAI.
type Grok struct{ C *grok.Client }

const maxCreators = 50


func (g Grok) Write(ctx context.Context, in Input) (Output, error) {
	if strings.TrimSpace(in.Product) == "" && strings.TrimSpace(in.Notes) == "" {
		return Output{}, errors.New("add what you're promoting first")
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Product: %s\nLink: %s\nGoal: %s\nBrand's notes: %s\n\nCreators:\n", clip(in.Product, 200), clip(in.Link, 200), clip(in.Goal, 200), clip(in.Notes, 2000))
	for i, c := range in.Creators {
		if i >= maxCreators {
			break
		}
		fmt.Fprintf(&sb, "- @%s (%s): %s\n", c.Handle, clip(c.Name, 60), clip(strings.Join(strings.Fields(c.Bio), " "), 200))
	}
	sys := "You help a brand brief creators for a paid campaign on X. " +
		"Write a short creator brief: 3 to 5 key messages, then do's and don'ts, as plain lines starting with '- ' under the headings 'Key messages', 'Do', 'Don't'. " +
		"Use ONLY facts the brand gave you. Never invent features, prices, numbers, discounts, customers or results; if something is missing, leave it out. " +
		"Always include: say it's a paid post (#ad or X's paid-partnership label); write in your own voice; use the tracking link. " +
		"Then for every creator, one post angle in one sentence: how THEY could present the product to their audience, based only on their bio. No hashtags, no emojis. " +
		`Return JSON only: {"brief":"...","angles":[{"handle":"name","angle":"..."}]}`
	text, _, err := g.C.ChatJSON(ctx, []grok.Message{{Role: "system", Content: sys}, {Role: "user", Content: sb.String()}})
	if err != nil {
		return Output{}, err
	}
	return parse(text, in)
}

func parse(text string, in Input) (Output, error) {
	var raw struct {
		Brief  string `json:"brief"`
		Angles []struct {
			Handle string `json:"handle"`
			Angle  string `json:"angle"`
		} `json:"angles"`
	}
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return Output{}, fmt.Errorf("brief: %w", err)
	}
	out := Output{Angles: map[string]string{}}
	// Drop brief lines with numbers the brand never wrote (made-up stats).
	given := in.Product + " " + in.Goal + " " + in.Notes + " " + in.Link
	var keep []string
	for _, line := range strings.Split(raw.Brief, "\n") {
		if invented(line, given) {
			continue
		}
		keep = append(keep, strings.TrimRight(line, " "))
	}
	out.Brief = clip(strings.TrimSpace(strings.Join(keep, "\n")), 3000)
	known := map[string]bool{}
	for _, c := range in.Creators {
		known[strings.ToLower(c.Handle)] = true
	}
	for _, a := range raw.Angles {
		h := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(a.Handle), "@"))
		if !known[h] || invented(a.Angle, given) {
			continue
		}
		out.Angles[h] = clip(strings.TrimSpace(a.Angle), 300)
	}
	if out.Brief == "" {
		return out, errors.New("brief: empty answer")
	}
	return out, nil
}

var numTokRE = regexp.MustCompile(`\d[\d,.]*%?`)

// invented reports whether s has a number that isn't in what the brand gave.
func invented(s, given string) bool {
	for _, n := range numTokRE.FindAllString(s, -1) {
		n = strings.TrimRight(n, ".,")
		if !strings.Contains(given, strings.TrimSuffix(n, "%")) {
			return true
		}
	}
	return false
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}
