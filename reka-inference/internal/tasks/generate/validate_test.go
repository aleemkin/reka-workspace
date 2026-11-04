package generate_test

import (
	"github.com/aleemkin/reka-contracts/learning"
	"github.com/aleemkin/reka-inference/internal/tasks/generate"
	"testing"
)

func TestQuestionCanNameItsSubjectWithoutLeakingAnswer(t *testing.T) {
	response := learning.QuestionResponse{
		QuestionText:   "Why did King John issue Magna Carta in 1215?",
		ExpectedAnswer: "Rebel barons pressured the king into issuing the document.",
		Rubric:         []learning.RubricPoint{{ID: "r1", Text: "Identifies pressure from rebel barons", Required: true, Weight: 2, ConceptKey: "charter"}, {ID: "r2", Text: "Connects that pressure to issuing the charter", Weight: 1, ConceptKey: "charter"}},
	}
	keys := map[string]bool{"charter": true}
	if errs := generate.Validate(&response, keys, "charter"); len(errs) != 0 {
		t.Fatal(errs)
	}
	response.QuestionText = response.ExpectedAnswer + " Why?"
	if errs := generate.Validate(&response, keys, "charter"); len(errs) == 0 {
		t.Fatal("complete answer leaked into question")
	}
}

func TestQuestionRejectsShortAnswerLeakage(t *testing.T) {
	response := learning.QuestionResponse{QuestionText: "Was the charter issued in 1215?", ExpectedAnswer: "1215.", Rubric: []learning.RubricPoint{{ID: "r1", Text: "Date", Required: true, Weight: 1, ConceptKey: "date"}, {ID: "r2", Text: "Chronology", Weight: 1, ConceptKey: "date"}}}
	if errs := generate.Validate(&response, map[string]bool{"date": true}, "date"); len(errs) == 0 {
		t.Fatal("short answer leakage was accepted")
	}
}
