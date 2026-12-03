package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"

	taskruntime "github.com/aleemkin/reka/internal/ai/llm"

	aidb "github.com/aleemkin/reka/internal/ai/postgres"
	"github.com/aleemkin/reka/internal/platform/jobs"
)

const (
	subscriptionMode = "chatgpt_subscription"
	customMode       = "custom_api_key"
)

type apiCredential struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Key      string `json:"key"`
}

type storedConnection struct {
	Credentials
	Mode     string         `json:"learning_mode,omitempty"`
	Custom   *apiCredential `json:"custom_api,omitempty"`
	clientID string
	subject  string
}

type ProviderStatus struct {
	Mode     string `json:"mode"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

type ProviderInput struct {
	Mode     string `json:"mode"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Key      string `json:"api_key"`
}

func (c storedConnection) providerStatus() ProviderStatus {
	v := ProviderStatus{Mode: subscriptionMode}
	if c.Custom != nil {
		v.Provider, v.Model = c.Custom.Provider, c.Custom.Model
		if c.Mode == customMode {
			v.Mode = customMode
		}
	}
	return v
}

func (s *Service) readConnection(ctx context.Context, user string) (storedConnection, error) {
	encrypted, err := aidb.ConnectionCredentials(ctx, s.DB.Reader(), user)
	return s.decodeConnection(user, encrypted, err)
}

func (s *Service) lockConnection(ctx context.Context, tx *sql.Tx, user string) (storedConnection, error) {
	connection, err := aidb.LockConnection(ctx, tx, user)
	stored, err := s.decodeConnection(user, connection.Credentials, err)
	stored.clientID, stored.subject = connection.ClientID, connection.Subject
	return stored, err
}

func (s *Service) decodeConnection(user string, encrypted []byte, err error) (storedConnection, error) {
	var stored storedConnection
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return stored, nil
	case err != nil:
		return stored, err
	default:
		err = s.decrypt(user, encrypted, &stored)
		return stored, err
	}
}

func (s *Service) saveProvider(ctx context.Context, tx *sql.Tx, user string, stored storedConnection, disconnect bool) error {
	if stored.Custom == nil && (disconnect || stored.clientID == "") {
		return aidb.DeleteConnection(ctx, tx, user)
	}
	encrypted, err := s.encrypt(user, stored)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	if disconnect {
		return aidb.Disconnect(ctx, tx, user, encrypted, now)
	}
	return aidb.SaveCustomProvider(ctx, tx, user, encrypted, now)
}

