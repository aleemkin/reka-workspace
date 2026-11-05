package provider

import (
	"context"
	"errors"
	"net"
	"strings"
	"syscall"

	"github.com/aleemkin/reka-contracts/invocation"
	"google.golang.org/genai"
)

// IsTransientError inspects an error returned by an external LLM SDK or network call
// and determines whether retrying the request with exponential backoff is appropriate.
//
// Beginner's Guide:
// Network hiccups (connection resets), rate limits (HTTP 429), and upstream server errors
// (HTTP 500, 503) are temporary "transient" issues that often resolve in seconds.
// In contrast, client errors like invalid JSON schemas (HTTP 400) or missing API keys (HTTP 401)
// are permanent and must fail immediately without wasting time on retries.
func IsTransientError(err error) bool {
	if err == nil {
		return false
	}

	// Never retry explicitly cancelled contexts.
	if errors.Is(err, context.Canceled) {
		return false
	}
	var upstream genai.APIError
	if errors.As(err, &upstream) {
		return upstream.Code == 429 || upstream.Code == 500 || upstream.Code == 502 || upstream.Code == 503 || upstream.Code == 504
	}

	// Network timeout or deadline exceeded is retryable.
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && dnsErr.IsTemporary {
		return true
	}
	if errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) {
		return true
	}

	msg := strings.ToLower(err.Error())

	// HTTP status code and common API rate-limiting signals
	transientSubstrings := []string{
		"429",
		"resource_exhausted",
		"too many requests",
		"quota exceeded",
		"500",
		"internal error",
		"503",
		"service unavailable",
		"connection reset",
		"broken pipe",
		"handshake timeout",
	}

	for _, sub := range transientSubstrings {
		if strings.Contains(msg, sub) {
			return true
		}
	}

	return false
}

// IsRateLimitError reports whether an error was caused by HTTP 429 quota exhaustion or rate limiting.
func IsRateLimitError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "429") ||
		strings.Contains(msg, "resource_exhausted") ||
		strings.Contains(msg, "too many requests") ||
		strings.Contains(msg, "quota exceeded")
}

// IsAuthError reports whether an error was caused by authentication or permission denial on an API key.
func IsAuthError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "403") ||
		strings.Contains(msg, "401") ||
		strings.Contains(msg, "permission_denied") ||
		strings.Contains(msg, "denied access") ||
		strings.Contains(msg, "api key not valid")
}

// ErrInvalidModel rejects user-supplied routing outside operator configuration.
var ErrInvalidModel = errors.New("model is not configured")

var ErrIdentityRequired = errors.New("tenant identity is required")

var ErrInvalidLimits = invocation.ErrInvalidLimits
