package report

import (
	"fmt"
	"html"
	"html/template"
	"strings"

	"amplifly/internal/numfmt"
)

// Charts are rendered server-side as inline SVG from the computed stats.
// No JavaScript, so they work in the web page, the PDF and email previews,
// and they can only ever show the real numbers.

const (
	colAccent = "#1d9bf0"
	colMuted  = "#cfd9de"
	colText   = "#0f1419"
	colSub    = "#536471"
)

type bar struct {
	Label string
	Value int64
	Note  string // shown under the label, e.g. "3 posts"
	Dim   bool   // greyed out (not enough data)
	Empty bool   // no data at all: show a dash instead of 0
}

// VBars draws vertical bars with value labels on top.
func VBars(bars []bar, width, height int) template.HTML {
	if len(bars) == 0 {
		return ""
	}
	var max int64 = 1
	for _, b := range bars {
		if b.Value > max {
			max = b.Value
		}
	}
	padTop, padBottom := 22, 38
	plotH := height - padTop - padBottom
	slot := float64(width) / float64(len(bars))
	bw := slot * 0.56
	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg viewBox="0 0 %d %d" width="100%%" role="img" xmlns="http://www.w3.org/2000/svg" font-family="-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif">`, width, height)
	fmt.Fprintf(&sb, `<line x1="0" y1="%d" x2="%d" y2="%d" stroke="%s" stroke-width="1"/>`, padTop+plotH, width, padTop+plotH, colMuted)
	for i, b := range bars {
		h := float64(plotH) * float64(b.Value) / float64(max)
		if b.Value > 0 && h < 2 {
			h = 2
		}
		x := slot*float64(i) + (slot-bw)/2
		y := float64(padTop+plotH) - h
		fill := colAccent
		if b.Dim {
			fill = colMuted
		}
		fmt.Fprintf(&sb, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="4" fill="%s"/>`, x, y, bw, h, fill)
		val, vcol := numfmt.Compact(b.Value), colText
		if b.Empty {
			val, vcol = "–", colSub
		}
		fmt.Fprintf(&sb, `<text x="%.1f" y="%.1f" text-anchor="middle" font-size="12" font-weight="600" fill="%s">%s</text>`,
			x+bw/2, y-6, vcol, val)
		fmt.Fprintf(&sb, `<text x="%.1f" y="%d" text-anchor="middle" font-size="12" fill="%s">%s</text>`,
			x+bw/2, padTop+plotH+16, colText, html.EscapeString(b.Label))
		if b.Note != "" {
			fmt.Fprintf(&sb, `<text x="%.1f" y="%d" text-anchor="middle" font-size="11" fill="%s">%s</text>`,
				x+bw/2, padTop+plotH+31, colSub, html.EscapeString(b.Note))
		}
	}
	sb.WriteString(`</svg>`)
	return template.HTML(sb.String())
}

// HBars draws horizontal bars, good for format comparisons.
func HBars(bars []bar, width int) template.HTML {
	if len(bars) == 0 {
		return ""
	}
	var max int64 = 1
	for _, b := range bars {
		if b.Value > max {
			max = b.Value
		}
	}
	rowH, labelW, valueW := 34, 110, 70
	height := rowH*len(bars) + 6
	plotW := width - labelW - valueW
	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg viewBox="0 0 %d %d" width="100%%" role="img" xmlns="http://www.w3.org/2000/svg" font-family="-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif">`, width, height)
	for i, b := range bars {
		y := i*rowH + 6
		w := float64(plotW) * float64(b.Value) / float64(max)
		if b.Value > 0 && w < 3 {
			w = 3
		}
		fill := colAccent
		if b.Dim {
			fill = colMuted
		}
		fmt.Fprintf(&sb, `<text x="0" y="%d" font-size="13" fill="%s">%s</text>`, y+15, colText, html.EscapeString(b.Label))
		if b.Note != "" {
			fmt.Fprintf(&sb, `<text x="0" y="%d" font-size="10.5" fill="%s">%s</text>`, y+28, colSub, html.EscapeString(b.Note))
		}
		fmt.Fprintf(&sb, `<rect x="%d" y="%d" width="%.1f" height="18" rx="4" fill="%s"/>`, labelW, y+3, w, fill)
		fmt.Fprintf(&sb, `<text x="%.1f" y="%d" font-size="12" font-weight="600" fill="%s">%s</text>`,
			float64(labelW)+w+8, y+16, colText, numfmt.Compact(b.Value))
	}
	sb.WriteString(`</svg>`)
	return template.HTML(sb.String())
}

// Split draws a single 100% bar split into two parts (e.g. posts vs replies).
func Split(aLabel string, a int64, bLabel string, b int64, width int) template.HTML {
	total := a + b
	if total == 0 {
		return ""
	}
	wa := float64(width) * float64(a) / float64(total)
	pa := float64(a) / float64(total) * 100
	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg viewBox="0 0 %d 56" width="100%%" role="img" xmlns="http://www.w3.org/2000/svg" font-family="-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif">`, width)
	fmt.Fprintf(&sb, `<rect x="0" y="0" width="%d" height="22" rx="6" fill="%s"/>`, width, colMuted)
	fmt.Fprintf(&sb, `<rect x="0" y="0" width="%.1f" height="22" rx="6" fill="%s"/>`, wa, colAccent)
	fmt.Fprintf(&sb, `<text x="0" y="44" font-size="12" fill="%s"><tspan font-weight="600">%s</tspan> %s · %s</text>`,
		colText, html.EscapeString(aLabel), numfmt.Compact(a), numfmt.Pct(pa))
	fmt.Fprintf(&sb, `<text x="%d" y="44" font-size="12" text-anchor="end" fill="%s"><tspan font-weight="600">%s</tspan> %s · %s</text>`,
		width, colText, html.EscapeString(bLabel), numfmt.Compact(b), numfmt.Pct(100-pa))
	sb.WriteString(`</svg>`)
	return template.HTML(sb.String())
}
