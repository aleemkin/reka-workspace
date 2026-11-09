// Package workersai calls Cloudflare Workers AI for language model and speech
// tasks. Every upstream attempt is admitted by Commerce, which chooses the
// account by neuron usage, and settled with the usage Cloudflare reports.
package workersai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	pool "github.com/aleemkin/reka/internal/platform/workersai"
)

// DefaultBaseURL is the Cloudflare API root.
const DefaultBaseURL = "https://api.cloudflare.com/client/v4"

// RequestTimeout allows Cloudflare's own timeout (about 235 s) to arrive as
// an explicit response before the HTTP client gives up.
const RequestTimeout = 240 * time.Second

const maxResponseBytes = 4 << 20

// Client sends authenticated requests to the configured accounts. It is safe
// for concurrent use and never logs request or response bodies.
type Client struct {
	accounts   map[string]pool.Account
	baseURL    string
	http       *http.Client
	noThinking map[string]bool
}

// NewClient returns a client for accounts that carry API tokens.
func NewClient(accounts []pool.Account, baseURL string) (*Client, error) {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	c := &Client{
		accounts: map[string]pool.Account{},
		baseURL:  strings.TrimRight(baseURL, "/"),
		http: &http.Client{
			Timeout:       RequestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	for _, a := range accounts {
		if a.APIToken == "" {
			return nil, fmt.Errorf("account %q has no Workers AI API token", a.Name)
		}
		c.accounts[a.Name] = a
	}
	if len(c.accounts) == 0 {
		return nil, errors.New("at least one Workers AI account is required")
	}
	return c, nil
}

// DisableThinking turns off extended reasoning for the given models. Reasoning
// models otherwise think by default and can exceed Workers AI's request time
// limit. Call it before the client is used.
func (c *Client) DisableThinking(models ...string) {
	c.noThinking = map[string]bool{}
	for _, model := range models {
		c.noThinking[model] = true
	}
}

// Accounts returns the number of configured accounts.
func (c *Client) Accounts() int { return len(c.accounts) }

// APIError is a non-200 Cloudflare response. It keeps only the status, numeric
// error codes and retry advice; provider messages can echo request content.
type APIError struct {
	Status     int
	Codes      []int
	Category   string
	RetryAfter time.Duration
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Workers AI returned HTTP %d", e.Status)
}

// TransportError means the request may or may not have run upstream.
type TransportError struct{ Sent bool }

func (e *TransportError) Error() string {
	if e.Sent {
		return "Workers AI request interrupted; upstream outcome unknown"
	}
	return "Workers AI request could not be sent"
}

// accountFailure reports whether an error is specific to the chosen account,
// so the call should move to another account, and for how long to avoid it.
func accountFailure(err error) (reason string, cooldown time.Duration, ok bool) {
	var api *APIError
	if errors.As(err, &api) {
		retry := max(api.RetryAfter, time.Minute)
		switch {
		case api.Status == http.StatusUnauthorized || api.Status == http.StatusForbidden:
			return "authentication", 10 * time.Minute, true
		case api.Category == "daily_quota":
			return "daily_quota", max(api.RetryAfter, time.Until(nextUTCDay(time.Now()))), true
		case api.Status == http.StatusTooManyRequests || api.Category == "rate_limit":
			return "rate_limit", retry, true
		case api.Category == "capacity":
			return "capacity", retry, true
		case api.Status >= 500:
			return "upstream_error", retry, true
		}
		return "", 0, false
	}
	var transport *TransportError
	if errors.As(err, &transport) && !transport.Sent {
		return "unreachable", time.Minute, true
	}
	return "", 0, false
}

func nextUTCDay(t time.Time) time.Time {
	return time.Unix((t.UTC().Unix()/86400+1)*86400, 0)
}

// post sends one JSON request to an account-scoped path and decodes the body.
func (c *Client) post(ctx context.Context, account, path string, payload, out any) error {
	a, ok := c.accounts[account]
	if !ok {
		return fmt.Errorf("unknown Workers AI account %q", account)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/accounts/"+a.AccountID+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.APIToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &TransportError{Sent: requestSent(err)}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(raw) > maxResponseBytes {
		return &TransportError{Sent: true}
	}
	if resp.StatusCode != http.StatusOK {
		return apiError(resp, raw)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return errors.New("invalid Workers AI response")
	}
	return nil
}

// requestSent is conservative: only failures that clearly happened before the
// request left (DNS, refused connection) count as not sent.
func requestSent(err error) bool {
	msg := err.Error()
	for _, before := range []string{"no such host", "connection refused", "network is unreachable", "dial tcp"} {
		if strings.Contains(msg, before) {
			return false
		}
	}
	return true
}

func apiError(resp *http.Response, raw []byte) *APIError {
	e := &APIError{Status: resp.StatusCode}
	if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds > 0 {
		e.RetryAfter = time.Duration(min(seconds, 86400)) * time.Second
	} else if at, err := http.ParseTime(resp.Header.Get("Retry-After")); err == nil {
		e.RetryAfter = max(time.Until(at), 0)
	}
	var envelope struct {
		Errors []struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if json.Unmarshal(raw, &envelope) == nil {
		for _, item := range envelope.Errors {
			e.Codes = append(e.Codes, item.Code)
			message := strings.ToLower(item.Message)
			switch {
			case item.Code == 3036 || strings.Contains(message, "daily free allocation") || strings.Contains(message, "daily quota"):
				e.Category = "daily_quota"
			case item.Code == 3040 || strings.Contains(message, "capacity") || strings.Contains(message, "overloaded"):
				e.Category = "capacity"
			case strings.Contains(message, "rate limit"):
				e.Category = "rate_limit"
			}
		}
	}
	return e
}

// ChatRequest is one JSON-mode chat completion.
type ChatRequest struct {
	Model       string
	System      string
	User        string
	Temperature float32
	MaxTokens   int
}

// ChatResult is the generated text and the usage Cloudflare reports.
type ChatResult struct {
	Model        string
	Content      string
	FinishReason string
	InputTokens  int
	OutputTokens int
	Neurons      float64
	UsageKnown   bool
}

// Chat runs an OpenAI-compatible chat completion in JSON mode.
func (c *Client) Chat(ctx context.Context, account string, r ChatRequest) (*ChatResult, error) {
	payload := map[string]any{
		"model":           r.Model,
		"messages":        []map[string]string{{"role": "system", "content": r.System}, {"role": "user", "content": r.User}},
		"temperature":     r.Temperature,
		"max_tokens":      r.MaxTokens,
		"stream":          false,
		"response_format": map[string]string{"type": "json_object"},
	}
	if c.noThinking[r.Model] {
		payload["chat_template_kwargs"] = map[string]bool{"enable_thinking": false}
	}
	var envelope struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage *struct {
			PromptTokens     *int     `json:"prompt_tokens"`
			CompletionTokens *int     `json:"completion_tokens"`
			Neurons          *float64 `json:"neurons"`
		} `json:"usage"`
	}
	if err := c.post(ctx, account, "/ai/v1/chat/completions", payload, &envelope); err != nil {
		return nil, err
	}
	if len(envelope.Choices) != 1 {
		return nil, errors.New("invalid Workers AI chat response")
	}
	result := &ChatResult{Model: envelope.Model, Content: envelope.Choices[0].Message.Content, FinishReason: envelope.Choices[0].FinishReason}
	if result.Model == "" {
		result.Model = r.Model
	}
	if u := envelope.Usage; u != nil && u.PromptTokens != nil && u.CompletionTokens != nil && u.Neurons != nil && *u.PromptTokens >= 0 && *u.CompletionTokens >= 0 && *u.Neurons >= 0 {
		result.UsageKnown = true
		result.InputTokens, result.OutputTokens, result.Neurons = *u.PromptTokens, *u.CompletionTokens, *u.Neurons
	}
	return result, nil
}

// Run calls a model through the generic /ai/run endpoint.
func (c *Client) Run(ctx context.Context, account, model string, payload, out any) error {
	var envelope struct {
		Success bool            `json:"success"`
		Result  json.RawMessage `json:"result"`
	}
	if err := c.post(ctx, account, "/ai/run/"+model, payload, &envelope); err != nil {
		return err
	}
	if !envelope.Success || json.Unmarshal(envelope.Result, out) != nil {
		return errors.New("invalid Workers AI response")
	}
	return nil
}
