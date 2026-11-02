package httpapi_test

import (
	"testing"

	"github.com/aleemkin/reka-core/internal/testkit"
)

func (fixture *httpFixture) seedPractice(t *testing.T, vaultID string) string {
	t.Helper()
	ctx := fixture.ctx
	syncSvc := fixture.syncService
	// 7. Seed Concept, Schedule, and Question for practice testing
	notes, _, _ := syncSvc.ListNotes(ctx, vaultID, "active", nil, 10, "")
	if len(notes) == 0 {
		t.Fatal("expected at least 1 note")
	}
	noteID := notes[0].ID

	fixtureGraph := testkit.NewLearning(t, fixture.noteRepository.DB()).OnNote(noteID)
	// Keep the uploaded content; add only the practice graph.
	fixtureGraph.Concept.ID, fixtureGraph.ConceptVersion.ID = "c_test", "cv_test"
	fixtureGraph.Concept.Key = "photo"
	fixtureGraph.ConceptVersion.Title = "Photosynthesis"
	fixtureGraph.ConceptVersion.Statement = "Converts light to chemical energy."
	fixtureGraph.QuestionVersion.QuestionText = "Explain photosynthesis"
	fixtureGraph.QuestionVersion.ExpectedAnswer = "Photosynthesis converts light to chemical energy."
	fixtureGraph.QuestionVersion.Rubric = `[{"id":"p1","text":"light conversion","weight":1,"required":true,"concept_key":"photo"}]`
	fixtureGraph.BuildQuestion()

	return noteID
}
