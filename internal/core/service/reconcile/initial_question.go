package reconcile

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/aleemkin/reka/internal/core/domain/notes"
	"github.com/aleemkin/reka/internal/core/store/curriculum"
	"github.com/aleemkin/reka/internal/learning/tasks/generate"
)

func (s *Service) commitInitialQuestion(ctx context.Context, noteID, conceptID, versionID string, item notes.ReconciledItem, now int64) (bool, error) {
	q := item.Extracted.InitialQuestion
	if q == nil {
		return false, nil
	}
	// Reconciliation can rename slugs; rebind the rubric to the committed identity.
	for i := range q.Rubric {
		q.Rubric[i].ConceptKey = item.Key
	}
	if len(generate.Validate(q, map[string]bool{item.Key: true}, item.Key)) != 0 {
		return false, nil
	}
	note, err := s.noteRepo.GetNoteByID(ctx, noteID)
	if err != nil {
		return false, err
	}
	repo := curriculum.NewQuestionRepo(s.db).WithTx(s.conceptRepo.Writer())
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
	question := &curriculum.Question{ID: questionID, VaultID: note.VaultID, PrimaryConceptID: conceptID, QType: kind, Status: "active", CreatedAt: now}
	if err = repo.InsertQuestion(ctx, question); err != nil {
		return false, err
	}
	prompt := q.Generation.PromptVersion
	metadata, _ := json.Marshal(q.Generation)
	version := &curriculum.QuestionVersion{GenerationMetadata: string(metadata), ID: questionVersionID, QuestionID: questionID, Version: 1, QuestionText: q.QuestionText, ExpectedAnswer: q.ExpectedAnswer, Rubric: string(rubric), ConceptVersionIDs: string(versions), EstAnswerSeconds: &q.EstAnswerSeconds, GenModel: &q.Model, PromptVersion: &prompt, CreatedAt: now}
	if err = repo.InsertQuestionVersion(ctx, version); err != nil {
		return false, err
	}
	return true, repo.LinkQuestionConcept(ctx, questionVersionID, conceptID, versionID)
}
