package learning

import (
	"context"
	"encoding/json"
	"strings"

	learningdb "github.com/aleemkin/reka/internal/knowledge/learning/postgres"
	"github.com/aleemkin/reka/internal/knowledge/learning/questions"
	noterules "github.com/aleemkin/reka/internal/knowledge/learning/reconcile"
)

func (s *Reconciler) commitInitialQuestion(ctx context.Context, noteID, conceptID, versionID string, item noterules.ReconciledItem, now int64) (bool, error) {
	q := item.Extracted.InitialQuestion
	if q == nil {
		return false, nil
	}
	for i := range q.Rubric {
		q.Rubric[i].ConceptKey = item.Key
	}
	if len(questions.Validate(q, map[string]bool{item.Key: true}, item.Key)) != 0 {
		return false, nil
	}
	note, err := s.store.Notes().GetNoteByID(ctx, noteID)
	if err != nil {
		return false, err
	}
	repo := s.store.Questions()
	questionID, questionVersionID := s.idGen.NewID(), s.idGen.NewID()
	kind := "explain"
	switch strings.ToLower(q.QType) {
	case "contrast", "compare", "tradeoff":
		kind = "contrast"
	case "scenario", "apply", "troubleshoot", "design", "predict":
		kind = "scenario"
	case "edge_case", "critique", "misconception":
		kind = "edge_case"
	}
	rubric, _ := json.Marshal(q.Rubric)
	versions, _ := json.Marshal([]string{versionID})
	question := &learningdb.Question{ID: questionID, VaultID: note.VaultID, PrimaryConceptID: conceptID, QType: kind, Status: "active", CreatedAt: now}
	if err = repo.InsertQuestion(ctx, question); err != nil {
		return false, err
	}
	prompt := q.Generation.PromptVersion
	metadata, _ := json.Marshal(q.Generation)
	version := &learningdb.QuestionVersion{GenerationMetadata: string(metadata), ID: questionVersionID, QuestionID: questionID, Version: 1, QuestionText: q.QuestionText, ExpectedAnswer: q.ExpectedAnswer, Rubric: string(rubric), ConceptVersionIDs: string(versions), EstAnswerSeconds: &q.EstAnswerSeconds, GenModel: &q.Model, PromptVersion: &prompt, CreatedAt: now}
	if err = repo.InsertQuestionVersion(ctx, version); err != nil {
		return false, err
	}
	return true, repo.LinkQuestionConcept(ctx, questionVersionID, conceptID, versionID)
}
