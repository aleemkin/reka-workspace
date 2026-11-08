package accounting

import (
	"context"
	"errors"
	"testing"
	"time"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
)

func TestTaskCeilingsAndHoldAdmission(t *testing.T) {
	ctx := context.Background()
	e, _ := postgresEngine(t)
	e.cfg.TaskNeuronCeilings = api.TaskNeuronCeilings{Extract: 100, Question: 200, Judge: 300}
	fund(t, e, "owner", "fund", 10000)
	for _, tc := range []struct {
		task    string
		ceiling int64
	}{{"extract_note", 100}, {"generate_questions", 200}, {"evaluate_attempt", 300}} {
		t.Run(tc.task, func(t *testing.T) {
			i := invocation(tc.task)
			i.Task = tc.task
			i.EstimatedNeurons = tc.ceiling + 1
			if err := reserve(e, i); !errors.Is(err, ErrInputLimit) {
				t.Fatalf("oversized task admitted: %v", err)
			}
			i.EstimatedNeurons = tc.ceiling
			if err := reserve(e, i); err != nil {
				t.Fatal(err)
			}
			if err := settle(e, i.ID, "failed", UsageReport{}); err != nil {
				t.Fatal(err)
			}
		})
	}
	hold, err := e.ReserveTaskHold(ctx, "owner", "audio", "v1", 300)
	if err != nil || hold.AmountUnits != 300*testRate().PaisePerMillionNeurons {
		t.Fatalf("hold=%+v %v", hold, err)
	}
	same, err := e.ReserveTaskHold(ctx, "owner", "audio", "v1", 300)
	if err != nil || same.ID != hold.ID {
		t.Fatal("hold not idempotent", err)
	}
	if _, err = e.ReserveTaskHold(ctx, "owner", "audio", "v1", 200); !errors.Is(err, ErrConflict) {
		t.Fatal("conflicting hold replay", err)
	}
	if err = e.ReleaseHold(ctx, "owner", hold.ID); err != nil {
		t.Fatal(err)
	}
	invariants(t, e)
}

func TestQueuedCeilingSurvivesTaskConfigurationChange(t *testing.T) {
	ctx := context.Background()
	e, _ := postgresEngine(t)
	fund(t, e, "owner", "fund", 10000)
	if _, err := e.db.Exec("CREATE TABLE jobs(id TEXT PRIMARY KEY,claim_token TEXT,status TEXT,lease_until BIGINT,tenant_id TEXT,tariff_version TEXT,billing_exempt INTEGER,neuron_ceiling BIGINT)"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec("INSERT INTO jobs VALUES('job','claim','running',$1,'owner','v1',0,400)", time.Now().Add(time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	e.cfg.TaskNeuronCeilings.Extract = 100
	i := invocation("frozen")
	i.JobID = "job"
	i.ClaimToken = "claim"
	i.Task = "extract_note"
	i.EstimatedNeurons = 200
	if err := reserve(e, i); err != nil {
		t.Fatal("queued ceiling changed", err)
	}
	balance, err := e.Balance(ctx, "owner")
	if err != nil || balance.ReservedUnits != 400*testRate().PaisePerMillionNeurons {
		t.Fatalf("task hold not sized to snapshot: %+v %v", balance, err)
	}
	if err = settle(e, i.ID, "success", UsageReport{Known: true, Neurons: 250, ActualModel: "model", Response: []byte("ok")}); err != nil {
		t.Fatal(err)
	}
	balance, err = e.Balance(ctx, "owner")
	if err != nil || balance.ReservedUnits != 0 {
		t.Fatal("unused task hold not released", balance, err)
	}
	invariants(t, e)
}
