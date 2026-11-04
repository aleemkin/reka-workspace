package ai

import (
	"context"

	learning "github.com/aleemkin/reka/internal/knowledge/learning/content"
	"github.com/aleemkin/reka/internal/knowledge/learning/extract"
	learningdb "github.com/aleemkin/reka/internal/knowledge/learning/postgres"
)

func (s *Service) Preflight(ctx context.Context, title, content string) (Preflight, error) {
	return s.preflight(ctx, title, content, nil)
}
func (s *Service) PreflightForNote(ctx context.Context, vault, path, title, content string) (Preflight, error) {
	if err := learning.ValidateContent(content); err != nil {
		return Preflight{}, failure("note_exceeds_5mb_or_invalid_utf8", 413)
	}
	user, err := userID(ctx)
	if err != nil {
		return Preflight{}, err
	}
	refs, err := learningdb.ExistingConceptRefs(ctx, s.DB.Reader(), user, vault, path)
	if err != nil {
		return Preflight{}, err
	}
	return s.preflight(ctx, title, content, refs)
}
func (s *Service) preflight(ctx context.Context, title, content string, refs []learning.ExistingConceptRef) (Preflight, error) {
	user, err := userID(ctx)
	if err != nil {
		return Preflight{}, err
	}
	if err = learning.ValidateContent(content); err != nil {
		return Preflight{}, failure("note_exceeds_5mb_or_invalid_utf8", 413)
	}
	key, err := s.learningKey(ctx, user)
	if err != nil {
		return Preflight{}, err
	}
	var measure func(string, []Message) (Preflight, error)
	if key != nil {
		measure = func(instructions string, messages []Message) (Preflight, error) {
			return localPreflight(key.setting(), instructions, messages, customProfile(key.Provider))
		}
	} else {
		setting, err := s.Configuration(ctx, user, "study")
		if err != nil {
			return Preflight{}, err
		}
		p, err := s.profile(ctx, user, setting)
		if err != nil {
			return Preflight{}, err
		}
		measure = func(instructions string, messages []Message) (Preflight, error) {
			return s.count(ctx, user, setting, instructions, messages, p)
		}
	}
	var result Preflight
	var measured bool
	contentTokens, err := extract.VisitPreflightPrompts(title, content, refs, CountText, func(instructions, input string) error {
		candidate, err := measure(instructions, jsonMessages([]Message{{Role: "user", Content: input}}))
		if err != nil || !measured || candidate.RequestTokens > result.RequestTokens {
			result = candidate
		}
		measured = true
		return err
	})
	if measured && (err == nil || contentTokens <= extract.OutlineThreshold) {
		result.ContentTokens = contentTokens
	}
	return result, err
}
