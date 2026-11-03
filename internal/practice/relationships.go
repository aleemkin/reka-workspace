package practice

import (
	"context"
	"encoding/json"
	"fmt"

	learningdb "github.com/aleemkin/reka/internal/knowledge/learning/postgres"
	knowledge "github.com/aleemkin/reka/internal/knowledge/notes/postgres"
	"github.com/aleemkin/reka/internal/persistence"
	repository "github.com/aleemkin/reka/internal/practice/postgres"
)

func validateEvaluationRelations(ctx context.Context, st *store.Store, attempt *repository.Attempt, concept *learningdb.Concept, version *learningdb.ConceptVersion, questionVersion *learningdb.QuestionVersion) (*knowledge.Note, error) {
	if attempt.ConceptID != concept.ID || attempt.QuestionVersionID != questionVersion.ID || concept.NoteID != attempt.NoteID || version.ConceptID != concept.ID || concept.CurrentVersionID != version.ID || concept.Status != "active" {
		return nil, fmt.Errorf("attempt concept relationship changed")
	}
	note, err := st.Notes().GetNoteByID(ctx, attempt.NoteID)
	if err != nil {
		return nil, err
	}
	if note == nil || note.VaultID != attempt.VaultID {
		return nil, fmt.Errorf("attempt note relationship changed")
	}
	question, err := st.Questions().GetQuestionByID(ctx, questionVersion.QuestionID)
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
