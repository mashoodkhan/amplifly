// Package email sends the "your report is ready" email through Resend.
//
// The email is a short note with the headline and a link. The full report
// (with charts) lives on the web page, because email clients block SVG.
package email

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"strings"
	"time"
)

type Resend struct {
	APIKey string
	From   string
	HTTP   *http.Client
}

func NewResend(apiKey, from string) *Resend {
	return &Resend{APIKey: apiKey, From: from, HTTP: &http.Client{Timeout: 20 * time.Second}}
}

func (r *Resend) Send(ctx context.Context, to, subject, htmlBody string) error {
	body, _ := json.Marshal(map[string]any{"from": r.From, "to": []string{to}, "subject": subject, "html": htmlBody})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.resend.com/emails", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("resend: status %d: %s", resp.StatusCode, b)
	}
	return nil
}

// ReportReady builds the notification email.
func ReportReady(username, windowLabel, headline, link string) (subject, body string) {
	subject = "Your week on X: " + windowLabel
	body = fmt.Sprintf(`<div style="font-family:-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;max-width:520px;margin:0 auto;color:#0f1419">
<p style="color:#536471;font-size:13px;margin:0">YOUR WEEK ON X · %s</p>
<h2 style="margin:6px 0 14px">@%s, your report is ready</h2>
<p style="font-size:16px">%s</p>
<p><a href="%s" style="display:inline-block;background:#0f1419;color:#fff;padding:10px 18px;border-radius:999px;text-decoration:none;font-weight:600">Open your report</a></p>
<p style="color:#536471;font-size:12px">Top posts, what to stop doing, and ideas for next week are inside.</p>
</div>`, html.EscapeString(windowLabel), html.EscapeString(username), html.EscapeString(headline), html.EscapeString(link))
	return subject, body
}

// MidweekReady builds the Tuesday check email.
func MidweekReady(username, headline, link string) (subject, body string) {
	subject = "Tuesday check: your week so far on X"
	body = fmt.Sprintf(`<div style="font-family:-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;max-width:520px;margin:0 auto;color:#0f1419">
<p style="color:#536471;font-size:13px;margin:0">AMPLIFLY · TUESDAY CHECK</p>
<h2 style="margin:6px 0 14px">@%s, here's your week so far</h2>
<p style="font-size:16px">%s</p>
<p><a href="%s" style="display:inline-block;background:#0f1419;color:#fff;padding:10px 18px;border-radius:999px;text-decoration:none;font-weight:600">See your check</a></p>
<p style="color:#536471;font-size:12px">Your full report arrives Friday.</p>
</div>`, html.EscapeString(username), html.EscapeString(headline), html.EscapeString(link))
	return subject, body
}

// AlgoUpdate tells a customer X changed its algorithm.
func AlgoUpdate(date string, points []string, link string) (subject, body string) {
	subject = "X changed its algorithm (" + date + ")"
	var b strings.Builder
	for _, p := range points {
		b.WriteString(`<li style="margin-bottom:6px">` + html.EscapeString(p) + `</li>`)
	}
	body = fmt.Sprintf(`<div style="font-family:-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;max-width:520px;margin:0 auto;color:#0f1419">
<h2 style="margin:0 0 12px">X updated its algorithm on %s</h2>
<ul style="font-size:15px;padding-left:18px">%s</ul>
<p><a href="%s" style="display:inline-block;background:#0f1419;color:#fff;padding:10px 18px;border-radius:999px;text-decoration:none;font-weight:600">See what it means for you</a></p>
<p style="color:#536471;font-size:12px">From X's public ranking code. Your next report shows it too.</p>
</div>`, html.EscapeString(date), b.String(), html.EscapeString(link))
	return subject, body
}

// DraftReady tells a brand a creator sent their post draft for approval.
func DraftReady(handle, campaign, link string) (subject, body string) {
	subject = "@" + handle + " sent a draft for " + campaign
	body = fmt.Sprintf(`<div style="font-family:-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;max-width:520px;margin:0 auto;color:#0f1419">
<h2 style="margin:0 0 12px">@%s sent their post draft</h2>
<p style="font-size:15px">For your campaign <b>%s</b>. Approve it or ask for changes.</p>
<p><a href="%s" style="display:inline-block;background:#0f1419;color:#fff;padding:10px 18px;border-radius:999px;text-decoration:none;font-weight:600">Review the draft</a></p>
</div>`, html.EscapeString(handle), html.EscapeString(campaign), html.EscapeString(link))
	return subject, body
}
