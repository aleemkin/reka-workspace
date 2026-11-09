package rpcserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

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
			// Paid failures must use the job's retry budget, never a free deferral.
			var retry interface{ RetryAt() time.Time }
			if errors.As(commerce.DecodeError(err), &retry) {
				t.Fatalf("status %d deferred for free", code)
			}
			if (code == 408 || code >= 500) && status.Code(err) != codes.Unavailable {
				t.Fatalf("status %d code = %s", code, status.Code(err))
			}
		})
	}
	var retry interface{ RetryAt() time.Time }
	if !errors.As(commerce.DecodeError(learningError(context.Background(), &commerce.RetryError{At: time.Now().Add(time.Minute)})), &retry) {
		t.Fatal("lost capacity deferral")
	}
}
