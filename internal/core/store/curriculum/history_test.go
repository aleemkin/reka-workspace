package curriculum_test

import (
	"fmt"
	"github.com/aleemkin/reka/internal/core/store/practice"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
	"testing"
)

func TestAdaptiveHistoryIsEvaluatedCurrentVersionAndMasteryAware(t *testing.T) {
	database := testdb.Open(t)
	f := testkit.NewLearning(t, database).BuildQuestion()
	for i := 0; i < 5; i++ {
		attempt := f.Attempt
		attempt.ID = fmt.Sprintf("attempt-%d", i)
		attempt.VaultID = f.Vault.ID
		attempt.NoteID = f.Note.ID
		attempt.ConceptID = f.Concept.ID
		attempt.QuestionVersionID = f.QuestionVersion.ID
		answer := fmt.Sprintf("answer %d", i)
		attempt.Transcript = &answer
		if err := f.Store.Attempts().InsertAttempt(f.Context, &attempt); err != nil {
			t.Fatal(err)
		}
		if i == 4 {
			continue
		} // unevaluated answers are never model history
		evaluation := practice.Evaluation{ID: fmt.Sprintf("evaluation-%d", i), AttemptID: attempt.ID, Version: 1, IsCurrent: true, Overall: "partially_correct", Coverage: 0.5, Rating: 2, RatingSource: "policy", ContradictionKind: "none", MisconceptionTags: "[]", Explanation: "feedback", Detail: `[{"id":"r1","verdict":"partial"}]`, CreatedAt: int64(i + 1)}
		if err := f.Store.Evaluations().InsertEvaluation(f.Context, &evaluation); err != nil {
			t.Fatal(err)
		}
	}
	history, recent, err := f.Store.Questions().LearningHistory(f.Context, f.Concept.ID, f.ConceptVersion.ID, true)
	if err != nil || len(history) != 3 || len(recent) != 1 || history[0].Answer != "answer 3" || history[2].Answer != "answer 1" {
		t.Fatalf("adaptive history: %+v %v %v", history, recent, err)
	}
	if history[0].ExpectedAnswer == "" || history[0].Rubric == "" || history[0].Verdicts == "" {
		t.Fatal("history lost grading context")
	}
	history, recent, err = f.Store.Questions().LearningHistory(f.Context, f.Concept.ID, f.ConceptVersion.ID, false)
	if err != nil || len(history) != 0 || len(recent) != 1 {
		t.Fatal("mastered concepts leaked answers or lost duplicate tracking")
	}
	history, recent, err = f.Store.Questions().LearningHistory(f.Context, f.Concept.ID, "new-version", true)
	if err != nil || len(history) != 0 || len(recent) != 0 {
		t.Fatal("old source-version history leaked")
	}
}
