package gemini

import (
	"errors"
	"google.golang.org/genai"
	"net/http"
	"strconv"
	"time"
)

type retryAdviceKey struct{}
type retryAdvice struct{ at time.Time }
type retryCaptureTransport struct{ base http.RoundTripper }

func (t retryCaptureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(req)
	if response != nil && response.StatusCode == http.StatusTooManyRequests {
		if advice, ok := req.Context().Value(retryAdviceKey{}).(*retryAdvice); ok {
			value := response.Header.Get("Retry-After")
			if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
				advice.at = time.Now().Add(time.Duration(seconds) * time.Second)
			} else if at, err := http.ParseTime(value); err == nil {
				advice.at = at
			}
		}
	}
	return response, err
}
func retryUntil(err error, advice *retryAdvice, now time.Time) time.Time {
	until := now.Add(rateLimitCooldown)
	if advice != nil && advice.at.After(until) {
		until = advice.at
	}
	var apiErr genai.APIError
	if errors.As(err, &apiErr) {
		for _, detail := range apiErr.Details {
			if value, ok := detail["retryDelay"].(string); ok {
				if delay, err := time.ParseDuration(value); err == nil && now.Add(delay).After(until) {
					until = now.Add(delay)
				}
			}
		}
	}
	return until
}
