package campaign

import (
	"bytes"
	_ "embed"
	"html/template"
	"regexp"
	"strings"

	"amplifly/internal/model"
	"amplifly/internal/numfmt"
)

//go:embed template.html
var pageHTML string

var funcs = template.FuncMap{
	"compact": numfmt.Compact,
	"int":     numfmt.Int,
	"pct":     numfmt.Pct,
	"money":   money,
	"plural":  plural,
	"vsUsual": VsUsualText,
	"ratio": func(a, b int) float64 {
		if b == 0 {
			return 0
		}
		return float64(a) / float64(b) * 100
	},
	// share clamps a percentage for CSS widths.
	"share": func(p float64) int {
		switch {
		case p <= 0:
			return 0
		case p < 2:
			return 2
		case p > 100:
			return 100
		}
		return int(p + .5)
	},
	"usualClass": func(r float64) string {
		switch {
		case r < 0.7:
			return "lo"
		case r >= 1.2:
			return "hi"
		}
		return ""
	},
	"verdict": func(v string) string {
		switch v {
		case VerdictBook:
			return "Book again"
		case VerdictSkip:
			return "Don't rebook"
		}
		return "Maybe"
	},
}

var page = template.Must(template.New("campaign").Funcs(funcs).Parse(pageHTML))

var (
	colorRE = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
	logoRE  = regexp.MustCompile(`^data:image/(png|jpeg);base64,[A-Za-z0-9+/]+={0,2}$`)
)

// SafeColor returns c if it is a #RRGGBB colour, else "".
func SafeColor(c string) string {
	if colorRE.MatchString(c) {
		return strings.ToUpper(c)
	}
	return ""
}

// SafeLogo returns a logo data URL that is safe to put in an <img src>.
func SafeLogo(l string) (template.URL, bool) {
	if logoRE.MatchString(l) {
		return template.URL(l), true // #nosec: only PNG/JPEG base64 data, checked above
	}
	return "", false
}

type view struct {
	C         *Campaign
	R         *Result
	Running   bool
	Failed    bool
	Brand     *model.Brand
	LogoURL   template.URL
	Accent    template.CSS
	BaseURL   string
	DateRange string
	ReadAt    string
	Creators  int
}

// Render returns the campaign report page. brand is nil for Amplifly branding.
func Render(c *Campaign, brand *model.Brand, baseURL string) ([]byte, error) {
	v := view{C: c, R: c.Result, BaseURL: baseURL, Accent: "#1D9BF0",
		Running: c.Status == StatusRunning, Failed: c.Status == StatusFailed}
	if brand != nil && strings.TrimSpace(brand.Name) != "" {
		v.Brand = brand
		if col := SafeColor(brand.Color); col != "" {
			v.Accent = template.CSS(col)
		}
		if u, ok := SafeLogo(brand.Logo); ok {
			v.LogoURL = u
		} else {
			b := *brand
			b.Logo = ""
			v.Brand = &b
		}
	}
	if r := c.Result; r != nil {
		if !r.Start.IsZero() {
			v.DateRange = r.Start.Format("Jan 2")
			if r.End.Format("Jan 2 2006") != r.Start.Format("Jan 2 2006") {
				v.DateRange += " – " + r.End.Format("Jan 2, 2006")
			} else {
				v.DateRange = r.Start.Format("Jan 2, 2006")
			}
		}
		seen := map[string]bool{}
		for _, row := range r.Rows {
			seen[row.AuthorID] = true
		}
		v.Creators = len(seen)
	}
	if !c.FinishedAt.IsZero() {
		v.ReadAt = c.FinishedAt.UTC().Format("Jan 2, 2006 15:04 UTC")
	}
	var buf bytes.Buffer
	if err := page.Execute(&buf, v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
