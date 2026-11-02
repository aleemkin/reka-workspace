// Package tasks provides structured prompt construction, schema validation,
// and task runners for LLM cognitive workflows.
package tasks

import (
	"context"

	taskmodels "github.com/aleemkin/reka-contracts/learning"
	"github.com/aleemkin/reka-inference/internal/tasks/extract"
	"github.com/aleemkin/reka-inference/internal/tasks/generate"
	"github.com/aleemkin/reka-inference/internal/tasks/judge"
	llm "github.com/aleemkin/reka-inference/internal/tasks/runtime"
)

// SectionInput represents an isolated structural markdown section provided to the extraction task.
type SectionInput = taskmodels.SectionInput

// ExistingConceptRef represents a previously stored concept used for identity reconciliation during extraction.
type ExistingConceptRef = taskmodels.ExistingConceptRef

// ExtractedConcept represents an atomic concept statement and associated metadata extracted by the LLM.
type ExtractedConcept = taskmodels.ExtractedConcept

// ExtractionResponse encapsulates the structured array of concepts extracted from a note revision.
type ExtractionResponse = taskmodels.ExtractionResponse

// KeyTerm represents an essential technical term that a student is expected to vocalize.
type KeyTerm = taskmodels.KeyTerm

// AnchorQuote represents a verbatim text excerpt tying a concept to a source markdown section.
type AnchorQuote = taskmodels.AnchorQuote

// QuestionAngle categorizes the cognitive angle used to test a concept.
type QuestionAngle = taskmodels.QuestionAngle

// ConceptContext provides definition statements and rubric context for question synthesis.
type ConceptContext = taskmodels.ConceptContext

// RubricPoint defines an atomic scoring criterion with weight and required flags.
type RubricPoint = taskmodels.RubricPoint

// QuestionResponse represents a synthesized conversational question and its scoring rubric.
type QuestionResponse = taskmodels.QuestionResponse

// JudgeInput encapsulates the student answer transcript, question prompt, and rubric points for the LLM judge.
type JudgeInput = taskmodels.JudgeInput

// RubricInput provides rubric point specifications to the LLM judge.
type RubricInput = taskmodels.RubricInput

// PointVerdict captures the LLM judge's hit/partial/miss verdict and cited verbatim evidence.
type PointVerdict = taskmodels.PointVerdict

// Contradiction represents an incorrect or contradictory statement flagged by the LLM judge.
type Contradiction = taskmodels.Contradiction

// JudgeResponse represents the structured semantic extraction returned by the LLM judge.
type JudgeResponse = taskmodels.JudgeResponse

// ExtractConcepts extracts atomic concepts from note markdown content.
func ExtractConcepts(
	ctx context.Context,
	provider llm.LLMProvider,
	modelName string,
	noteTitle string,
	sections []taskmodels.SectionInput,
	existing []taskmodels.ExistingConceptRef,
) (*taskmodels.ExtractionResponse, error) {
	return extract.Run(ctx, provider, modelName, noteTitle, sections, existing)
}

// GenerateQuestion creates an oral active retrieval practice question with a rubric.
func GenerateQuestion(
	ctx context.Context,
	provider llm.LLMProvider,
	modelName string,
	qtype string,
	primary taskmodels.ConceptContext,
	related []taskmodels.ConceptContext,
) (*taskmodels.QuestionResponse, error) {
	return generate.Run(ctx, provider, modelName, qtype, primary, related)
}

// JudgeAnswer evaluates a learner's spoken response transcript against rubric criteria.
func JudgeAnswer(
	ctx context.Context,
	provider llm.LLMProvider,
	modelName string,
	input taskmodels.JudgeInput,
) (*taskmodels.JudgeResponse, error) {
	return judge.Run(ctx, provider, modelName, input)
}
