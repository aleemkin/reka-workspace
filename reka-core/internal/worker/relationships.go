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
func (service *Service) validateEvaluationRelations(ctx context.Context, tx db.DBTX, attempt *practice.Attempt, concept *cognitive.Concept, version *cognitive.ConceptVersion, questionVersion *curriculum.QuestionVersion) (*knowledge.Note, error) {
	if attempt.ConceptID != concept.ID || attempt.QuestionVersionID != questionVersion.ID || concept.NoteID != attempt.NoteID || version.ConceptID != concept.ID || concept.CurrentVersionID != version.ID || concept.Status != "active" {
		return nil, fmt.Errorf("attempt concept relationship changed")
	}
	note, err := service.noteRepo.WithTx(tx).GetNoteByID(ctx, attempt.NoteID)
	if err != nil {
		return nil, err
	}
	if note == nil || note.VaultID != attempt.VaultID {
		return nil, fmt.Errorf("attempt note relationship changed")
	}
	question, err := service.questionRepo.WithTx(tx).GetQuestionByID(ctx, questionVersion.QuestionID)
	if err != nil {
		return nil, err
	}
	if question == nil || question.PrimaryConceptID != attempt.ConceptID || question.VaultID != attempt.VaultID {
		return nil, fmt.Errorf("attempt question relationship changed")
	}
	var versions []string
	if err = json.Unmarshal([]byte(questionVersion.ConceptVersionIDs), &versions); err != nil {
		return nil, fmt.Errorf("question version references are invalid")
	}
	for _, id := range versions {
		if id == version.ID {
			return note, nil
		}
	}
	return nil, fmt.Errorf("question references a stale concept version")
}
