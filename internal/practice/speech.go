package practice

import (
	"context"
	"strings"

	"github.com/aleemkin/reka/internal/auth/identity"
)

func (s *Submissions) SpeechText(ctx context.Context, attemptID, kind string) (string, error) {
	if kind == "feedback" {
		evaluation, err := s.GetEvaluation(ctx, attemptID)
		if err != nil {
			return "", err
		}
		if evaluation.FeedbackSpoken != nil && strings.TrimSpace(*evaluation.FeedbackSpoken) != "" {
			return *evaluation.FeedbackSpoken, nil
		}
		return evaluation.Explanation, nil
	}
	attempt, err := s.AuthorizeAttempt(ctx, attemptID)
	if err != nil {
		return "", err
	}
	question, err := s.store.Questions().GetQuestionVersionByID(ctx, attempt.QuestionVersionID)
	if err != nil {
		return "", err
	}
	if question == nil {
		return "", identity.ErrNotFound
	}
	return question.QuestionText, nil
}
