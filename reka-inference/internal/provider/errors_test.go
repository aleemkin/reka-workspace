package provider

import (
	"context"
	"errors"
	"fmt"
	"net"
	"syscall"
	"testing"

	"google.golang.org/genai"
)

func TestTransientErrors(t *testing.T) {
	for _, scenario := range []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"cancellation", fmt.Errorf("request: %w", context.Canceled), false},
		{"cancellation overrides upstream signal", errors.Join(context.Canceled, errors.New("503")), false},
		{"deadline", fmt.Errorf("request: %w", context.DeadlineExceeded), true},
		{"timeout", &net.DNSError{IsTimeout: true}, true},
		{"temporary DNS failure", &net.DNSError{IsTemporary: true}, true},
		{"missing DNS name", &net.DNSError{IsNotFound: true}, false},
		{"resource unavailable", &net.OpError{Op: "dial", Err: syscall.EAGAIN}, true},
		{"reset", &net.OpError{Op: "read", Err: syscall.ECONNRESET}, true},
		{"broken pipe", &net.OpError{Op: "write", Err: syscall.EPIPE}, true},
		{"rate limit", errors.New("429 resource_exhausted"), true},
		{"server error", errors.New("500 internal error"), true},
		{"unavailable", errors.New("503 service unavailable"), true},
		{"typed gateway timeout", fmt.Errorf("upstream: %w", genai.APIError{Code: 504}), true},
		{"typed bad gateway", genai.APIError{Code: 502}, true},
		{"typed bad request ignores message", genai.APIError{Code: 400, Message: "503"}, false},
		{"invalid request", errors.New("400 invalid JSON schema"), false},
		{"invalid credentials", errors.New("401 api key not valid"), false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			if got := IsTransientError(scenario.err); got != scenario.want {
				t.Fatalf("IsTransientError(%v) = %t, want %t", scenario.err, got, scenario.want)
			}
		})
	}
}
