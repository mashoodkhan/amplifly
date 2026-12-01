// Package numfmt formats numbers the same way everywhere, so the report and
// the validator agree on what "12.3k" or "4,210" means.
package numfmt

import (
	"math"
	"strconv"
	"strings"
)

// Int formats with thousands separators: 4210 -> "4,210".
func Int(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// Compact formats big numbers: 950 -> "950", 12345 -> "12.3k", 2500000 -> "2.5m".
func Compact(n int64) string {
	a := math.Abs(float64(n))
	sign := ""
	if n < 0 {
		sign = "-"
	}
	switch {
	case a >= 1e6:
		return sign + trim(strconv.FormatFloat(math.Round(a/1e5)/10, 'f', 1, 64)) + "m"
	case a >= 1e4:
		return sign + trim(strconv.FormatFloat(math.Round(a/100)/10, 'f', 1, 64)) + "k"
	default:
		return sign + Int(int64(a))
	}
}

func trim(s string) string {
	if strings.HasSuffix(s, ".0") {
		return s[:len(s)-2]
	}
	return s
}

// Pct formats a percentage that is already 0–100 with one decimal: 3.14 -> "3.1%".
func Pct(p float64) string {
	return trim(strconv.FormatFloat(math.Round(p*10)/10, 'f', 1, 64)) + "%"
}
