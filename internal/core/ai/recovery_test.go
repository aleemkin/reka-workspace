package ai

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/jobs"
	taskruntime "github.com/aleemkin/reka/internal/learning/tasks/runtime"
)

func TestUnknownRequestRequiresDelayedExplicitOwnerRecovery(t *testing.T) {
	f := fixture(t)
	f.connect(t)
	setting := Setting{DefaultModel, "low"}
	messages := []Message{{Role: "user", Content: "test"}}
	f.response = func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n")
	}
	_, _, err := f.service.complete(f.ctx, "owner", setting, "JSON", messages, "same-job", true, nil)
	if err == nil {
		t.Fatal("interrupted stream succeeded")
	}
	f.response = nil
	if _, _, err = f.service.complete(f.ctx, "owner", setting, "JSON", messages, "same-job", true, nil); err == nil || f.generations.Load() != 1 {
		t.Fatal("unknown request automatically redispatched")
	}
	pending, err := f.service.PendingRequests(f.ctx)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending requests: %+v %v", pending, err)
	}
	id := pending[0].ID
	if pending[0].RecoverAfter <= time.Now().UnixMilli() {
		t.Fatal("live request is immediately recoverable")
	}
	status := func(err error, expected int) {
		t.Helper()
		var problem *Error
		if !errors.As(err, &problem) || problem.Status != expected {
			t.Fatalf("want status %d, got %v", expected, err)
		}
	}
	other := identity.WithPrincipal(f.ctx, identity.Principal{UserID: "other"})
	if got, err := f.service.PendingRequests(other); err != nil || len(got) != 0 {
		t.Fatalf("foreign request disclosed: %+v %v", got, err)
	}
	status(f.service.RecoverRequest(other, id, true), 404)
	status(f.service.RecoverRequest(f.ctx, id, false), 400)
	status(f.service.RecoverRequest(f.ctx, id, true), 409)
	if _, err = f.service.DB.Writer().Exec(`UPDATE ai_checkpoints SET created_at=$1 WHERE id=$2`, time.Now().Add(-requestRecoveryDelay-time.Minute).UnixMilli(), id); err != nil {
		t.Fatal(err)
	}
	if err = f.service.RecoverRequest(f.ctx, id, true); err != nil {
		t.Fatal(err)
	}
	out, _, err := f.service.complete(f.ctx, "owner", setting, "JSON", messages, "same-job", true, nil)
	if err != nil || out.Text != `{"ok":"yes"}` || f.generations.Load() != 2 {
		t.Fatalf("recovered request: %+v %v", out, err)
	}
	if _, err = f.service.DB.Writer().Exec(`UPDATE ai_checkpoints SET created_at=1 WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	status(f.service.RecoverRequest(f.ctx, id, true), 409)
}

func TestSubscriptionErrorsPreserveJobRecoveryPolicy(t *testing.T) {
	f := fixture(t)
	f.connect(t)
	for _, test := range []struct {
		code         string
		status       int
		paused, dead bool
	}{
		{"subscription_sharing_usage_limit_exceeded", 429, true, false},
		{"subscription_sharing_usage_unavailable", 503, false, false},
		{"subscription_sharing_invalid_user", 409, true, false},
		{"subscription_sharing_user_not_eligible", 403, false, true},
		{"subscription_sharing_unsupported_capability", 422, false, true},
	} {
		t.Run(test.code, func(t *testing.T) {
			f.response = func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprintf(w, "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":%q}}}\n\n", test.code)
			}
			_, _, err := f.service.GenerateJSON(f.ctx, taskruntime.JSONRequest{TenantID: "owner", Purpose: "extract_note", OperationID: test.code, CallIndex: 1, System: "JSON", User: "Check"})
			var problem *Error
			if !errors.As(err, &problem) || problem.Status != test.status {
				t.Fatalf("classification: %v", err)
			}
			var pause interface{ PauseReason() string }
			if errors.As(err, &pause) != test.paused || jobs.IsNonRetryable(err) != test.dead {
				t.Fatalf("wrong retry policy: %v", err)
			}
		})
	}
}
