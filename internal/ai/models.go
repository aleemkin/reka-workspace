package ai

import (
	"context"
	"strings"

	"github.com/aleemkin/reka/internal/ai/openai"
	"github.com/aleemkin/reka/internal/ai/transport"
)

type Profile = transport.Profile

func ProfileFor(model string) (Profile, bool) {
	p := Profile{ContextTokens: 500000, OutputTokens: 128000, Tokenizer: "o200k_base", Reasoning: []string{"low", "medium", "high", "xhigh", "max"}, Version: "subscription-conservative-2026-11"}
	switch {
	case model == DefaultModel || strings.HasPrefix(model, DefaultModel+"-"):
	case model == "gpt-6-astra" || model == "gpt-6-sol" || model == "gpt-6.1-terra" || model == "gpt-6-luna":
	default:
		return Profile{}, false
	}
	return p, true
}

type Model struct {
	Slug          string   `json:"slug"`
	Name          string   `json:"display_name"`
	Visibility    string   `json:"visibility"`
	ContextWindow int      `json:"context_window,omitempty"`
	MaxOutput     int      `json:"max_output_tokens,omitempty"`
	Profile       *Profile `json:"capabilities,omitempty"`
	Supported     bool     `json:"supported"`
}

func (s *Service) Models(ctx context.Context, user string) ([]Model, error) {
	access, err := s.access(ctx, user)
	if err != nil {
		return nil, err
	}
	catalog, err := openai.ListModels(ctx, s.HTTP, s.APIURL, access)
	if err != nil {
		return nil, providerRequestError(err)
	}
	result := []Model{}
	for _, entry := range catalog {
		if entry.Visibility != "list" {
			continue
		}
		m := Model{
			Slug: entry.Slug, Name: entry.Name, Visibility: entry.Visibility,
			ContextWindow: entry.ContextWindow, MaxOutput: entry.MaxOutput, Profile: entry.Profile,
		}
		p, ok := ProfileFor(m.Slug)
		m.Supported = ok
		if ok {
			if m.ContextWindow > 0 {
				p.ContextTokens = m.ContextWindow
			}
			if m.MaxOutput > 0 {
				p.OutputTokens = m.MaxOutput
			}
			m.Profile = &p
		}
		result = append(result, m)
	}
	return result, nil
}
func (s *Service) profile(ctx context.Context, user string, setting Setting) (Profile, error) {
	models, err := s.Models(ctx, user)
	if err != nil {
		return Profile{}, err
	}
	for _, m := range models {
		if m.Slug == setting.Model && m.Profile != nil {
			for _, v := range m.Profile.Reasoning {
				if v == setting.Reasoning {
					return *m.Profile, nil
				}
			}
			return Profile{}, failure("reasoning_unavailable", 422)
		}
	}
	return Profile{}, failure("model_unavailable", 422)
}
func customProfile(provider string) Profile {
	// Custom model IDs are user-selected. Use a conservative local admission estimate.
	contextTokens, outputTokens := 96000, 32768
	if provider == "deepseek" {
		contextTokens, outputTokens = 1000000, 65536
	}
	return Profile{ContextTokens: contextTokens, OutputTokens: outputTokens}
}