var apiModelID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_./:-]{0,199}$`)

func (s *Service) SaveProvider(ctx context.Context, input ProviderInput) (ProviderStatus, error) {
	if input.Mode != subscriptionMode && input.Mode != customMode {
		return ProviderStatus{}, failure("invalid_ai_provider_mode", 400)
	}
	user, err := userID(ctx)
	if err != nil {
		return ProviderStatus{}, err
	}
	var previous, verified *apiCredential
	if input.Provider != "" || input.Model != "" || input.Key != "" {
		input.Model, input.Key = strings.TrimSpace(input.Model), strings.TrimSpace(input.Key)
		if input.Mode != customMode || apiProviderURL(input.Provider) == "" || !apiModelID.MatchString(input.Model) {
			return ProviderStatus{}, failure("invalid_api_provider_or_model", 400)
		}
		stored, err := s.readConnection(ctx, user)
		if err != nil {
			return ProviderStatus{}, err
		}
		previous = stored.Custom
		verified = &apiCredential{Provider: input.Provider, Model: input.Model, Key: input.Key}
		if verified.Key == "" && previous != nil && previous.Provider == verified.Provider {
			verified.Key = previous.Key
		}
		if len(verified.Key) == 0 || len(verified.Key) > 4096 || strings.IndexFunc(verified.Key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
			return ProviderStatus{}, failure("invalid_api_key", 400)
		}
		probeCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		probe, _, err := s.completeWithKey(probeCtx, user, verified.setting(),
			"Return exactly one JSON object with the field ok set to the boolean true.",
			[]Message{{Role: "user", Content: "Return JSON: {\"ok\":true}"}}, "", true, nil, verified)
		if err != nil {
			var problem *Error
			if errors.As(err, &problem) {
				switch problem.Code {
				case "empty_generation", "invalid_generation_json", "incomplete_generation":
					return ProviderStatus{}, failure("model_json_check_failed", 422)
				case "request_outcome_unknown":
					return ProviderStatus{}, failure("provider_unavailable", 503)
				}
			}
			return ProviderStatus{}, err
		}
		var response struct{ OK bool }
		if json.Unmarshal([]byte(probe.Text), &response) != nil || !response.OK {
			return ProviderStatus{}, failure("model_json_check_failed", 422)
		}
	}
	return s.updateProvider(ctx, user, input.Mode, previous, verified, false)
}

func (s *Service) RemoveAPIKey(ctx context.Context) (ProviderStatus, error) {
	user, err := userID(ctx)
	if err != nil {
		return ProviderStatus{}, err
	}
	return s.updateProvider(ctx, user, subscriptionMode, nil, nil, true)
}

func (s *Service) updateProvider(ctx context.Context, user, mode string, previous, verified *apiCredential, remove bool) (ProviderStatus, error) {
	var result ProviderStatus
	err := s.DB.WriteTx(ctx, func(tx *sql.Tx) error {
		if err := aidb.LockUser(ctx, tx, user); err != nil {
			return err
		}
		stored, err := s.lockConnection(ctx, tx, user)
		if err != nil {
			return err
		}
		oldMode := stored.providerStatus().Mode
		if verified != nil {
			if !sameAPIKeyConfig(stored.Custom, previous) {
				return failure("ai_provider_settings_changed", 409)
			}
			stored.Custom = verified
		}
		if remove {
			stored.Custom = nil
		}
		if mode == customMode && stored.Custom == nil {
			return failure("custom_api_key_required", 409)
		}
		stored.Mode = mode
		if err = s.saveProvider(ctx, tx, user, stored, false); err != nil {
			return err
		}
		result = stored.providerStatus()
		if oldMode == mode && verified == nil {
			return nil
		}
		return jobs.ResumeTenantTx(ctx, s.DB.Writer(), tx, user,
			"chatgpt_connection_required", "chatgpt_reconnect_required",
			"custom_api_key_required", "custom_api_key_rejected", "custom_api_usage_limit", "custom_api_model_unavailable")
	})
	return result, err
}

func sameAPIKeyConfig(a, b *apiCredential) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

type invocationKey struct{}
type invocationProvider struct{ credential *apiCredential }

func (s *Service) pinProvider(ctx context.Context) (context.Context, error) {
	invocation := taskruntime.ApplyInvocation(ctx, taskruntime.JSONRequest{})
	credential, err := s.learningKey(ctx, invocation.TenantID)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, invocationKey{}, invocationProvider{credential}), nil
}

func (s *Service) learningKey(ctx context.Context, user string) (*apiCredential, error) {
	if pinned, ok := ctx.Value(invocationKey{}).(invocationProvider); ok {
		return pinned.credential, nil
	}
	stored, err := s.readConnection(ctx, user)
	if err != nil || stored.Mode != customMode {
		return nil, err
	}
	if stored.Custom == nil {
		return nil, failure("custom_api_key_required", 409)
	}
	return stored.Custom, nil
}

func (c apiCredential) setting() Setting {
	reasoning := "default"
	if c.Provider == "deepseek" {
		reasoning = "medium"
	}
	return Setting{Model: c.Model, Reasoning: reasoning}
}

func apiProviderURL(provider string) string {
	switch provider {
	case "deepseek":
		return "https://api.deepseek.com"
	case "openrouter":
		return "https://openrouter.ai/api/v1"
	case "openai":
		return apiOrigin
	default:
		return ""
	}
}
