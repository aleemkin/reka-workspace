package ai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/tiktoken-go/tokenizer"

	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/learning/tasks/extract"
)

type Profile struct {
	ContextTokens int      `json:"context_tokens"`
	OutputTokens  int      `json:"max_output_tokens"`
	Tokenizer     string   `json:"tokenizer"`
	Reasoning     []string `json:"reasoning_levels"`
	Version       string   `json:"profile_version"`
}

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
type catalogResponse struct {
	Models []Model `json:"models"`
}

func (s *Service) Models(ctx context.Context, user string) ([]Model, error) {
	access, err := s.access(ctx, user)
	if err != nil {
		return nil, err
	}
	var response catalogResponse
	if err = s.doJSON(ctx, "GET", s.APIURL+"/models", access, nil, &response); err != nil {
		return nil, err
	}
	result := []Model{}
	for _, m := range response.Models {
		if m.Visibility != "list" {
			continue
		}
		p, ok := ProfileFor(m.Slug)
		m.Supported = ok
		if ok { // Account-specific limits can narrow or authoritatively expand a known profile.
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
func (s *Service) SaveSetting(ctx context.Context, task string, setting Setting) error {
	user, err := userID(ctx)
	if err != nil {
		return err
	}
	if !validTask(task) {
		return failure("unknown_task", 400)
	}
	profile, err := s.profile(ctx, user, setting)
	if err != nil {
		return err
	}
	var checkedAt int64
	_ = s.DB.Reader().QueryRowContext(ctx, `SELECT checked_at FROM ai_model_checks WHERE user_id=$1 AND model=$2 AND reasoning=$3 AND profile=$4`, user, setting.Model, setting.Reasoning, canonical(profile)).Scan(&checkedAt)
	if checkedAt < time.Now().Add(-24*time.Hour).UnixMilli() {
		// Check the actual JSON response path, rather than treating any 200 as capability proof.
		probe, _, err := s.complete(ctx, user, setting, "Return exactly one JSON object with the string field ok set to yes.", []Message{{Role: "user", Content: "Check JSON support."}}, "", true, nil)
		if err != nil {
			return err
		}
		var checked struct {
			OK string `json:"ok"`
		}
		if json.Unmarshal([]byte(probe.Text), &checked) != nil || checked.OK != "yes" {
			return failure("model_json_check_failed", 422)
		}
		if _, err = s.DB.Writer().ExecContext(ctx, `INSERT INTO ai_model_checks(user_id,model,reasoning,profile,checked_at) VALUES($1,$2,$3,$4,$5) ON CONFLICT(user_id,model,reasoning,profile) DO UPDATE SET checked_at=excluded.checked_at`, user, setting.Model, setting.Reasoning, canonical(profile), time.Now().UnixMilli()); err != nil {
			return err
		}
	}
	_, err = s.DB.Writer().ExecContext(ctx, `INSERT INTO ai_settings(user_id,task,model,reasoning) VALUES($1,$2,$3,$4) ON CONFLICT(user_id,task) DO UPDATE SET model=excluded.model,reasoning=excluded.reasoning`, user, task, setting.Model, setting.Reasoning)
	return err
}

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

var tokenMu sync.Mutex
var tokenCodec tokenizer.Codec

func CountText(text string) (int, error) {
	tokenMu.Lock()
	defer tokenMu.Unlock()
	if tokenCodec == nil {
		var err error
		tokenCodec, err = tokenizer.Get(tokenizer.O200kBase)
		if err != nil {
			return 0, err
		}
	}
	if len(text) > 4096 {
		return fastCount(text)
	}
	return tokenCodec.Count(text)
}
func (s *Service) count(ctx context.Context, user string, setting Setting, instructions string, messages []Message, p Profile) (Preflight, error) {
	result := Preflight{ContextTokens: p.ContextTokens, OutputReserve: p.OutputTokens, SafetyMargin: 4096, Model: setting.Model, Method: "local:o200k_base:v0.7.0+message-overhead"}
	text := instructions
	for _, m := range messages {
		text += "\n" + m.Role + "\n" + m.Content
	}
	n, err := CountText(text)
	if err != nil {
		return result, err
	}
	result.RequestTokens = n + 16*(len(messages)+1)
	access, err := s.access(ctx, user)
	if err != nil {
		return result, err
	}
	var exact struct {
		InputTokens int `json:"input_tokens"`
	}
	err = s.doJSON(ctx, "POST", s.APIURL+"/responses/input_tokens", access, map[string]any{"model": setting.Model, "instructions": instructions, "input": messages}, &exact)
	if err == nil && exact.InputTokens > 0 {
		result.RequestTokens = exact.InputTokens
		result.Method = "openai:input_tokens"
	} else {
		// The counting endpoint may use API-key-only authentication even when
		// this OAuth token is accepted by models and Responses. Its 401 says
		// nothing about validity on the actual inference route. Keep the local
		// token count; a genuine Responses 401 is still a reconnect failure.
		var e *Error
		if err != nil && (!errors.As(err, &e) || !(e.Status == 404 || e.Status == 403 || e.Status == 422 || e.Code == "chatgpt_reconnect_required")) {
			return result, err
		}
	}
	result.Allowed = result.RequestTokens+result.OutputReserve+result.SafetyMargin <= result.ContextTokens
	if !result.Allowed {
		result.Reason = "note_exceeds_model_token_budget"
	}
	return result, nil
}
func (s *Service) Preflight(ctx context.Context, title, content string) (Preflight, error) {
	return s.preflight(ctx, title, content, nil)
}
func (s *Service) PreflightForNote(ctx context.Context, vault, path, title, content string) (Preflight, error) {
	// Reject the independent byte limit before loading identities or tokenizing.
	if err := learning.ValidateContent(content); err != nil {
		return Preflight{}, failure("note_exceeds_5mb_or_invalid_utf8", 413)
	}
	user, err := userID(ctx)
	if err != nil {
		return Preflight{}, err
	}
	rows, err := s.DB.Reader().QueryContext(ctx, `SELECT c.key,cv.title,cv.statement FROM concepts c JOIN concept_versions cv ON cv.id=c.current_version_id JOIN notes n ON n.id=c.note_id JOIN vaults v ON v.id=n.vault_id WHERE n.vault_id=$1 AND n.path=$2 AND v.user_id=$3 AND c.status='active' ORDER BY c.position,c.id`, vault, path, user)
	if err != nil {
		return Preflight{}, err
	}
	refs := []learning.ExistingConceptRef{}
	for rows.Next() {
		var ref learning.ExistingConceptRef
		if err = rows.Scan(&ref.Key, &ref.Title, &ref.Statement); err != nil {
			rows.Close()
			return Preflight{}, err
		}
		refs = append(refs, ref)
	}
	err = rows.Err()
	rows.Close()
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
	setting, err := s.Configuration(ctx, user, "study")
	if err != nil {
		return Preflight{}, err
	}
	p, err := s.profile(ctx, user, setting)
	if err != nil {
		return Preflight{}, err
	}
	// Includes the real extraction instructions and envelope, not just the note text.
	instructions, input := extract.Prompt(title, content, refs)
	contentTokens, err := CountText(content)
	if err != nil {
		return Preflight{}, err
	}
	if contentTokens > 10000 {
		// Admission covers the complete source plus identity references. Batch requests
		// are measured again using their actual envelope at dispatch.
		study, err := s.count(ctx, user, setting, instructions, jsonMessages([]Message{{Role: "user", Content: input}}), p)
		if err != nil {
			return study, err
		}
		outline, err := s.count(ctx, user, setting, outlineInstructions, jsonMessages([]Message{{Role: "user", Content: outlineInput(title, sourceBlocks(content))}}), p)
		if err != nil {
			return outline, err
		}
		if outline.RequestTokens > study.RequestTokens {
			study = outline
		}
		study.ContentTokens = contentTokens
		return study, nil
	}
	result, err := s.count(ctx, user, setting, instructions, jsonMessages([]Message{{Role: "user", Content: input}}), p)
	result.ContentTokens = contentTokens
	return result, err
}
func canonical(v any) string { b, _ := json.Marshal(v); return string(b) }
