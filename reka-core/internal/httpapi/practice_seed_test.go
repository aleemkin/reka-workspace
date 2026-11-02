// Package httpapi defines HTTP routing, middleware, and request dispatching for reka-server.
//
// File handlers_test.go tests HTTP route registrations, status codes, and error formatting.
package httpapi_test

import (
	"testing"

	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
)

func (fixture *httpFixture) seedPractice(t *testing.T, vaultID string) string {
	t.Helper()
	ctx, clock := fixture.ctx, fixture.clock
	syncSvc, conceptRepo, questionRepo := fixture.syncService, fixture.conceptRepository, fixture.questionRepository
	// 7. Seed Concept, Schedule, and Question for practice testing
	nowMS := clock.Now().UnixMilli()
	notes, _, _ := syncSvc.ListNotes(ctx, vaultID, "active", nil, 10, "")
	if len(notes) == 0 {
		t.Fatal("expected at least 1 note")
	}
	noteID := notes[0].ID

	_ = conceptRepo.InsertConcept(ctx, &cognitive.Concept{
		ID:               "c_test",
		NoteID:           noteID,
		Key:              "photo",
		CurrentVersionID: "cv_test",
		Position:         0,
		Status:           "active",
		CreatedAt:        nowMS,
		UpdatedAt:        nowMS,
	})
	_ = conceptRepo.InsertConceptVersion(ctx, &cognitive.ConceptVersion{
		ID:               "cv_test",
		ConceptID:        "c_test",
		Version:          1,
		Title:            "Photosynthesis",
		Statement:        "Converts light to energy",
		Kind:             "definition",
		Importance:       "core",
		KeyTerms:         `["light"]`,
		Anchors:          `[]`,
		ChangeKind:       "initial",
		SourceRevisionID: "rev1",
		CreatedAt:        nowMS,
	})
	_ = conceptRepo.UpsertSchedule(ctx, &cognitive.ConceptSchedule{
		ConceptID:  "c_test",
		Stability:  1.0,
		Difficulty: 5.0,
		DueAt:      nowMS - 1000,
		State:      "new",
		Reps:       0,
		UpdatedAt:  nowMS,
	})
	_ = questionRepo.InsertQuestion(ctx, &curriculum.Question{
		ID:               "q_test",
		VaultID:          vaultID,
		PrimaryConceptID: "c_test",
		QType:            "explain",
		Status:           "active",
		CreatedAt:        nowMS,
	})
	_ = questionRepo.InsertQuestionVersion(ctx, &curriculum.QuestionVersion{
		ID:           "qv_test",
		QuestionID:   "q_test",
		Version:      1,
		QuestionText: "Explain photosynthesis",
		Rubric:       `[{"point_id":"p1","description":"light conversion","weight":1}]`,
		CreatedAt:    nowMS,
	})

	return noteID
}
