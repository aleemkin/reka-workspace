package worker

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/llm"
	"github.com/aleemkin/reka-core/internal/llm/tasks"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/system"
)

// QuestionWorker synthesizes multi-angle practice questions from atomic concepts.
// (Job kind: "generate_questions").
type QuestionWorker struct {
	svc *Service
}

// NewQuestionWorker creates a new QuestionWorker.
func NewQuestionWorker(svc *Service) *QuestionWorker {
	return &QuestionWorker{svc: svc}
}

// Handle processes a generate_questions job payload.
func (worker *QuestionWorker) Handle(ctx context.Context, payload []byte) error {
	return worker.HandleGenerateQuestions(ctx, payload)
}

// HandleGenerateQuestions processes the generate_questions background job.
func (worker *QuestionWorker) HandleGenerateQuestions(ctx context.Context, payload []byte) error {
	var req struct {
		ConceptID string `json:"concept_id"`
		Angle     string `json:"angle,omitempty"`
	}
	if err := json.Unmarshal(payload, &req); err != nil {
		return fmt.Errorf("unmarshaling generate_questions payload: %w", err)
	}

	if committed, err := worker.svc.domainCommitted(ctx); err != nil {
		return err
	} else if committed {
		return nil
	}

	_, _, err := worker.GenerateQuestionForConcept(ctx, req.ConceptID, req.Angle)
	return err
}

// GenerateQuestionForConcept synthesizes an applied oral practice question for a concept
// across one of the cognitive angles and persists it to PostgreSQL.
func (worker *QuestionWorker) GenerateQuestionForConcept(
	ctx context.Context,
	conceptID string,
	requestedAngle string,
) (*curriculum.Question, *curriculum.QuestionVersion, error) {
	concept, err := worker.svc.conceptRepo.GetConceptByID(ctx, conceptID)
	if err != nil || concept == nil {
		return nil, nil, fmt.Errorf("concept not found: %s", conceptID)
	}
	conceptVersion, err := worker.svc.conceptRepo.GetLatestConceptVersion(ctx, conceptID)
	if err != nil || conceptVersion == nil {
		return nil, nil, fmt.Errorf("concept version not found: %s", conceptID)
	}

	note, err := worker.svc.noteRepo.GetNoteByID(ctx, concept.NoteID)
	if err != nil || note == nil {
		return nil, nil, fmt.Errorf("note not found: %s", concept.NoteID)
	}

	if conceptVersion.ConceptID != concept.ID || concept.CurrentVersionID != conceptVersion.ID || concept.Status != "active" || note.Lifecycle != "active" {
		return nil, nil, fmt.Errorf("concept is no longer eligible for generation")
	}
	var keyTerms []tasks.KeyTerm
	if err := json.Unmarshal([]byte(conceptVersion.KeyTerms), &keyTerms); err != nil {
		return nil, nil, fmt.Errorf("invalid concept key terms: %w", err)
	}

	title := conceptVersion.Title
	if title == "" {
		title = note.Title
	}

	primary := tasks.ConceptContext{
		Key:        concept.Key,
		Title:      title,
		Statement:  conceptVersion.Statement,
		KeyTerms:   keyTerms,
		Importance: conceptVersion.Importance,
	}

	ctx, err = worker.svc.invocation(ctx, note.VaultID, "question:"+concept.ID)
	if err != nil {
		return nil, nil, err
	}
	modelName := worker.svc.modelFor(ctx)
	if modelName == "" {
		modelName = "gemini-flash-lite-latest"
	}

	questionResponse, err := tasks.GenerateQuestion(ctx, worker.svc.llmProvider, modelName, requestedAngle, primary, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("llm question generation failed: %w", err)
	}

	if questionResponse.Model != "" {
		modelName = questionResponse.Model
	}
	nowMS := worker.svc.clock.Now().UnixMilli()
	questionID := worker.svc.idGen.NewID()
	qType := normalizeQType(questionResponse.QType)

	question := &curriculum.Question{
		ID:               questionID,
		VaultID:          note.VaultID,
		PrimaryConceptID: concept.ID,
		QType:            qType,
		Status:           "active",
		CreatedAt:        nowMS,
	}

	questionVersionID := worker.svc.idGen.NewID()
	rubricJSON, _ := json.Marshal(questionResponse.Rubric)
	conceptVersionIDsJSON, _ := json.Marshal([]string{conceptVersion.ID})

	questionVersion := &curriculum.QuestionVersion{
		ID:                questionVersionID,
		QuestionID:        questionID,
		Version:           1,
		QuestionText:      questionResponse.QuestionText,
		ExpectedAnswer:    questionResponse.ExpectedAnswer,
		Rubric:            string(rubricJSON),
		ConceptVersionIDs: string(conceptVersionIDsJSON),
		EstAnswerSeconds:  &questionResponse.EstAnswerSeconds,
		GenModel:          &modelName,
		PromptVersion:     strPtr(llm.TaskVersion(ctx)),
		TimesAsked:        0,
		CreatedAt:         nowMS,
	}

	link := &curriculum.QuestionVersionConcept{
		QuestionVersionID: questionVersionID,
		ConceptID:         concept.ID,
		ConceptVersionID:  conceptVersion.ID,
	}
	err = worker.svc.questionRepo.DB().WriteTx(ctx, func(tx *sql.Tx) error {
		if err := db.LockVault(ctx, tx, note.VaultID); err != nil {
			return err
		}
		if err := jobs.CheckLease(ctx, system.NewJobRepo(worker.svc.questionRepo.DB()).WithTx(tx)); err != nil {
			return err
		}
		jobRepository := system.NewJobRepo(worker.svc.questionRepo.DB()).WithTx(tx)
		if job := jobs.CurrentJob(ctx); job != nil {
			committed, err := jobRepository.DomainCommitted(ctx, job.ID)
			if err != nil {
				return err
			}
			if committed {
				return nil
			}
		}
		current, err := worker.svc.conceptRepo.WithTx(tx).GetConceptByID(ctx, concept.ID)
		if err != nil {
			return err
		}
		if current == nil || current.CurrentVersionID != conceptVersion.ID || current.Status != "active" || current.NoteID != note.ID {
			return fmt.Errorf("concept changed during question generation")
		}
		currentNote, err := worker.svc.noteRepo.WithTx(tx).GetNoteByID(ctx, note.ID)
		if err != nil {
			return err
		}
		if currentNote == nil || currentNote.VaultID != note.VaultID || currentNote.Lifecycle != "active" || !sameRevision(currentNote.CurrentRevisionID, note.CurrentRevisionID) {
			return fmt.Errorf("note changed during question generation")
		}
		repository := worker.svc.questionRepo.WithTx(tx)
		if err = repository.InsertQuestion(ctx, question); err != nil {
			return err
		}
		if err = repository.InsertQuestionVersion(ctx, questionVersion); err != nil {
			return err
		}
		if err := repository.LinkQuestionVersionConcept(ctx, link); err != nil {
			return err
		}
		return markDomainCommitted(ctx, jobRepository)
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
