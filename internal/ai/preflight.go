package ai

import (
	"context"
	"errors"

	"github.com/aleemkin/reka/internal/ai/openai"
)

type Preflight struct {
	ContentTokens int    `json:"content_tokens"`
	RequestTokens int    `json:"request_tokens"`
	ContextTokens int    `json:"context_tokens"`
	OutputReserve int    `json:"output_reserve"`
	SafetyMargin  int    `json:"safety_margin"`
	Method        string `json:"measurement_method"`
	Model         string `json:"model"`
	Allowed       bool   `json:"allowed"`
	Reason        string `json:"rejection_reason,omitempty"`
}

func localPreflight(setting Setting, instructions string, messages []Message, p Profile) (Preflight, error) {
	result := Preflight{ContextTokens: p.ContextTokens, OutputReserve: p.OutputTokens, SafetyMargin: 4096, Model: setting.Model, Method: "local:o200k_base+bounded-fragments+message-overhead"}
	text := instructions
	for _, m := range messages {
		text += "\n" + m.Role + "\n" + m.Content
	}
	n, err := CountText(text)
	if err != nil {
		return result, err
	}
	result.RequestTokens = n + 16*(len(messages)+1)
	return finishPreflight(result), nil
}

func (s *Service) count(ctx context.Context, user string, setting Setting, instructions string, messages []Message, p Profile) (Preflight, error) {
	result, err := localPreflight(setting, instructions, messages, p)
	if err != nil {
		return result, err
	}
	access, err := s.access(ctx, user)
	if err != nil {
		return result, err
	}
	exact, err := openai.CountInputTokens(ctx, s.HTTP, s.APIURL, access, setting.Model, instructions, messages)
	err = providerRequestError(err)
	if err == nil && exact > 0 {
		result.RequestTokens = exact
		result.Method = "openai:input_tokens"
	} else {
		var e *Error
		if err != nil && (!errors.As(err, &e) || !(e.Status == 404 || e.Status == 403 || e.Status == 422 || e.Code == "chatgpt_reconnect_required")) {
			return result, err
		}
	}
	return finishPreflight(result), nil
}

func finishPreflight(result Preflight) Preflight {
	result.Allowed = result.RequestTokens+result.OutputReserve+result.SafetyMargin <= result.ContextTokens
	if !result.Allowed {
		result.Reason = "note_exceeds_model_token_budget"
	} else {
		result.Reason = ""
	}
	return result
}
