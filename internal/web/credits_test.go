package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"amplifly/internal/campaign"
	"amplifly/internal/credits"
	"amplifly/internal/model"
	"amplifly/internal/plans"
	"amplifly/internal/store"
)

func withPacks(s *Server) {
	s.Cfg.DodoPackFor = map[string]string{"credits10": "pdt_c10", "credits50": "pdt_c50", "credits200": "pdt_c200"}
	s.Cfg.DodoPacks = map[string]string{"pdt_c10": "credits10", "pdt_c50": "credits50", "pdt_c200": "credits200"}
}

func payEvent(paymentID, product string, sub string) map[string]any {
	data := map[string]any{"payload_type": "Payment", "payment_id": paymentID, "status": "succeeded",
		"metadata": map[string]any{"user_id": "42"}, "customer": map[string]any{"customer_id": "cus_9", "email": "b@example.com"},
		"product_cart": []map[string]any{{"product_id": product, "quantity": 1}}}
	if sub != "" {
		data["subscription_id"] = sub
	}
	return map[string]any{"business_id": "bus_1", "type": "payment.succeeded", "timestamp": time.Now().UTC().Format(time.RFC3339), "data": data}
}

func balance(t *testing.T, s *Server, id string) int {
	t.Helper()
	l, err := s.Store.(store.Credits).GetCredits(id)
	if err != nil {
		t.Fatal(err)
	}
	return l.Balance(time.Now())
}

func TestBuyCreditsCheckout(t *testing.T) {
	s, app, fd, done := setup(t)
	defer done()
	withPacks(s)
	resp := postForm(t, noRedirect(), app.URL+"/billing/credits", url.Values{"pack": {"credits50"}}, testSession(s, "42"))
	resp.Body.Close()
	if loc := resp.Header.Get("Location"); loc != "https://checkout.example/cks_1" {
		t.Fatalf("redirect %q", loc)
	}
	fd.mu.Lock()
	cart := fmt.Sprint(fd.body["product_cart"])
	meta := fd.body["metadata"].(map[string]any)
	fd.mu.Unlock()
	if !strings.Contains(cart, "pdt_c50") || meta["user_id"] != "42" || meta["pack"] != "credits50" {
		t.Fatalf("checkout body: %v %v", cart, meta)
	}
	resp = postForm(t, noRedirect(), app.URL+"/billing/credits", url.Values{"pack": {"credits7"}}, testSession(s, "42"))
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown pack: %d", resp.StatusCode)
	}
}

func TestPaymentWebhookAddsCreditsOnce(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	withPacks(s)
	if code := postWebhook(t, app, "msg_1", payEvent("pay_1", "pdt_c10", "")); code != 200 {
		t.Fatalf("webhook %d", code)
	}
	postWebhook(t, app, "msg_1b", payEvent("pay_1", "pdt_c10", "")) // Dodo retry
	if b := balance(t, s, "42"); b != 10 {
		t.Fatalf("balance %d, want 10", b)
	}
	// A subscription payment buys no credits.
	postWebhook(t, app, "msg_2", payEvent("pay_2", "pdt_c_m", "sub_1"))
	if b := balance(t, s, "42"); b != 10 {
		t.Fatalf("subscription payment changed balance: %d", b)
	}
	// Refund removes what's left.
	refund := map[string]any{"business_id": "bus_1", "type": "refund.succeeded", "timestamp": time.Now().UTC().Format(time.RFC3339),
		"data": map[string]any{"payload_type": "Refund", "refund_id": "ref_1", "payment_id": "pay_1", "status": "succeeded"}}
	if code := postWebhook(t, app, "msg_3", refund); code != 200 {
		t.Fatalf("refund webhook %d", code)
	}
	if b := balance(t, s, "42"); b != 0 {
		t.Fatalf("balance after refund %d", b)
	}
	if u, _, _ := s.Store.GetUser("42"); u.DodoCustomerID != "cus_9" {
		t.Fatalf("customer id not saved: %q", u.DodoCustomerID)
	}
}

