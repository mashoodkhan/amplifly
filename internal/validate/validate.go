// Package validate checks AI-written text against the computed facts.
//
// Rule: every number the AI writes must exist in the facts it was given
// (allowing for normal formatting like 12.3k, 4,210 or 3.1%). Multipliers
// like "2x" must equal the ratio of two facts. Text that fails is dropped or
// regenerated, so a report can never show a made-up number.
package validate

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Facts is the set of numbers the AI is allowed to use.
type Facts struct {
	values []float64 // from numeric fields
	inText []float64 // numbers that appear inside string fields (labels, post text)
	signed []float64 // numeric fields with sign, for direction checks
	// ratioGroups are sets of comparable numbers (e.g. avg impressions per
	// format). A multiplier like "3x" is only allowed if it is the ratio of
	// two numbers in the same group, so it can't match by coincidence.
	ratioGroups [][]float64
}

// AddRatioGroup registers numbers that may be compared as "Nx".
func (f *Facts) AddRatioGroup(vs ...float64) {
	if len(vs) >= 2 {
		f.ratioGroups = append(f.ratioGroups, vs)
	}
}

var reNum = regexp.MustCompile(`\d[\d,]*(?:\.\d+)?`)

// FromAny builds Facts by walking any JSON-serialisable value.
func FromAny(v any) (*Facts, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var root any
	if err := json.Unmarshal(b, &root); err != nil {
		return nil, err
	}
	f := &Facts{}
	f.walk(root)
	return f, nil
}

func (f *Facts) walk(v any) {
	switch t := v.(type) {
	case float64:
		f.values = append(f.values, math.Abs(t))
		f.signed = append(f.signed, t)
	case string:
		for _, m := range reNum.FindAllString(t, -1) {
			if n, err := strconv.ParseFloat(strings.ReplaceAll(m, ",", ""), 64); err == nil {
				f.inText = append(f.inText, n)
			}
		}
	case []any:
		for _, e := range t {
			f.walk(e)
		}
	case map[string]any:
		for _, e := range t {
			f.walk(e)
		}
	}
}

// AddValues adds extra allowed numbers (e.g. window dates).
func (f *Facts) AddValues(vs ...float64) {
	for _, v := range vs {
		f.values = append(f.values, math.Abs(v))
		f.signed = append(f.signed, v)
	}
}

func roundTo(x float64, decimals int) float64 {
	p := math.Pow(10, float64(decimals))
	return math.Round(x*p) / p
}

