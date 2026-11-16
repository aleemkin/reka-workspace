package reconcile_test

import (
	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/domain/notes"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/service/reconcile"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
	"testing"
)

func TestInitialQuestionAndInvalidReplacementRepair(t *testing.T) {
	database := testdb.Open(t)
	f := testkit.NewLearning(t, database).BuildNote()
	queue := jobs.NewJobQueue(f.Store.Jobs())
	service := reconcile.NewService(database, f.Store.Concepts(), f.Store.Notes(), queue, model.NewULIDGen(), model.RealClock{}, nil)
	question := &learning.QuestionResponse{Model: "actual-model", QType: "explain", QuestionText: "How does SSH verify the server, and why is verification useful?", ExpectedAnswer: "It checks the server host key to detect an unexpected server identity.", EstAnswerSeconds: 30, Rubric: []learning.RubricPoint{{ID: "r1", Text: "Verification: checks the host key", Weight: 3, Required: true}, {ID: "r2", Text: "Purpose: detects an unexpected identity", Weight: 2, Required: true}}}
	extracted := notes.ExtractedConceptInfo{Key: "ssh", Title: "SSH server verification", Statement: "SSH verifies the server host key before sending authentication. Verification detects an unexpected server identity.", Kind: "mechanism", Importance: "core", KeyTerms: "[]", Anchors: "[]", SourceRevisionID: f.Revision.ID, InitialQuestion: question}
	if _, err := service.ApplyExtractionResults(f.Context, f.Note.ID, []notes.ExtractedConceptInfo{extracted}, f.Revision.ID); err != nil {
		t.Fatal(err)
	}
	concepts, err := f.Store.Concepts().GetConceptsByNoteID(f.Context, f.Note.ID)
	if err != nil || len(concepts) != 1 {
		t.Fatalf("concepts: %+v %v", concepts, err)
	}
	concept := concepts[0].Concept
	first, err := f.Store.Questions().GetActiveQuestionVersionByConceptID(f.Context, concept.ID)
	if err != nil || first == nil || first.QuestionText != question.QuestionText {
		t.Fatalf("initial question not atomically saved: %+v %v", first, err)
	}
	var count int
	if err = database.Reader().QueryRow(`SELECT count(*) FROM jobs WHERE kind='generate_questions'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("redundant initial question job: %d %v", count, err)
	}
	// A malformed replacement must preserve the valid study material and queue repair,
	// including a minor edit for which the previous question version is now stale.
	extracted.MatchKey = &extracted.Key
	extracted.Statement += " Check a changed key carefully."
	extracted.InitialQuestion = &learning.QuestionResponse{}
	if _, err = service.ApplyExtractionResults(f.Context, f.Note.ID, []notes.ExtractedConceptInfo{extracted}, f.Revision.ID); err != nil {
		t.Fatal(err)
	}
	if err = database.Reader().QueryRow(`SELECT count(*) FROM jobs WHERE kind='generate_questions'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("invalid question repair missing: %d %v", count, err)
	}
	if current, err := f.Store.Questions().GetActiveQuestionVersionByConceptID(f.Context, concept.ID); err != nil || current != nil {
		t.Fatalf("stale question eligible: %+v %v", current, err)
	}
}