func TestCampaignWithCredits(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	withPacks(s)
	cs := s.Store.(store.Campaigns)
	ran := make(chan string, 4)
	s.CampaignRun = fakeRun(cs, ran)
	sess := testSession(s, "42")

	// Free user with 3 credits: the page offers the form, and 2 posts cost 2 credits.
	postWebhook(t, app, "msg_1", payEvent("pay_1", "pdt_c10", ""))
	s.Store.(store.Credits).UpdateCredits("42", func(l *credits.Ledger) error { _, err := l.Spend(7, time.Now()); return err })
	if _, body := getPage(t, app.URL+"/app/campaigns", sess); !strings.Contains(body, "Make the report") || !strings.Contains(body, "3 credits left") {
		t.Fatal("free user with credits can't make a report")
	}
	resp := postForm(t, noRedirect(), app.URL+"/app/campaigns", url.Values{"name": {"A"}, "links": {twoLinks}}, sess)
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create: %d", resp.StatusCode)
	}
	<-ran
	if b := balance(t, s, "42"); b != 1 {
		t.Fatalf("balance %d, want 1", b)
	}
	if used := cs.CampaignPostsSince("42", monthStart(time.Now())); used != 0 {
		t.Fatalf("credit posts counted against the plan: %d", used)
	}
	// 2 more posts with 1 credit: refused, nothing spent.
	resp = postForm(t, noRedirect(), app.URL+"/app/campaigns", url.Values{"links": {twoLinks}}, sess)
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "Not enough posts left") || balance(t, s, "42") != 1 {
		t.Fatalf("over-spend allowed: %s", b)
	}

	// Pro: 5 plan posts first, then credits. 6 posts = 5 plan + 1 credit.
	u, _, _ := s.Store.GetUser("42")
	plans.All["test5"] = plans.Limits{Name: "Test5", WeeklyReports: true, CampaignPosts: 5}
	defer delete(plans.All, "test5")
	u.Plan = "test5"
	s.Store.UpsertUser(u)
	var six []string
	for i := 0; i < 6; i++ {
		six = append(six, fmt.Sprintf("https://x.com/z/status/%d", 1866000000000000200+i))
	}
	resp = postForm(t, noRedirect(), app.URL+"/app/campaigns", url.Values{"links": {strings.Join(six, "\n")}}, sess)
	resp.Body.Close()
	<-ran
	if b := balance(t, s, "42"); b != 0 {
		t.Fatalf("balance %d, want 0", b)
	}
	if used := cs.CampaignPostsSince("42", monthStart(time.Now())); used != 5 {
		t.Fatalf("plan posts used %d, want 5", used)
	}
}

func TestFailedOrStuckCampaignRefundsCredits(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	withPacks(s)
	cs := s.Store.(store.Campaigns)
	postWebhook(t, app, "msg_1", payEvent("pay_1", "pdt_c10", ""))
	var used map[string]int
	s.Store.(store.Credits).UpdateCredits("42", func(l *credits.Ledger) error {
		var err error
		used, err = l.Spend(2, time.Now())
		return err
	})
	c := &campaign.Campaign{ID: "cstuck", OwnerID: "42", Name: "x", Status: campaign.StatusRunning,
		CreatedAt: time.Now().Add(-time.Hour), CreditsUsed: used,
		Entries: []campaign.Entry{{PostID: "1"}, {PostID: "2"}}}
	cs.SaveCampaign(c)
	if balance(t, s, "42") != 8 {
		t.Fatal("setup")
	}
	resp := postForm(t, noRedirect(), app.URL+"/c/cstuck/delete", nil, testSession(s, "42"))
	resp.Body.Close()
	if b := balance(t, s, "42"); b != 10 {
		t.Fatalf("stuck report's credits not given back: %d", b)
	}
	// Refunding twice gives nothing more.
	store.RefundCampaign(s.Store, c, time.Now())
	if b := balance(t, s, "42"); b != 10 {
		t.Fatalf("double refund: %d", b)
	}
}

func TestPricingShowsPacks(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	withPacks(s)
	_, body := getPage(t, app.URL+"/")
	if !strings.Contains(body, "Pay as you go") || !strings.Contains(body, "$2.98 a credit") || !strings.Contains(body, "Sign in to buy") {
		t.Fatal("pricing page has no credit packs")
	}
}

func TestQueuedFirstReportNote(t *testing.T) {
	s, app, _, done := setup(t)
	defer done()
	s.queueSignupReport("42")
	u, _, _ := s.Store.GetUser("42")
	if !u.SignupPending || u.FreeReportNote != QueuedNote {
		t.Fatalf("not queued: %+v", u)
	}
	if _, body := getPage(t, app.URL+"/app", testSession(s, "42")); !strings.Contains(body, "short queue") {
		t.Fatal("dashboard doesn't say the first report is queued")
	}
}

func TestFreeReportOncePerXAccount(t *testing.T) {
	s, _, _, done := setup(t)
	defer done()
	acct := model.Account{ID: "777", Username: "again", CreatedAt: time.Now().AddDate(-2, 0, 0)}
	if note := s.freeReportBlocked(acct); note != "" {
		t.Fatalf("first time blocked: %s", note)
	}
	if err := s.Store.(store.FreeUsage).MarkFreeUsed(s.freeFingerprint(acct.ID)); err != nil {
		t.Fatal(err)
	}
	// Deleting the account doesn't reset it.
	s.Store.DeleteUser("777")
	if note := s.freeReportBlocked(acct); !strings.Contains(note, "already had its free report") {
		t.Fatalf("second free report allowed: %q", note)
	}
	if s.freeFingerprint("777") == "777" || len(s.freeFingerprint("777")) != 40 {
		t.Fatal("fingerprint should be one-way")
	}
}
