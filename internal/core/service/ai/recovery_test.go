package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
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
	mux := http.NewServeMux()
	f.service.Register(mux)
	call := func(ctx context.Context, method, route, body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, route, strings.NewReader(body)).WithContext(ctx))
		return w
	}
	w := call(f.ctx, "GET", "/api/v1/ai/requests", "")
	var pending struct {
		Requests []PendingRequest `json:"requests"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &pending); err != nil || len(pending.Requests) != 1 {
		t.Fatalf("pending requests: %s %v", w.Body.String(), err)
	}
	id := pending.Requests[0].ID
	if pending.Requests[0].RecoverAfter <= time.Now().UnixMilli() {
		t.Fatal("live request is immediately recoverable")
	}
	route := "/api/v1/ai/requests/" + id + "/recover"
	other := identity.WithPrincipal(f.ctx, identity.Principal{UserID: "other"})
	if got := call(other, "GET", "/api/v1/ai/requests", ""); got.Code != 200 || strings.Contains(got.Body.String(), id) {
		t.Fatal("foreign request disclosed")
	}
	if got := call(other, "POST", route, `{"accept_duplicate_usage":true}`); got.Code != 404 {
		t.Fatalf("foreign recovery: %d", got.Code)
	}
	if got := call(f.ctx, "POST", route, `{}`); got.Code != 400 {
		t.Fatal("recovery omitted acknowledgement")
	}
	if got := call(f.ctx, "POST", route, `{"accept_duplicate_usage":true}`); got.Code != 409 {
		t.Fatal("early recovery permitted")
	}
	if _, err = f.service.DB.Writer().Exec(`UPDATE ai_checkpoints SET created_at=$1 WHERE id=$2`, time.Now().Add(-requestRecoveryDelay-time.Minute).UnixMilli(), id); err != nil {
		t.Fatal(err)
	}
	if got := call(f.ctx, "POST", route, `{"accept_duplicate_usage":true}`); got.Code != 200 {
		t.Fatalf("explicit recovery: %d %s", got.Code, got.Body.String())
	}
	out, _, err := f.service.complete(f.ctx, "owner", setting, "JSON", messages, "same-job", true, nil)
	if err != nil || out.Text != `{"ok":"yes"}` || f.generations.Load() != 2 {
		t.Fatalf("recovered request: %+v %v", out, err)
	}
	if _, err = f.service.DB.Writer().Exec(`UPDATE ai_checkpoints SET created_at=1 WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if got := call(f.ctx, "POST", route, `{"accept_duplicate_usage":true}`); got.Code != 409 {
		t.Fatal("completed checkpoint deleted")
	}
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