func eq(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// Problem describes one number that could not be verified.
type Problem struct {
	Token  string `json:"token"`
	Reason string `json:"reason"`
}

func (p Problem) String() string { return fmt.Sprintf("%q: %s", p.Token, p.Reason) }

type token struct {
	raw      string
	value    float64
	decimals int
	suffix   string // "", "k", "m", "%", "x"
	start    int
}

func tokenize(s string) []token {
	var out []token
	for _, loc := range reNum.FindAllStringIndex(s, -1) {
		// skip digits glued to letters, e.g. "k8s", "web3", "h1"
		if loc[0] > 0 {
			r, _ := utf8.DecodeLastRuneInString(s[:loc[0]])
			if unicode.IsLetter(r) {
				continue
			}
		}
		raw := s[loc[0]:loc[1]]
		raw = strings.TrimRight(raw, ",")
		clean := strings.ReplaceAll(raw, ",", "")
		v, err := strconv.ParseFloat(clean, 64)
		if err != nil {
			continue
		}
		dec := 0
		if i := strings.IndexByte(clean, '.'); i >= 0 {
			dec = len(clean) - i - 1
		}
		t := token{raw: raw, value: v, decimals: dec, start: loc[0]}
		rest := s[loc[0]+len(raw):]
		trim := strings.TrimLeft(rest, " ")
		next := func(n int) bool { // suffix not followed by a letter
			if len(trim) <= n {
				return true
			}
			r, _ := utf8.DecodeRuneInString(trim[n:])
			return !unicode.IsLetter(r)
		}
		switch {
		case strings.HasPrefix(trim, "%"):
			t.suffix = "%"
		case len(trim) > 0 && (trim[0] == 'k' || trim[0] == 'K') && next(1) && len(rest) > 0 && rest[0] != ' ':
			t.suffix = "k"
		case len(trim) > 0 && (trim[0] == 'm' || trim[0] == 'M') && next(1) && len(rest) > 0 && rest[0] != ' ':
			t.suffix = "m"
		case len(trim) > 0 && (trim[0] == 'x' || trim[0] == 'X' || strings.HasPrefix(trim, "×")) && next(1):
			t.suffix = "x"
		default:
			// a letter glued after the number ("3rd", "24h") is a unit or ordinal
			if len(rest) > 0 {
				r, _ := utf8.DecodeRuneInString(rest)
				if unicode.IsLetter(r) && !strings.HasPrefix(strings.ToLower(rest), "pm") && !strings.HasPrefix(strings.ToLower(rest), "am") {
					t.suffix = "unit:" + string(r)
				}
			}
		}
		out = append(out, t)
	}
	return out
}

func (f *Facts) matchPlain(v float64, dec int) bool {
	for _, x := range f.values {
		if eq(roundTo(x, dec), v) {
			return true
		}
	}
	for _, x := range f.inText {
		if eq(x, v) {
			return true
		}
	}
	return false
}

func (f *Facts) matchScaled(v float64, dec int, scale float64) bool {
	p := math.Pow(10, float64(dec))
	for _, x := range f.values {
		// round x/(scale/p) to avoid float error (12350/100 = 123.5 exactly)
		if x >= scale*0.95 && eq(math.Round(x/(scale/p))/p, v) {
			return true
		}
	}
	return false
}

func (f *Facts) matchRatio(v float64, dec int) bool {
	for _, g := range f.ratioGroups {
		for i := range g {
			for j := range g {
				if i == j || g[j] < 1e-9 {
					continue
				}
				if eq(roundTo(g[i]/g[j], dec), v) {
					return true
				}
			}
		}
	}
	return false
}

var (
	upWords   = []string{"up ", "rose", "grew", "increase", "jumped", "more than", "higher", "gained", "boost"}
	downWords = []string{"down ", "fell", "drop", "decrease", "declin", "lower", "less than", "lost"}
)

// direction returns +1/-1 if the 24 chars before i suggest a rise/fall.
func direction(s string, i int) int {
	lo := i - 24
	if lo < 0 {
		lo = 0
	}
	ctx := strings.ToLower(s[lo:i])
	for _, w := range downWords {
		if strings.Contains(ctx, w) {
			return -1
		}
	}
	for _, w := range upWords {
		if strings.Contains(ctx, w) {
			return 1
		}
	}
	return 0
}

func structural(s string, t token) bool {
	if t.value < 1 || t.value > 5 || t.decimals > 0 || t.suffix != "" {
		return false
	}
	before := strings.ToLower(s[:t.start])
	return strings.HasSuffix(before, "#") || strings.HasSuffix(before, "top ") ||
		strings.HasSuffix(before, "bottom ") || strings.HasSuffix(before, "idea ")
}

// Check returns every number in s that is not backed by the facts.
func (f *Facts) Check(s string) []Problem {
	var probs []Problem
	for _, t := range tokenize(s) {
		if structural(s, t) {
			continue
		}
		ok := false
		switch t.suffix {
		case "k":
			ok = f.matchScaled(t.value, t.decimals, 1e3)
		case "m":
			ok = f.matchScaled(t.value, t.decimals, 1e6)
		case "x":
			ok = f.matchRatio(t.value, t.decimals)
		case "%":
			ok = f.matchPlain(t.value, t.decimals)
			if ok {
				if d := direction(s, t.start); d != 0 {
					ok = f.matchSigned(float64(d) * t.value)
				}
			}
		default:
			ok = f.matchPlain(t.value, t.decimals)
		}
		if !ok {
			probs = append(probs, Problem{Token: t.raw + strings.TrimPrefix(t.suffix, "unit:"), Reason: "number not found in this week's data"})
		}
	}
	return probs
}

// matchSigned checks a signed percent change exists, e.g. -32 for "down 32%".
// Non-delta percentages (like engagement rate) are positive, so a direction
// word only passes when a fact with that sign exists.
func (f *Facts) matchSigned(v float64) bool {
	for _, x := range f.signed {
		if eq(roundTo(x, 0), roundTo(v, 0)) || eq(x, v) {
			return true
		}
	}
	// "up/higher" with a positive non-delta value is fine (e.g. "higher at 4.1%")
	if v > 0 {
		for _, x := range f.signed {
			if x > 0 && eq(roundTo(x, 1), roundTo(v, 1)) {
				return true
			}
		}
	}
	return false
}

// HasNumbers reports whether s contains any digit, for sections that must be qualitative.
func HasNumbers(s string) bool {
	return reNum.MatchString(s)
}
