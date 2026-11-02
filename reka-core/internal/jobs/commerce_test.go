package jobs

import (
	"bytes"
	"context"
	"testing"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-commerce/migrations"
	"github.com/aleemkin/reka-contracts/learning"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/testkit"
)

func TestQueuedCommercialEraAndDescendantTariffRemainImmutable(t *testing.T) {
	jobFixture := newJobFixture(t)
	database := jobFixture.database
	ctx := context.Background()
	fixture := testkit.NewLearning(t, database)
	fixture.Vault.ID, fixture.Note.ID = "vault", "note"
	fixture.BuildNote()
	if err := migrations.Apply(context.Background(), database.Writer()); err != nil {
		t.Fatal(err)
	}
	engine, err := commerce.New(ctx, database.Writer(), commerce.Config{Mode: "shadow", Rates: []commerce.RateCard{{Version: "v1", Model: "original-model", InputPaisePerMillion: 1, OutputPaisePerMillion: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	queue := jobFixture.queue
	queue.Commerce = engine
	queue.SetModelProfiles(map[string]string{"balanced": "original-model"})
	if err = queue.EnqueueTx(ctx, queue.Repo, "extract_note", 1, map[string]string{"note_id": "note"}, "historical", 0); err != nil {
		t.Fatal(err)
	}
	queue.Notify()
	engine, err = commerce.New(ctx, database.Writer(), commerce.Config{Mode: "enforced", RequireRecoveryGate: true, CheckpointKey: bytes.Repeat([]byte{7}, 32), Models: []string{"new-model"}, Rates: []commerce.RateCard{{Version: "v2", Model: "new-model", InputPaisePerMillion: 3, OutputPaisePerMillion: 4}}})
	if err != nil {
		t.Fatal(err)
	}
	queue.Commerce = engine
	queue.SetModelProfiles(map[string]string{"balanced": "new-model"})
	if err = queue.EnqueueTx(ctx, queue.Repo, "extract_note", 1, map[string]string{"note_id": "note"}, "paid", 0); err != nil {
		t.Fatal(err)
	}
	queue.Notify()
	parent := &system.Job{Model: "original-model", Mode: "balanced", ModelConfigRevision: "old-config", TaskVersion: "learning-v2", TariffVersion: "v1", BillingExempt: true}
	childCtx := context.WithValue(ctx, claimKey{}, parent)
	if err = queue.EnqueueTx(childCtx, queue.Repo, "extract_note", 1, map[string]string{"note_id": "note"}, "historical-child", 0); err != nil {
		t.Fatal(err)
	}
	queue.Notify()
	for _, test := range []struct {
		key, model, tariff, version string
		exempt                      bool
	}{{"historical", "original-model", "v1", learning.TaskVersion, true}, {"paid", "new-model", "v2", learning.TaskVersion, false}, {"historical-child", "original-model", "v1", "learning-v2", true}} {
		var model, tariff, version string
		var exempt bool
		if err = queue.Repo.Reader().QueryRowContext(ctx, "SELECT model,tariff_version,task_version,billing_exempt FROM jobs WHERE dedupe_key=$1", test.key).Scan(&model, &tariff, &version, &exempt); err != nil {
			t.Fatal(err)
		}
		if model != test.model || tariff != test.tariff || version != test.version || exempt != test.exempt {
			t.Fatalf("%s remapped: model=%s tariff=%s task_version=%s exempt=%t", test.key, model, tariff, version, exempt)
		}
	}
}
