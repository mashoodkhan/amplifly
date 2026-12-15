// Package monid calls data endpoints through Monid (api.monid.ai): one API
// key and wallet for many providers. Amplifly uses it for other people's
// public X data (creator search, profiles, recent posts), which is far
// cheaper than X's own API. Signed-in users' own analytics stay on the
// official X API.
package monid

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

const baseURL = "https://api.monid.ai"

// ErrNoBalance means the Monid wallet is empty or a spend control blocked
// the run. Top up at monid.ai.
var ErrNoBalance = errors.New("monid: run blocked (wallet empty or spend limit)")

// Client is safe for concurrent use.
type Client struct {
	Key  string
	HTTP *http.Client
	Base string // tests

	mu    sync.Mutex
	spent float64 // USD, estimated from each run's price
}

func New(key string) *Client {
	return &Client{Key: key, HTTP: &http.Client{Timeout: 90 * time.Second}}
}

// Spent is the estimated USD spent by this client since it was made.
func (c *Client) Spent() float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.spent
}

type runResp struct {
	RunID            string          `json:"runId"`
	Status           string          `json:"status"`
	Output           json.RawMessage `json:"output"`
	Reason           string          `json:"reason"`
	ProviderResponse struct {
		HTTPStatus int             `json:"httpStatus"`
		Error      json.RawMessage `json:"error"`
	} `json:"providerResponse"`
	Price struct {
		Amount struct {
			Value float64 `json:"value"`
		} `json:"amount"`
	} `json:"price"`
	Billing *struct {
		ActualCost float64 `json:"actualCost"`
	} `json:"billing"`
	Cost *struct {
		Value float64 `json:"value"`
	} `json:"cost"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Run calls provider+endpoint with the given body fields and decodes the
// output into out. maxCost caps one call in USD (0 = endpoint's price).
func (c *Client) Run(ctx context.Context, provider, endpoint string, input map[string]any, maxCost float64, out any) error {
	if c == nil || c.Key == "" {
		return errors.New("monid: no API key")
	}
	body := map[string]any{"provider": provider, "endpoint": endpoint, "input": input}
	if maxCost > 0 {
		body["maxCost"] = maxCost
	}
	var r runResp
	status, err := c.do(ctx, http.MethodPost, "/v1/run", body, &r)
	_, composite := input["queryParams"]
	if _, ok := input["pathParams"]; ok {
		composite = true
	}
	if err != nil && !composite && (status == http.StatusBadRequest || status == http.StatusUnprocessableEntity) {
		// Some Monid versions take the composite {body, queryParams, pathParams}.
		body["input"] = map[string]any{"body": input}
		r = runResp{}
		status, err = c.do(ctx, http.MethodPost, "/v1/run", body, &r)
	}
	if err != nil {
		return err
	}
	for status == http.StatusAccepted || r.Status == "READY" || r.Status == "RUNNING" || r.Status == "PENDING" {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
		id := r.RunID
		r = runResp{}
		if status, err = c.do(ctx, http.MethodGet, "/v1/runs/"+id, nil, &r); err != nil {
			return err
		}
	}
	c.mu.Lock()
	switch {
	case r.Cost != nil && r.Cost.Value > 0:
		c.spent += r.Cost.Value
	case r.Billing != nil && r.Billing.ActualCost > 0:
		c.spent += r.Billing.ActualCost
	default:
		c.spent += r.Price.Amount.Value
	}
	c.mu.Unlock()
	switch r.Status {
	case "COMPLETED":
	case "BLOCKED":
		return fmt.Errorf("%w: %s", ErrNoBalance, r.Reason)
	default:
		return fmt.Errorf("monid %s%s: run %s %s", provider, endpoint, r.Status, r.Message)
	}
	if hs := r.ProviderResponse.HTTPStatus; hs != 0 && (hs < 200 || hs > 299) {
		return fmt.Errorf("monid %s%s: provider status %d: %s", provider, endpoint, hs, truncate(string(r.ProviderResponse.Error), 200))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(r.Output, out); err != nil {
		return fmt.Errorf("monid %s%s: decode output: %w", provider, endpoint, err)
	}
	return nil
}

func (c *Client) do(ctx context.Context, method, path string, body any, out *runResp) (int, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	base := c.Base
	if base == "" {
		base = baseURL
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rd)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Content-Type", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	// The HTTP status mirrors the provider's for sync runs, so decode first.
	if err := json.Unmarshal(b, out); err != nil || (out.RunID == "" && out.Status == "") {
		if resp.StatusCode == http.StatusPaymentRequired {
			return resp.StatusCode, ErrNoBalance
		}
		return resp.StatusCode, fmt.Errorf("monid %s %s: status %d: %s", method, path, resp.StatusCode, truncate(string(b), 200))
	}
	return resp.StatusCode, nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
