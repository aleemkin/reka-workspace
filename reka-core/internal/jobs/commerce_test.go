package jobs

import (
	"bytes"
	"context"
	commerce "github.com/aleemkin/reka-commerce"
	"os"
	"testing"

	"github.com/aleemkin/reka-core/internal/store/auth"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func TestQueuedCommercialEraAndDescendantTariffRemainImmutable(t *testing.T) {
	if os.Getenv("REKA_TEST_POSTGRES_DSN") == "" {
		t.Fatal("REKA_TEST_POSTGRES_DSN is required")
	}
	database := testdb.Open(t)
	ctx := context.Background()
	if err := auth.NewAuthRepo(database).CreateUser(ctx, &auth.User{ID: "owner", GoogleID: "owner", Email: "owner@example.test", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := knowledge.NewVaultRepo(database).UpsertVaultWithUser(ctx, "vault", "owner", "Vault", 1); err != nil {
		t.Fatal(err)
	}
	if err := knowledge.NewCardRepo(database).UpsertCard(ctx, &knowledge.Card{ID: "card", VaultID: "vault", Path: "Card.md", Title: "Card", Lifecycle: "active", KnowledgeState: "unseen", Importance: "core", LastSeenAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := commerce.Migrate(context.Background(), database.Writer()); err != nil {
		t.Fatal(err)
	}
	engine, err := commerce.New(ctx, database.Writer(), commerce.Config{Mode: "shadow", Rates: []commerce.RateCard{{Version: "v1", Model: "original-model", InputPaisePerMillion: 1, OutputPaisePerMillion: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	queue := NewJobQueue(system.NewJobRepo(database))
	queue.Commerce = engine
	queue.SetModelProfiles(map[string]string{"balanced": "original-model"})
	if err = queue.Enqueue(ctx, "extract_card", 1, map[string]string{"card_id": "card"}, "historical", 0); err != nil {
		t.Fatal(err)
	}
	engine, err = commerce.New(ctx, database.Writer(), commerce.Config{Mode: "enforced", RequireRecoveryGate: true, CheckpointKey: bytes.Repeat([]byte{7}, 32), Models: []string{"new-model"}, Rates: []commerce.RateCard{{Version: "v2", Model: "new-model", InputPaisePerMillion: 3, OutputPaisePerMillion: 4}}})
	if err != nil {
		t.Fatal(err)
	}
	queue.Commerce = engine
	queue.SetModelProfiles(map[string]string{"balanced": "new-model"})
	if err = queue.Enqueue(ctx, "extract_card", 1, map[string]string{"card_id": "card"}, "paid", 0); err != nil {
		t.Fatal(err)
	}
	parent := &system.Job{Model: "original-model", Mode: "balanced", ModelConfigRevision: "old-config", TariffVersion: "v1", BillingExempt: true}
	childCtx := context.WithValue(ctx, claimKey{}, parent)
	if err = queue.Enqueue(childCtx, "extract_card", 1, map[string]string{"card_id": "card"}, "historical-child", 0); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		key, model, tariff string
		exempt             bool
	}{{"historical", "original-model", "v1", true}, {"paid", "new-model", "v2", false}, {"historical-child", "original-model", "v1", true}} {
		var model, tariff string
		var exempt bool
		if err = queue.Repo.Reader().QueryRowContext(ctx, "SELECT model,tariff_version,billing_exempt FROM jobs WHERE dedupe_key=$1", test.key).Scan(&model, &tariff, &exempt); err != nil {
			t.Fatal(err)
		}
		if model != test.model || tariff != test.tariff || exempt != test.exempt {
			t.Fatalf("%s remapped: model=%s tariff=%s exempt=%t", test.key, model, tariff, exempt)
		}
	}
}
