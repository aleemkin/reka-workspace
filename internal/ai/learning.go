package ai

import (
	"context"

	learning "github.com/aleemkin/reka/internal/knowledge/learning/content"
	"github.com/aleemkin/reka/internal/knowledge/learning/extract"
	"github.com/aleemkin/reka/internal/knowledge/learning/questions"
	"github.com/aleemkin/reka/internal/practice/grading/judge"
)

type Learning struct {
	Service                  *Service
	ReportExtractionProgress func(ctx context.Context, stage string, completed, total int)
}

func (l Learning) ExtractConcepts(ctx context.Context, title, content string, existing []learning.ExistingConceptRef) (*learning.ExtractionResponse, error) {
	ctx, err := l.Service.pinProvider(ctx)
	if err != nil {
		return nil, err
	}
	document := extract.DocumentExtractor{
		Generator:      l.Service,
		Model:          DefaultModel,
		CountTokens:    CountText,
		ReportProgress: l.ReportExtractionProgress,
	}
	return document.ExtractConcepts(ctx, title, content, existing)
}
func (l Learning) GenerateQuestion(ctx context.Context, qtype string, primary learning.ConceptContext, related []learning.ConceptContext) (*learning.QuestionResponse, error) {
	ctx, err := l.Service.pinProvider(ctx)
	if err != nil {
		return nil, err
	}
	return questions.Run(ctx, l.Service, DefaultModel, qtype, primary, related)
}
func (l Learning) JudgeAttempt(ctx context.Context, input judge.Input) (*judge.Response, error) {
	ctx, err := l.Service.pinProvider(ctx)
	if err != nil {
		return nil, err
	}
	return judge.Run(ctx, l.Service, DefaultModel, input)
}
