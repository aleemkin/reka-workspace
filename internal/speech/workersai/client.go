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

	pool "github.com/aleemkin/reka/internal/speech/workersai/accounts"
)

const DefaultBaseURL = "https://api.cloudflare.com/client/v4"

const RequestTimeout = 240 * time.Second

const maxResponseBytes = 4 << 20

type Client struct {
	accounts map[string]pool.Account
	baseURL  string
	http     *http.Client
}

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

type APIError struct {
	Status     int
	Category   string
	RetryAfter time.Duration
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Workers AI returned HTTP %d", e.Status)
}

type TransportError struct{ Sent bool }

func (e *TransportError) Error() string {
	if e.Sent {
		return "Workers AI request interrupted; upstream outcome unknown"
	}
	return "Workers AI request could not be sent"
}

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

func (c *Client) runModel(ctx context.Context, account, model string, payload, out any) error {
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
