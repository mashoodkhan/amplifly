// Package grok is a minimal client for the xAI API (OpenAI-compatible).
package grok

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const DefaultBaseURL = "https://api.x.ai/v1"

type Client struct {
	APIKey  string
	Model   string
	BaseURL string
	HTTP    *http.Client
}

func New(apiKey, model string) *Client {
	return &Client{APIKey: apiKey, Model: model, BaseURL: DefaultBaseURL,
		HTTP: &http.Client{Timeout: 120 * time.Second}}
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Usage is returned so each report can record its AI cost.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

func (c *Client) post(ctx context.Context, path string, body any, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+path, bytes.NewReader(b))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = err
			time.Sleep(time.Duration(attempt+1) * 2 * time.Second)
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return json.Unmarshal(data, out)
		}
		lastErr = fmt.Errorf("xai %s: status %d: %s", path, resp.StatusCode, data)
		if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode < 500 {
			return lastErr
		}
		time.Sleep(time.Duration(attempt+1) * 3 * time.Second)
	}
	return lastErr
}

// ChatJSON sends messages and asks for a JSON object back.
func (c *Client) ChatJSON(ctx context.Context, msgs []Message) (string, Usage, error) {
	body := map[string]any{
		"model":           c.Model,
		"messages":        msgs,
		"temperature":     0.4,
		"max_tokens":      2000, // caps output cost per call
		"response_format": map[string]string{"type": "json_object"},
	}
	var r struct {
		Choices []struct {
			Message Message `json:"message"`
		} `json:"choices"`
		Usage Usage `json:"usage"`
	}
	if err := c.post(ctx, "/chat/completions", body, &r); err != nil {
		return "", Usage{}, err
	}
	if len(r.Choices) == 0 {
		return "", r.Usage, fmt.Errorf("xai: empty response")
	}
	return r.Choices[0].Message.Content, r.Usage, nil
}

// SearchX asks Grok a question with its server-side X Search tool enabled.
//
// NOTE: verify the request shape against docs.x.ai before launch. X Search
// is billed per call or per post fetched (xAI changed this in 2026), so this
// is only used for the shared, cached niche scan, never per user.
func (c *Client) SearchX(ctx context.Context, prompt string, handles []string) (string, error) {
	tool := map[string]any{"type": "x_search"}
	if len(handles) > 0 {
		tool["allowed_x_handles"] = handles
	}
	body := map[string]any{
		"model": c.Model,
		"input": []Message{{Role: "user", Content: prompt}},
		"tools": []any{tool},
	}
	var r struct {
		OutputText string `json:"output_text"`
		Output     []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
	}
	if err := c.post(ctx, "/responses", body, &r); err != nil {
		return "", err
	}
	if r.OutputText != "" {
		return r.OutputText, nil
	}
	var sb strings.Builder
	for _, o := range r.Output {
		for _, c := range o.Content {
			if c.Type == "output_text" {
				sb.WriteString(c.Text)
			}
		}
	}
	if sb.Len() == 0 {
		return "", fmt.Errorf("xai: no text in responses output")
	}
	return sb.String(), nil
}
