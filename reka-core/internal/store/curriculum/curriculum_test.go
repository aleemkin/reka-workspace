// Package curriculum_test tests question and prompt version persistence.
package curriculum_test

import (
	"context"
	"testing"

	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func setupTestDB(t *testing.T) db.Database {
	t.Helper()
	database := testdb.Open(t)
	return database
}

func TestQuestionAndVersionRepo(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()

	_ = knowledge.NewVaultRepo(db).UpsertVault(ctx, "v1", "V1", 1000)
	_ = knowledge.NewNoteRepo(db).UpsertNote(ctx, &knowledge.Note{
		ID: "c1", VaultID: "v1", Path: "P.md", Title: "P",
		Lifecycle: "active", Enrolled: true, KnowledgeState: "unseen", Importance: "core",
		LastSeenAt: 1000, UpdatedAt: 1000,
	})
	_ = cognitive.NewConceptRepo(db).UpsertConcept(ctx, &cognitive.Concept{
		ID: "cp1", NoteID: "c1", Key: "k1", Status: "active",
		Position: 1, CreatedAt: 1000, UpdatedAt: 1000,
	})

	qRepo := curriculum.NewQuestionRepo(db)
	q := &curriculum.Question{
		ID: "q1", VaultID: "v1", PrimaryConceptID: "cp1",
		QType: "explain", Status: "active", CreatedAt: 1000,
	}
	if err := qRepo.InsertQuestion(ctx, q); err != nil {
		t.Fatalf("InsertQuestion: %v", err)
	}

	qv := &curriculum.QuestionVersion{
		ID: "qv1", QuestionID: "q1", Version: 1,
		QuestionText: "Explain photosynthesis", ExpectedAnswer: "Sunlight to sugar",
		Rubric: "[]", ConceptVersionIDs: `["cv1"]`, TimesAsked: 0, CreatedAt: 1000,
	}
	if err := qRepo.InsertQuestionVersion(ctx, qv); err != nil {
		t.Fatalf("InsertQuestionVersion: %v", err)
	}

	gotQ, err := qRepo.GetQuestionByID(ctx, "q1")
	if err != nil || gotQ == nil {
		t.Fatalf("GetQuestionByID: %v", err)
	}

	activeQV, err := qRepo.GetActiveQuestionVersionByConceptID(ctx, "cp1")
	if err != nil || activeQV == nil {
		t.Fatalf("GetActiveQuestionVersionByConceptID: %v", err)
	}
	if activeQV.QuestionText != "Explain photosynthesis" {
		t.Fatalf("unexpected prompt text: %s", activeQV.QuestionText)
	}
}
