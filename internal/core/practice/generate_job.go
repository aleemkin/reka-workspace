package practice

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/llm"
	"github.com/aleemkin/reka/internal/core/store"
	"github.com/aleemkin/reka/internal/core/store/curriculum"
)

// HandleGenerateQuestions processes the generate_questions background job.
func (worker *Workers) HandleGenerateQuestions(ctx context.Context, payload []byte) error {
	var req struct {
		ConceptID string `json:"concept_id"`
		Angle     string `json:"angle,omitempty"`
	}
	if err := json.Unmarshal(payload, &req); err != nil {
		return fmt.Errorf("unmarshaling generate_questions payload: %w", err)
	}

	if committed, err := jobs.DomainCommitted(ctx, worker.store.Jobs()); err != nil {
		return err
	} else if committed {
		return nil
	}

	_, _, err := worker.GenerateQuestionForConcept(ctx, req.ConceptID, req.Angle)
	return err
}

// GenerateQuestionForConcept synthesizes an applied oral practice question for a concept
// across one of the cognitive angles and persists it to PostgreSQL.
func (worker *Workers) GenerateQuestionForConcept(
	ctx context.Context,
	conceptID string,
	requestedAngle string,
) (*curriculum.Question, *curriculum.QuestionVersion, error) {
	concept, err := worker.store.Concepts().GetConceptByID(ctx, conceptID)
	if err != nil || concept == nil {
		return nil, nil, fmt.Errorf("concept not found: %s", conceptID)
	}
	conceptVersion, err := worker.store.Concepts().GetLatestConceptVersion(ctx, conceptID)
	if err != nil || conceptVersion == nil {
		return nil, nil, fmt.Errorf("concept version not found: %s", conceptID)
	}

	note, err := worker.store.Notes().GetNoteByID(ctx, concept.NoteID)
	if err != nil || note == nil {
		return nil, nil, fmt.Errorf("note not found: %s", concept.NoteID)
	}

	if conceptVersion.ConceptID != concept.ID || concept.CurrentVersionID != conceptVersion.ID || concept.Status != "active" || note.Lifecycle != "active" {
		return nil, nil, fmt.Errorf("concept is no longer eligible for generation")
	}
	var keyTerms []learning.KeyTerm
	if err := json.Unmarshal([]byte(conceptVersion.KeyTerms), &keyTerms); err != nil {
		return nil, nil, fmt.Errorf("invalid concept key terms: %w", err)
	}

	title := conceptVersion.Title
	if title == "" {
		title = note.Title
	}

	primary := learning.ConceptContext{
		Key:        concept.Key,
		Title:      title,
		Statement:  conceptVersion.Statement,
		KeyTerms:   keyTerms,
		Importance: conceptVersion.Importance,
	}

	schedule, err := worker.store.Concepts().GetSchedule(ctx, concept.ID)
	if err != nil {
		return nil, nil, err
	}
	mastered := schedule != nil && schedule.Reps > 0 && schedule.Stability >= 60 && !schedule.ActiveMisconception
	primary.History, primary.RecentQuestions, err = worker.store.Questions().LearningHistory(ctx, concept.ID, conceptVersion.ID, !mastered)
	if err != nil {
		return nil, nil, err
	}

	ctx, err = llm.WithTaskContext(ctx, worker.store.Vaults(), note.VaultID, "question:"+concept.ID)
	if err != nil {
		return nil, nil, err
	}
	questionResponse, err := worker.llmProvider.GenerateQuestion(ctx, requestedAngle, primary, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("llm question generation failed: %w", err)
	}
	modelName := questionResponse.Model
	nowMS := worker.clock.Now().UnixMilli()
	questionID := worker.idGen.NewID()
	qType := normalizeQType(questionResponse.QType)

	question := &curriculum.Question{
		ID:               questionID,
		VaultID:          note.VaultID,
		PrimaryConceptID: concept.ID,
		QType:            qType,
		Status:           "active",
		CreatedAt:        nowMS,
	}

	questionVersionID := worker.idGen.NewID()
	rubricJSON, _ := json.Marshal(questionResponse.Rubric)
	conceptVersionIDsJSON, _ := json.Marshal([]string{conceptVersion.ID})

	metadata, _ := json.Marshal(questionResponse.Generation)
	questionVersion := &curriculum.QuestionVersion{
		GenerationMetadata: string(metadata),
		ID:                 questionVersionID,
		QuestionID:         questionID,
		Version:            1,
		QuestionText:       questionResponse.QuestionText,
		ExpectedAnswer:     questionResponse.ExpectedAnswer,
		Rubric:             string(rubricJSON),
		ConceptVersionIDs:  string(conceptVersionIDsJSON),
		EstAnswerSeconds:   &questionResponse.EstAnswerSeconds,
		GenModel:           &modelName,
		PromptVersion:      strPtr(llm.TaskVersion(ctx)),
		TimesAsked:         0,
		CreatedAt:          nowMS,
	}

	link := &curriculum.QuestionVersionConcept{
		QuestionVersionID: questionVersionID,
		ConceptID:         concept.ID,
		ConceptVersionID:  conceptVersion.ID,
	}
	err = worker.store.WriteTx(ctx, func(tx *store.Store) error {
		if err := tx.Vaults().LockVault(ctx, note.VaultID); err != nil {
			return err
		}
		if err := jobs.CheckLease(ctx, tx.Jobs()); err != nil {
			return err
		}
		jobRepository := tx.Jobs()
		if job := jobs.CurrentJob(ctx); job != nil {
			committed, err := jobRepository.DomainCommitted(ctx, job.ID)
			if err != nil {
				return err
			}
			if committed {
				return nil
			}
		}
		current, err := tx.Concepts().GetConceptByID(ctx, concept.ID)
		if err != nil {
			return err
		}
		if current == nil || current.CurrentVersionID != conceptVersion.ID || current.Status != "active" || current.NoteID != note.ID {
			return fmt.Errorf("concept changed during question generation")
		}
		currentNote, err := tx.Notes().GetNoteByID(ctx, note.ID)
		if err != nil {
			return err
		}
		if currentNote == nil || currentNote.VaultID != note.VaultID || currentNote.Lifecycle != "active" || !sameRevision(currentNote.CurrentRevisionID, note.CurrentRevisionID) {
			return fmt.Errorf("note changed during question generation")
		}
		repository := tx.Questions()
		if err = repository.InsertQuestion(ctx, question); err != nil {
			return err
		}
		if err = repository.InsertQuestionVersion(ctx, questionVersion); err != nil {
			return err
		}
		if err := repository.LinkQuestionVersionConcept(ctx, link); err != nil {
			return err
		}
		return jobs.MarkDomainCommitted(ctx, jobRepository)
	})
	if err != nil {
		return nil, nil, err
	}

	return question, questionVersion, nil
}

func normalizeQType(angle string) string {
	switch strings.ToLower(strings.TrimSpace(angle)) {
	case "contrast", "compare", "tradeoff", "link", "when_not_to_use":
		return "contrast"
	case "scenario", "apply", "design", "predict", "troubleshoot":
		return "scenario"
	case "edge_case", "defend", "critique", "misconception", "change_constraint":
		return "edge_case"
	case "explain", "recall", "mechanism", "trace", "interview":
		return "explain"
	default:
		return "explain"
	}
}

func strPtr(service string) *string {
	return &service
}
