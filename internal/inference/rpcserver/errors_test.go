package rpcserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/inference/workersai"
)

func TestLearningErrorsPreserveRetryAndPrivacy(t *testing.T) {
	for _, code := range []int{400, 401, 403, 408, 429, 500, 502, 503, 504} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			err := learningError(context.Background(), fmt.Errorf("extract: %w", &workersai.APIError{Status: code}))
			if strings.Contains(err.Error(), "Workers AI returned") {
				t.Fatal("provider detail exposed")
			}
			var retry interface{ RetryAt() time.Time }
			deferred := errors.As(commerce.DecodeError(err), &retry)
			if deferred != (code == 408 || code >= 500) {
				t.Fatalf("status %d deferred=%t", code, deferred)
			}
			if deferred && time.Until(retry.RetryAt()) < 50*time.Second {
				t.Fatal("missing retry delay")
			}
		})
	}
	var retry interface{ RetryAt() time.Time }
	if !errors.As(commerce.DecodeError(learningError(context.Background(), &commerce.RetryError{At: time.Now().Add(time.Minute)})), &retry) {
		t.Fatal("lost capacity deferral")
	}
}
