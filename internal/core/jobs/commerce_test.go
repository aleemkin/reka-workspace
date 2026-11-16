package jobs

import (
	"bytes"
	"context"
	"testing"

	"github.com/aleemkin/reka/internal/contracts/learning"
	commerce "github.com/aleemkin/reka/internal/core/billing/accounting"
	"github.com/aleemkin/reka/internal/core/billing/migrations"
	"github.com/aleemkin/reka/internal/core/store/system"
	"github.com/aleemkin/reka/internal/core/testkit"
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
	engine, err := commerce.New(ctx, database.Writer(), commerce.Config{Mode: "shadow", Rates: []commerce.RateCard{{Version: "v1", PaisePerMillionNeurons: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	queue := jobFixture.queue
	queue.Commerce = engine
	if err = queue.EnqueueTx(ctx, queue.Repo, "extract_note", 1, map[string]string{"note_id": "note"}, "historical", 0); err != nil {
		t.Fatal(err)
	}
	engine, err = commerce.New(ctx, database.Writer(), commerce.Config{Mode: "enforced", RequireRecoveryGate: true, CheckpointKey: bytes.Repeat([]byte{7}, 32), Rates: []commerce.RateCard{{Version: "v2", PaisePerMillionNeurons: 3}}})
	if err != nil {
		t.Fatal(err)
	}
	queue.Commerce = engine
	if err = queue.EnqueueTx(ctx, queue.Repo, "extract_note", 1, map[string]string{"note_id": "note"}, "paid", 0); err != nil {
		t.Fatal(err)
	}
	parent := &system.Job{TaskVersion: "learning-v2", TariffVersion: "v1", BillingExempt: true}
	childCtx := context.WithValue(ctx, claimKey{}, parent)
	if err = queue.EnqueueTx(childCtx, queue.Repo, "extract_note", 1, map[string]string{"note_id": "note"}, "historical-child", 0); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		key, tariff, version string
		exempt               bool
	}{{"historical", "v1", learning.TaskVersion, true}, {"paid", "v2", learning.TaskVersion, false}, {"historical-child", "v1", "learning-v2", true}} {
		var tariff, version string
		var exempt bool
		if err = queue.Repo.Reader().QueryRowContext(ctx, "SELECT tariff_version,task_version,billing_exempt FROM jobs WHERE dedupe_key=$1", test.key).Scan(&tariff, &version, &exempt); err != nil {
			t.Fatal(err)
		}
		if tariff != test.tariff || version != test.version || exempt != test.exempt {
			t.Fatalf("%s remapped: tariff=%s task_version=%s exempt=%t", test.key, tariff, version, exempt)
		}
	}
}

func TestEnqueueSnapshotsTaskNeuronCeiling(t *testing.T) {
	f := newJobFixture(t)
	fixture := testkit.NewLearning(t, f.database)
	fixture.BuildNote()
	f.queue.NeuronCeilings.Extract = 1234
	payload := map[string]string{"note_id": fixture.Note.ID}
	if err := f.queue.EnqueueTx(fixture.Context, f.queue.Repo, "extract_note", 1, payload, "ceiling", 0); err != nil {
		t.Fatal(err)
	}
	f.queue.NeuronCeilings.Extract = 4321
	var ceiling int64
	if err := f.queue.Repo.Reader().QueryRowContext(fixture.Context, "SELECT neuron_ceiling FROM jobs WHERE dedupe_key='ceiling'").Scan(&ceiling); err != nil || ceiling != 1234 {
		t.Fatalf("ceiling=%d err=%v", ceiling, err)
	}
}
