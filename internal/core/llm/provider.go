// Package llm defines Core's typed learning task port and invocation context.
package llm

import (
	"context"

	"github.com/aleemkin/reka/internal/contracts/learning"
)

// LLMProvider executes versioned learning tasks through the Inference service.
type LLMProvider interface {
	ExtractConcepts(ctx context.Context, title, content string, existing []learning.ExistingConceptRef) (*learning.ExtractionResponse, error)
	GenerateQuestion(ctx context.Context, qtype string, primary learning.ConceptContext, related []learning.ConceptContext) (*learning.QuestionResponse, error)
	JudgeAttempt(ctx context.Context, input learning.JudgeInput) (*learning.JudgeResponse, error)
}
