package generate_test

import (
	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/inference/tasks/generate"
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

func TestQuestionRejectsReferencesToUnseenSource(t *testing.T) {
	keys := map[string]bool{"k": true}
	rubric := []learning.RubricPoint{{ID: "r1", Text: "a", Required: true, Weight: 1, ConceptKey: "k"}, {ID: "r2", Text: "b", Weight: 1, ConceptKey: "k"}}
	for _, q := range []string{
		"What is the definition of velocity in the text?",
		"For a 25-page job, what does the source state about longer jobs?",
		"Using the provided data, which yield is larger?",
	} {
		response := learning.QuestionResponse{QuestionText: q, ExpectedAnswer: "An answer.", Rubric: rubric}
		if errs := generate.Validate(&response, keys, "k"); len(errs) == 0 {
			t.Errorf("accepted unseen-source reference: %q", q)
		}
	}
	for _, q := range []string{
		"Why must the source code hold the same mutex for every access?",
		"Which chapter of the textbook introduces velocity?",
		"What does a text editor's undo stack store?",
	} {
		response := learning.QuestionResponse{QuestionText: q, ExpectedAnswer: "An answer.", Rubric: rubric}
		if errs := generate.Validate(&response, keys, "k"); len(errs) != 0 {
			t.Errorf("rejected legitimate subject %q: %v", q, errs)
		}
	}
}

func TestQuestionRejectsShortAnswerLeakage(t *testing.T) {
	response := learning.QuestionResponse{QuestionText: "Was the charter issued in 1215?", ExpectedAnswer: "1215.", Rubric: []learning.RubricPoint{{ID: "r1", Text: "Date", Required: true, Weight: 1, ConceptKey: "date"}, {ID: "r2", Text: "Chronology", Weight: 1, ConceptKey: "date"}}}
	if errs := generate.Validate(&response, map[string]bool{"date": true}, "date"); len(errs) == 0 {
		t.Fatal("short answer leakage was accepted")
	}
}
