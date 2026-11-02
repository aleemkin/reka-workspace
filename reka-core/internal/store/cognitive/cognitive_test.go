// Package cognitive_test tests concepts, versions, and schedules.
package cognitive_test

import (
	"context"
	"math"
	"testing"

	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func setupTestDB(t *testing.T) db.Database {
	t.Helper()
	database := testdb.Open(t)
	return database
}

func TestConceptScheduleAndVersions(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()

	vaultRepo := knowledge.NewVaultRepo(db)
	noteRepo := knowledge.NewNoteRepo(db)
	conceptRepo := cognitive.NewConceptRepo(db)

	now := int64(1700000000000)
	_ = vaultRepo.UpsertVault(ctx, "vault_1", "Vault 1", now)
	_ = noteRepo.UpsertNote(ctx, &knowledge.Note{
		ID:             "note_1",
		VaultID:        "vault_1",
		Path:           "Bio/Cell.md",
		Title:          "Cell",
		Lifecycle:      "active",
		Enrolled:       true,
		KnowledgeState: "unseen",
		Importance:     "core",
		LastSeenAt:     now,
		UpdatedAt:      now,
	})

	concept := &cognitive.Concept{
		ID:        "cp_1",
		NoteID:    "note_1",
		Key:       "mitochondria",
		Status:    "active",
		Position:  1,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := conceptRepo.UpsertConcept(ctx, concept); err != nil {
		t.Fatalf("UpsertConcept: %v", err)
	}

	cv := &cognitive.ConceptVersion{
		ID:               "cv_1",
		ConceptID:        "cp_1",
		Version:          1,
		Title:            "Mitochondria",
		Statement:        "Powerhouse of the cell",
		Kind:             "definition",
		Importance:       "core",
		KeyTerms:         `["organelle", "atp"]`,
		Anchors:          `["## Organelles"]`,
		ChangeKind:       "initial",
		SourceRevisionID: "rev_1",
		CreatedAt:        now,
	}
	if err := conceptRepo.InsertConceptVersion(ctx, cv); err != nil {
		t.Fatalf("InsertConceptVersion: %v", err)
	}

	concept.CurrentVersionID = "cv_1"
	if err := conceptRepo.UpdateConcept(ctx, concept); err != nil {
		t.Fatalf("UpdateConcept: %v", err)
	}

	sched := &cognitive.ConceptSchedule{
		ConceptID:  "cp_1",
		Stability:  math.Nextafter(15.5, 16),
		Difficulty: 4.2,
		DueAt:      now + 86400000,
		Reps:       3,
		Lapses:     0,
		State:      "review",
		UpdatedAt:  now,
	}
	if err := conceptRepo.UpsertSchedule(ctx, sched); err != nil {
		t.Fatalf("UpsertSchedule: %v", err)
	}

	gotSched, err := conceptRepo.GetSchedule(ctx, "cp_1")
	if err != nil {
		t.Fatalf("GetSchedule: %v", err)
	}
	if gotSched.Reps != 3 || math.Float64bits(gotSched.Stability) != math.Float64bits(sched.Stability) {
		t.Fatalf("unexpected schedule: %+v", gotSched)
	}

	state, err := conceptRepo.RecomputeKnowledgeState(ctx, "note_1", now)
	if err != nil {
		t.Fatalf("RecomputeKnowledgeState: %v", err)
	}
	if state != "familiar" {
		t.Fatalf("expected state familiar, got %s", state)
	}
}
