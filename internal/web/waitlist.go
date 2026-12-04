package web

// Early-access list: brands (feature coming soon) and creators who arrive
// before sign-in is switched on. Stored as JSON lines in the data folder;
// `server waitlist` prints it. When email is set up, each signup is also
// forwarded to SUPPORT_EMAIL.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
)

const waitlistFile = "waitlist.jsonl"

type waitEntry struct {
	Kind    string    `json:"kind"` // brand | creator
	Email   string    `json:"email"`
	Company string    `json:"company,omitempty"`
	Note    string    `json:"note,omitempty"`
	At      time.Time `json:"at"`
}

type waitlist struct {
	mu   sync.Mutex
	byIP map[string][]time.Time
}

func (w *waitlist) allow(ip string, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.byIP == nil {
		w.byIP = map[string][]time.Time{}
	}
	w.byIP[ip] = recent(w.byIP[ip], now)
	if len(w.byIP[ip]) >= 5 {
		return false
	}
	w.byIP[ip] = append(w.byIP[ip], now)
	return true
}

func readWaitlist(dir string) ([]waitEntry, error) {
	f, err := os.Open(filepath.Join(dir, waitlistFile))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []waitEntry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e waitEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}

// add stores the entry unless that address already signed up for that kind.
func (w *waitlist) add(dir string, e waitEntry) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	all, err := readWaitlist(dir)
	if err != nil {
		return false, err
	}
	for _, x := range all {
		if x.Kind == e.Kind && strings.EqualFold(x.Email, e.Email) {
			return false, nil
		}
	}
	f, err := os.OpenFile(filepath.Join(dir, waitlistFile), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return false, err
	}
	defer f.Close()
	b, _ := json.Marshal(e)
	_, err = f.Write(append(b, '\n'))
	return err == nil, err
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ") // one line, no control characters
	if len(s) > n {
		s = s[:n]
	}
	return s
}

func (s *Server) joinWaitlist(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	kind := r.FormValue("kind")
	if kind != "brand" && kind != "creator" {
		kind = "creator"
	}
	addr := normalizeEmail(r.FormValue("email"))
	if addr == "" {
		s.message(w, r, http.StatusBadRequest, "Check that email", "That doesn't look like an email address. Go back and try again.")
		return
	}
	thanks := "You're on the list"
	body := "We'll email " + addr + " as soon as it's ready. No spam, just that one email."
	if kind == "brand" {
		body = "We'll email " + addr + " when brand campaign reports open, with early access before everyone else."
	}
	if r.FormValue("website") != "" || !s.waits.allow(clientIP(r), time.Now()) { // honeypot field or flooding
		s.message(w, r, http.StatusOK, thanks, body)
		return
	}
	e := waitEntry{Kind: kind, Email: addr, Company: clip(r.FormValue("company"), 100), Note: clip(r.FormValue("note"), 300), At: time.Now().UTC()}
	added, err := s.waits.add(s.Cfg.DataDir, e)
	if err != nil {
		s.Log.Error("waitlist", "err", err)
		http.Error(w, "could not save, please try again", http.StatusInternalServerError)
		return
	}
	if added && s.Mail != nil && s.Cfg.SupportEmail != "" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			msg := fmt.Sprintf("<p><b>%s</b> early access</p><p>Email: %s<br>Company: %s<br>Note: %s</p>",
				html.EscapeString(kind), html.EscapeString(e.Email), html.EscapeString(e.Company), html.EscapeString(e.Note))
			if err := s.Mail.Send(ctx, s.Cfg.SupportEmail, "New "+kind+" early-access signup", msg); err != nil {
				s.Log.Error("waitlist notify", "err", err)
			}
		}()
	}
	s.message(w, r, http.StatusOK, thanks, body)
}

// PrintWaitlist writes the early-access list as a table (for `server waitlist`).
func PrintWaitlist(dir string, out io.Writer) int {
	all, err := readWaitlist(dir)
	if err != nil {
		fmt.Fprintln(out, "error:", err)
		return 1
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "DATE\tKIND\tEMAIL\tCOMPANY\tNOTE")
	for _, e := range all {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", e.At.Format("2006-01-02"), e.Kind, e.Email, e.Company, e.Note)
	}
	tw.Flush()
	fmt.Fprintf(out, "\n%d signup(s)\n", len(all))
	return 0
}

// xReady reports whether X sign-in is configured.
func (s *Server) xReady() bool {
	id := strings.TrimSpace(s.Cfg.XClientID)
	return id != "" && id != "pending"
}

var soonTmpl = template.Must(template.New("soon").Parse(pageHead + authCSS + `<main class="w page"><div class="auth">
<h1>Opening soon</h1>
<p class="sub">Sign-ups open in the next few days. Leave your email and we'll tell you the moment your free report is ready to try.</p>
<div class="card">
<form method="post" action="/waitlist">
  <input type="hidden" name="kind" value="creator">
  <label for="email">Email</label>
  <input id="email" name="email" type="email" autocomplete="email" required maxlength="254" placeholder="you@example.com">
  <div style="position:absolute;left:-9999px" aria-hidden="true"><input name="website" tabindex="-1" autocomplete="off"></div>
  <button class="btn" type="submit">Tell me when it's open</button>
</form>
<p class="fine">One email when we open. Nothing else.</p>
</div></div></main>` + layoutBottom))

func (s *Server) comingSoon(w http.ResponseWriter, r *http.Request) {
	soonTmpl.Execute(w, s.data(r))
}
