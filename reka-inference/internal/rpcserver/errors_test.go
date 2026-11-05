package rpcserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/reka-contracts/commerce"
	"github.com/aleemkin/reka-inference/internal/provider/resilience"
	"google.golang.org/genai"
)

func TestLearningErrorsPreserveRetryAndPrivacy(t *testing.T) {
	for _, code := range []int{400, 401, 403, 429, 500, 502, 503, 504} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			err := learningError(context.Background(), fmt.Errorf("extract: %w", genai.APIError{Code: code, Message: "private prompt or credential"}))
			if strings.Contains(err.Error(), "private") {
				t.Fatal("provider body exposed")
			}
			var retry interface{ RetryAt() time.Time }
			deferred := errors.As(commerce.DecodeError(err), &retry)
			if deferred != (code >= 500) {
				t.Fatalf("status %d deferred=%t", code, deferred)
			}
			if deferred && time.Until(retry.RetryAt()) < 50*time.Second {
				t.Fatal("missing retry delay")
			}
		})
	}
	for _, original := range []error{resilience.ErrCircuitOpen, &commerce.RetryError{At: time.Now().Add(time.Minute)}} {
		var retry interface{ RetryAt() time.Time }
		if !errors.As(commerce.DecodeError(learningError(context.Background(), original)), &retry) {
			t.Fatal("lost provider deferral")
		}
	}
}
