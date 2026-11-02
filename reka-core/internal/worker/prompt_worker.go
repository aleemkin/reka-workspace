package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"database/sql"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/llm/tasks"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/system"
)

// PromptWorker synthesizes multi-angle practice prompts from atomic concepts.
// (Job kind: "generate_questions" / "synthesize_prompts").
type PromptWorker struct {
	svc *Service
}

// NewPromptWorker creates a new PromptWorker.
func NewPromptWorker(svc *Service) *PromptWorker {
	return &PromptWorker{svc: svc}
}

// Handle processes a generate_questions job payload.
func (w *PromptWorker) Handle(ctx context.Context, payload []byte) error {
	return w.HandleGenerateQuestions(ctx, payload)
}

// HandleGenerateQuestions processes the generate_questions background job.
func (w *PromptWorker) HandleGenerateQuestions(ctx context.Context, payload []byte) error {
	var req struct {
		ConceptID string `json:"concept_id"`
		Angle     string `json:"angle,omitempty"`
	}
	if err := json.Unmarshal(payload, &req); err != nil {
		return fmt.Errorf("unmarshaling generate_questions payload: %w", err)
	}

	if committed, err := w.svc.domainCommitted(ctx); err != nil {
		return err
	} else if committed {
		return nil
	}

	_, _, err := w.GenerateQuestionForConcept(ctx, req.ConceptID, req.Angle)
	return err
}

// GenerateQuestionForConcept synthesizes an applied oral practice question for a concept
// across one of the cognitive angles and persists it to PostgreSQL.
func (w *PromptWorker) GenerateQuestionForConcept(
	ctx context.Context,
	conceptID string,
	requestedAngle string,
) (*curriculum.Question, *curriculum.QuestionVersion, error) {
	concept, err := w.svc.conceptRepo.GetConceptByID(ctx, conceptID)
	if err != nil || concept == nil {
		return nil, nil, fmt.Errorf("concept not found: %s", conceptID)
	}
	cv, err := w.svc.conceptRepo.GetLatestConceptVersion(ctx, conceptID)
	if err != nil || cv == nil {
		return nil, nil, fmt.Errorf("concept version not found: %s", conceptID)
	}

	card, err := w.svc.cardRepo.GetCardByID(ctx, concept.CardID)
	if err != nil || card == nil {
		return nil, nil, fmt.Errorf("card not found: %s", concept.CardID)
	}

	if cv.ConceptID != concept.ID || concept.CurrentVersionID != cv.ID || concept.Status != "active" || card.Lifecycle != "active" {
		return nil, nil, fmt.Errorf("concept is no longer eligible for generation")
	}
	var keyTerms []tasks.KeyTerm
	if err := json.Unmarshal([]byte(cv.KeyTerms), &keyTerms); err != nil {
		return nil, nil, fmt.Errorf("invalid concept key terms: %w", err)
	}

	title := cv.Title
	if title == "" {
		title = card.Title
	}

	primary := tasks.ConceptContext{
		Key:        concept.Key,
		Title:      title,
		Statement:  cv.Statement,
		KeyTerms:   keyTerms,
		Importance: cv.Importance,
	}

	ctx, err = w.svc.invocation(ctx, card.VaultID, "question:"+concept.ID)
	if err != nil {
		return nil, nil, err
	}
	modelName := w.svc.modelFor(ctx)
	if modelName == "" {
		modelName = "gemini-flash-lite-latest"
	}

	qResp, err := tasks.GenerateQuestion(ctx, w.svc.llmProvider, modelName, requestedAngle, primary, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("llm question generation failed: %w", err)
	}

	if qResp.Model != "" {
		modelName = qResp.Model
	}
	nowMS := w.svc.clock.Now().UnixMilli()
	qID := w.svc.idGen.NewID()
	qType := normalizeQType(qResp.QType)

	q := &curriculum.Question{
		ID:               qID,
		VaultID:          card.VaultID,
		PrimaryConceptID: concept.ID,
		QType:            qType,
		Status:           "active",
		CreatedAt:        nowMS,
	}

	qvID := w.svc.idGen.NewID()
	rubricJSON, _ := json.Marshal(qResp.Rubric)
	conceptVersionIDsJSON, _ := json.Marshal([]string{cv.ID})

	qv := &curriculum.QuestionVersion{
		ID:                qvID,
		QuestionID:        qID,
		Version:           1,
		PromptText:        qResp.PromptText,
		ExpectedAnswer:    qResp.ExpectedAnswer,
		Rubric:            string(rubricJSON),
		ConceptVersionIDs: string(conceptVersionIDsJSON),
		EstAnswerSeconds:  &qResp.EstAnswerSeconds,
		GenModel:          &modelName,
		PromptVersion:     strPtr("v1"),
		TimesAsked:        0,
		CreatedAt:         nowMS,
	}

	link := &curriculum.QuestionVersionConcept{
		QuestionVersionID: qvID,
		ConceptID:         concept.ID,
		ConceptVersionID:  cv.ID,
	}
	err = w.svc.questionRepo.DB().WriteTx(ctx, func(tx *sql.Tx) error {
		if err := db.LockVault(ctx, tx, card.VaultID); err != nil {
			return err
		}
		if err := jobs.CheckLease(ctx, system.NewJobRepo(w.svc.questionRepo.DB()).WithTx(tx)); err != nil {
			return err
		}
		jobRepository := system.NewJobRepo(w.svc.questionRepo.DB()).WithTx(tx)
		if job := jobs.CurrentJob(ctx); job != nil {
			committed, err := jobRepository.DomainCommitted(ctx, job.ID)
			if err != nil {
				return err
			}
			if committed {
				return nil
			}
		}
		current, err := w.svc.conceptRepo.WithTx(tx).GetConceptByID(ctx, concept.ID)
		if err != nil {
			return err
		}
		if current == nil || current.CurrentVersionID != cv.ID || current.Status != "active" || current.CardID != card.ID {
			return fmt.Errorf("concept changed during question generation")
		}
		currentCard, err := w.svc.cardRepo.WithTx(tx).GetCardByID(ctx, card.ID)
		if err != nil {
			return err
		}
		if currentCard == nil || currentCard.VaultID != card.VaultID || currentCard.Lifecycle != "active" || !sameRevision(currentCard.CurrentRevisionID, card.CurrentRevisionID) {
			return fmt.Errorf("note changed during question generation")
		}
		repository := w.svc.questionRepo.WithTx(tx)
		if err = repository.InsertQuestion(ctx, q); err != nil {
			return err
		}
		if err = repository.InsertQuestionVersion(ctx, qv); err != nil {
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

	return q, qv, nil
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

func strPtr(s string) *string {
	return &s
}
