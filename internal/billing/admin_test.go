package billing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAdminCalls(t *testing.T) {
	var created map[string]any
	var hookBodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/products":
			if r.URL.Query().Get("recurring") != "true" {
				t.Errorf("recurring filter missing: %s", r.URL.RawQuery)
			}
			fmt.Fprint(w, `{"items":[{"product_id":"pdt_1","name":"A","price":1200,"is_recurring":true,"metadata":{"amplifly_key":"creator:month"},
				"price_detail":{"type":"recurring_price","price":1200,"payment_frequency_interval":"Month"}}]}`)
		case r.Method == "POST" && r.URL.Path == "/products":
			json.NewDecoder(r.Body).Decode(&created)
			fmt.Fprint(w, `{"product_id":"pdt_new"}`)
		case r.Method == "GET" && r.URL.Path == "/webhooks":
			fmt.Fprint(w, `{"data":[{"id":"whk_1","url":"https://amplifly.app/webhooks/dodo"}],"done":true}`)
		case r.Method == "POST" && r.URL.Path == "/webhooks":
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			hookBodies = append(hookBodies, b)
			if _, ok := b["filter_types"]; ok {
				w.WriteHeader(422) // pretend an event name is unknown
				return
			}
			fmt.Fprint(w, `{"id":"whk_2","url":"x"}`)
		case r.URL.Path == "/webhooks/whk_2/secret":
			fmt.Fprint(w, `{"secret":"whsec_abc"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New("k", "test_mode")
	c.BaseURL = srv.URL
	ctx := context.Background()

	ps, err := c.ListRecurringProducts(ctx)
	if err != nil || len(ps) != 1 || ps[0].Cents() != 1200 || ps[0].Interval() != "Month" || ps[0].MetaString("amplifly_key") != "creator:month" {
		t.Fatalf("list: %+v %v", ps, err)
	}
	id, err := c.CreateSubscriptionProduct(ctx, NewSubscription{Name: "N", Cents: 4900, Interval: "Year", Metadata: map[string]string{"amplifly_key": "agency:year"}})
	if err != nil || id != "pdt_new" {
		t.Fatal(id, err)
	}
	price := created["price"].(map[string]any)
	if price["type"] != "recurring_price" || price["price"].(float64) != 4900 || price["currency"] != "USD" ||
		price["payment_frequency_interval"] != "Year" || price["tax_inclusive"] != true || price["purchasing_power_parity"] != false || price["subscription_period_count"].(float64) != 20 || created["tax_category"] != "saas" {
		t.Fatalf("create body: %v", created)
	}
	hs, err := c.ListWebhooks(ctx)
	if err != nil || len(hs) != 1 || hs[0].ID != "whk_1" {
		t.Fatalf("webhooks: %+v %v", hs, err)
	}
	wid, err := c.CreateWebhook(ctx, "https://amplifly.app/webhooks/dodo")
	if err != nil || wid != "whk_2" || len(hookBodies) != 2 {
		t.Fatalf("create webhook with fallback: %s %v %d", wid, err, len(hookBodies))
	}
	sec, err := c.WebhookSecret(ctx, wid)
	if err != nil || sec != "whsec_abc" {
		t.Fatal(sec, err)
	}
}
