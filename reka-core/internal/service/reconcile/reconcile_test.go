// Package reconcile_test tests vault reconciliation, note additions, updates, and concept versioning.
package reconcile_test

import (
	"context"

	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/domain/notes"
	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/service/reconcile"
	"github.com/aleemkin/reka-core/internal/service/vault"
	"github.com/aleemkin/reka-core/internal/store/auth"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	storedb "github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

type testReconcileEnv struct {
	db        storedb.Database
	vaultRepo *knowledge.VaultRepo
	cardRepo  *knowledge.CardRepo
	jobRepo   *system.JobRepo
	jobQueue  *jobs.JobQueue
	clock     *model.FakeClock
	idGen     *model.FakeIDGen
	vaultSvc  *vault.Service
}

func setupReconcileTestEnv(t *testing.T) *testReconcileEnv {
	t.Helper()

	db := testdb.Open(t)

	if err := auth.NewAuthRepo(db).CreateUser(context.Background(), &auth.User{ID: "test-owner", GoogleID: "test-owner-sub", Email: "owner@example.com"}); err != nil {
		t.Fatal(err)
	}
	vaultRepo := knowledge.NewVaultRepo(db)
	cardRepo := knowledge.NewCardRepo(db)
	jobRepo := system.NewJobRepo(db)
	jobQueue := jobs.NewJobQueue(jobRepo)
	clock := model.NewFakeClock(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	idGen := model.NewFakeIDGen("test-recon-")

	vaultSvc := vault.NewService(vaultRepo, clock)

	return &testReconcileEnv{
		db:        db,
		vaultRepo: vaultRepo,
		cardRepo:  cardRepo,
		jobRepo:   jobRepo,
		jobQueue:  jobQueue,
		clock:     clock,
		idGen:     idGen,
		vaultSvc:  vaultSvc,
	}
}

func TestReconciliationService(t *testing.T) {
	env := setupReconcileTestEnv(t)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "test-owner"})
	vaultID := "v1"
	_ = env.vaultSvc.UpsertVault(ctx, vaultID, "Vault")

	conceptRepo := cognitive.NewConceptRepo(env.db)
	reconSvc := reconcile.NewService(
		env.db,
		conceptRepo,
		env.cardRepo,
		env.jobQueue,
		env.idGen,
		env.clock,
		nil,
	)

	// 1. Create a card
	cardID := env.idGen.NewID()
	card := &knowledge.Card{
		ID:             cardID,
		VaultID:        vaultID,
		Path:           "Biology/Cells.md",
		Title:          "Cell Biology",
		Lifecycle:      string(model.LifecycleActive),
		Enrolled:       true,
		KnowledgeState: string(model.KnowledgeUnseen),
		Importance:     string(model.ImportanceCore),
		LastSeenAt:     env.clock.Now().UnixMilli(),
		UpdatedAt:      env.clock.Now().UnixMilli(),
	}
	if err := env.cardRepo.UpsertCard(ctx, card); err != nil {
		t.Fatalf("UpsertCard: %v", err)
	}

	// 2. Initial extraction with 2 concepts
	initialExtracted := []notes.ExtractedConceptInfo{
		{
			Title:      "Mitochondria Function",
			Statement:  "Mitochondria generate ATP chemical energy for the cell.",
			Kind:       "mechanism",
			Importance: "core",
			KeyTerms:   `[{"term":"ATP"}]`,
			Anchors:    `[]`,
			Section:    "Organelles",
		},
		{
			Title:      "Nucleus Function",
			Statement:  "The nucleus stores DNA genetic material.",
			Kind:       "definition",
			Importance: "core",
			KeyTerms:   `[{"term":"DNA"}]`,
			Anchors:    `[]`,
			Section:    "Organelles",
		},
	}

	res1, err := reconSvc.ApplyExtractionResults(ctx, cardID, initialExtracted, []string{"Organelles"})
	if err != nil {
		t.Fatalf("ApplyExtractionResults initial: %v", err)
	}
	if len(res1.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(res1.Items))
	}
	if res1.Items[0].Action != notes.ActionCreateNew || res1.Items[1].Action != notes.ActionCreateNew {
		t.Errorf("expected both items to be ActionCreateNew")
	}

	// Verify schedules exist
	concepts, err := conceptRepo.GetConceptsByCardID(ctx, cardID)
	if err != nil || len(concepts) != 2 {
		t.Fatalf("expected 2 concepts in repo, got %d (err: %v)", len(concepts), err)
	}
	sched1, err := conceptRepo.GetSchedule(ctx, concepts[0].Concept.ID)
	if err != nil || sched1 == nil {
		t.Fatalf("expected schedule for concept 0: %v", err)
	}
	if sched1.State != string(model.StateNew) {
		t.Errorf("schedule state = %q, want new", sched1.State)
	}

	// 3. Subsequent extraction: minor change to concept 0, concept 1 missing -> retired!
	matchKey0 := concepts[0].Concept.Key
	secondExtracted := []notes.ExtractedConceptInfo{
		{
			MatchKey:   &matchKey0,
			Title:      "Mitochondria Function",
			Statement:  "Mitochondria generate ATP chemical energy for eukaryotic cells.", // Minor change
			Kind:       "mechanism",
			Importance: "core",
			KeyTerms:   `[{"term":"ATP"}]`,
			Anchors:    `[]`,
			Section:    "Organelles",
		},
	}

	res2, err := reconSvc.ApplyExtractionResults(ctx, cardID, secondExtracted, []string{"Organelles"})
	if err != nil {
		t.Fatalf("ApplyExtractionResults 2: %v", err)
	}
	if len(res2.Items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(res2.Items))
	}
	if res2.Items[0].Action != notes.ActionUpdate {
		t.Errorf("expected ActionUpdate, got %v", res2.Items[0].Action)
	}
	if len(res2.RetiredIDs) != 1 || res2.RetiredIDs[0] != concepts[1].Concept.ID {
		t.Errorf("expected concept 1 retired, got %v", res2.RetiredIDs)
	}

	// Verify concept 1 is retired in repo
	c1, err := conceptRepo.GetConceptByID(ctx, concepts[1].Concept.ID)
	if err != nil || c1 == nil {
		t.Fatalf("failed to get concept 1: %v", err)
	}
	if c1.Status != string(model.ConceptRetired) {
		t.Errorf("concept 1 status = %q, want retired", c1.Status)
	}

	// Verify concept 0 has version 2
	latestVer, err := conceptRepo.GetLatestConceptVersion(ctx, concepts[0].Concept.ID)
	if err != nil || latestVer == nil {
		t.Fatalf("failed to get latest version: %v", err)
	}
	if latestVer.Version != 2 {
		t.Errorf("concept 0 version = %d, want 2", latestVer.Version)
	}
}
