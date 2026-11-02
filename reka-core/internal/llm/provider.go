// Package llm defines Core's typed learning task port and invocation context.
package llm

import (
	"context"

	"github.com/aleemkin/reka-contracts/learning"
)

// LLMProvider executes versioned learning tasks through the Inference service.
type LLMProvider interface {
	ExtractConcepts(context.Context, string, string, []learning.SectionInput, []learning.ExistingConceptRef) (*learning.ExtractionResponse, error)
	GenerateQuestion(context.Context, string, string, learning.ConceptContext, []learning.ConceptContext) (*learning.QuestionResponse, error)
	JudgeAttempt(context.Context, string, learning.JudgeInput) (*learning.JudgeResponse, error)
}
