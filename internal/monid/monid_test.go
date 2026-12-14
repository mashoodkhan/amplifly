package monid

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRunSyncAsyncAndBlocked(t *testing.T) {
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("auth header %q", r.Header.Get("Authorization"))
		}
		switch {
		case r.Method == http.MethodPost:
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			switch b["endpoint"] {
			case "/sync":
				w.Write([]byte(`{"runId":"1","status":"COMPLETED","output":{"data":{"n":3}},"providerResponse":{"httpStatus":200},"price":{"amount":{"value":0.0003}}}`))
			case "/async":
				w.WriteHeader(http.StatusAccepted)
				w.Write([]byte(`{"runId":"2","status":"READY","price":{"amount":{"value":0.001}}}`))
			case "/blocked":
				w.Write([]byte(`{"runId":"3","status":"BLOCKED","reason":"insufficient balance"}`))
			}
		case r.URL.Path == "/v1/runs/2":
			polls++
			if polls < 2 {
				w.Write([]byte(`{"runId":"2","status":"RUNNING"}`))
				return
			}
			w.Write([]byte(`{"runId":"2","status":"COMPLETED","output":{"data":{"n":7}},"providerResponse":{"httpStatus":200},"price":{"amount":{"value":0.001}}}`))
		}
	}))
	defer srv.Close()
	c := New("k")
	c.Base = srv.URL
	var out struct{ Data struct{ N int } }
	if err := c.Run(context.Background(), "p", "/sync", nil, 0, &out); err != nil || out.Data.N != 3 {
		t.Fatalf("sync: %v %+v", err, out)
	}
	if err := c.Run(context.Background(), "p", "/async", nil, 0, &out); err != nil || out.Data.N != 7 {
		t.Fatalf("async: %v %+v", err, out)
	}
	if err := c.Run(context.Background(), "p", "/blocked", nil, 0, nil); !errors.Is(err, ErrNoBalance) {
		t.Fatalf("blocked: %v", err)
	}
	if s := c.Spent(); s < 0.0012 || s > 0.0014 {
		t.Fatalf("spent %v", s)
	}
}
