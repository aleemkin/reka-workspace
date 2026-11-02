package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/practice"
)

func sameRevision(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

// Validate the complete tenant and grading graph before sending any content to
// a provider, and again inside the commit transaction after taking the vault lock.
func (s *Service) validateEvaluationRelations(ctx context.Context, tx db.DBTX, a *practice.Attempt, concept *cognitive.Concept, version *cognitive.ConceptVersion, qv *curriculum.QuestionVersion) (*knowledge.Card, error) {
	if a.ConceptID != concept.ID || a.QuestionVersionID != qv.ID || concept.CardID != a.CardID || version.ConceptID != concept.ID || concept.CurrentVersionID != version.ID || concept.Status != "active" {
		return nil, fmt.Errorf("attempt concept relationship changed")
	}
	card, err := s.cardRepo.WithTx(tx).GetCardByID(ctx, a.CardID)
	if err != nil {
		return nil, err
	}
	if card == nil || card.VaultID != a.VaultID {
		return nil, fmt.Errorf("attempt card relationship changed")
	}
	question, err := s.questionRepo.WithTx(tx).GetQuestionByID(ctx, qv.QuestionID)
	if err != nil {
		return nil, err
	}
	if question == nil || question.PrimaryConceptID != a.ConceptID || question.VaultID != a.VaultID {
		return nil, fmt.Errorf("attempt question relationship changed")
	}
	var versions []string
	if err = json.Unmarshal([]byte(qv.ConceptVersionIDs), &versions); err != nil {
		return nil, fmt.Errorf("question version references are invalid")
	}
	for _, id := range versions {
		if id == version.ID {
			return card, nil
		}
	}
	return nil, fmt.Errorf("question references a stale concept version")
}
