package ai

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	taskruntime "github.com/aleemkin/reka/internal/ai/llm"
	"github.com/aleemkin/reka/internal/ai/openai"
	"github.com/aleemkin/reka/internal/ai/openaicompat"
	aidb "github.com/aleemkin/reka/internal/ai/postgres"
	"github.com/aleemkin/reka/internal/ai/transport"
	"github.com/aleemkin/reka/internal/platform/jobs"
)

type Message = transport.Message

func jsonMessages(messages []Message) []Message {
	input := make([]Message, 0, len(messages)+1)
	input = append(input, Message{Role: "developer", Content: "Return exactly one JSON object following the supplied instructions."})
	return append(input, messages...)
}

type generation = transport.Result

// complete executes a streaming request with the subscription connection.
func (s *Service) complete(ctx context.Context, user string, setting Setting, instructions string, messages []Message, logicalID string, jsonMode bool, onDelta func(string) error) (generation, Preflight, error) {
	return s.completeWithKey(ctx, user, setting, instructions, messages, logicalID, jsonMode, onDelta, nil)
}

func (s *Service) completeWithKey(ctx context.Context, user string, setting Setting, instructions string, messages []Message, logicalID string, jsonMode bool, onDelta func(string) error, key *apiCredential) (generation, Preflight, error) {
	var result generation
	var pre Preflight
	var err error
	if jsonMode {
		messages = jsonMessages(messages)
	}
	payload := openai.ResponsesRequest(setting.Model, setting.Reasoning, instructions, messages, jsonMode)
	serialized := canonical(payload)
	if key != nil {
		// Existing API-key checkpoints hash a Responses payload for both protocols.
		payload.Reasoning = nil
		serialized = key.Provider + "\x00" + canonical(payload)
	}

	hash := sha256.Sum256([]byte(user + "\x00" + serialized))
	fingerprint := hex.EncodeToString(hash[:])
	checkpoint := ""
	if logicalID != "" {
		idHash := sha256.Sum256([]byte(user + "\x00" + logicalID + "\x00" + fingerprint))
		checkpoint = hex.EncodeToString(idHash[:])
		encrypted, err := aidb.CheckpointContent(ctx, s.DB.Reader(), checkpoint, user)
		if err == nil {
			if encrypted == nil {
				return result, pre, failure("request_outcome_unknown", 409)
			}
			err = s.decrypt(user, encrypted, &result)
			if err == nil && onDelta != nil {
				err = onDelta(result.Text)
			}
			return result, pre, err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return result, pre, err
		}
	}
	var access string
	if key == nil {
		var p Profile
		p, err = s.profile(ctx, user, setting)
		if err == nil {
			pre, err = s.count(ctx, user, setting, instructions, messages, p)
		}
		if err == nil && pre.Allowed {
			access, err = s.access(ctx, user)
		}
	} else {
		access = key.Key
		pre, err = localPreflight(setting, instructions, messages, customProfile(key.Provider))
	}
	if err != nil {
		return result, pre, err
	}
	if !pre.Allowed {
		return result, pre, failure("request_exceeds_model_token_budget", 422)
	}
	if checkpoint != "" {
		reserved, e := aidb.ReserveCheckpoint(ctx, s.DB.Writer(), checkpoint, user, fingerprint, canonical(setting), setting.Model, time.Now().UnixMilli())
		if e != nil {
			return result, pre, e
		}
		if !reserved {
			return result, pre, failure("request_already_running", 409)
		}
	}
	clear := func() {
		if checkpoint != "" {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_ = aidb.ClearIncompleteCheckpoint(cleanup, s.DB.Writer(), checkpoint)
		}
	}
	requestTimeout := 5 * time.Minute
	client := *s.HTTP
	if logicalID != "" {
		requestTimeout = backgroundRequestTimeout
		client.Timeout = requestTimeout
	}
	if key != nil {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	var deltaErr error
	if onDelta != nil {
		send := onDelta
		onDelta = func(delta string) error {
			deltaErr = send(delta)
			return deltaErr
		}
	}
	if key != nil {
		outputLimit := customProfile(key.Provider).OutputTokens
		if logicalID == "" && jsonMode {
			outputLimit = 2048
		}
		if key.Provider == "openai" {
			payload.MaxOutputTokens = outputLimit
			result, err = openai.StreamResponses(ctx, &client, s.APIURL, access, payload, onDelta)
		} else {
			endpoint := apiProviderURL(key.Provider)
			if override := s.providerURLs[key.Provider]; override != "" {
				endpoint = override
			}
			result, err = openaicompat.Stream(ctx, &client, endpoint, key.Provider, key.Model, setting.Reasoning, access, instructions, messages, outputLimit, jsonMode, onDelta)
		}
	} else {
		result, err = openai.StreamResponses(ctx, &client, s.APIURL, access, payload, onDelta)
	}
	if deltaErr == nil {
		err = generationError(err)
	}
	if err != nil {
		if key != nil {
			err = customProviderError(err)
		}
		var problem *Error
		if errors.As(err, &problem) && problem.Code != "request_outcome_unknown" {
			clear()
		}
		return result, pre, err
	}
	if result.Model == "" {
		result.Model = setting.Model
	}
	taskValidatesJSON := key != nil && jsonMode && logicalID != ""
	if strings.TrimSpace(result.Text) == "" && !taskValidatesJSON {
		clear()
		return result, pre, failure("empty_generation", 422)
	}
	if jsonMode {
		body := strings.TrimSpace(string(taskruntime.UnwrapJSONFence([]byte(result.Text))))
		if strings.HasPrefix(body, "{") && json.Valid([]byte(body)) {
			result.Text = body
		} else if !taskValidatesJSON {
			clear()
			return result, pre, failure("invalid_generation_json", 422)
		}
	}
	if checkpoint != "" {
		encrypted, e := s.encrypt(user, result)
		if e != nil {
			return result, pre, e
		}
		commitCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		err = aidb.CompleteCheckpoint(commitCtx, s.DB.Writer(), checkpoint, encrypted, result.Input, result.Output, time.Now().UnixMilli())
	}
	return result, pre, err
}
func (s *Service) GenerateJSON(ctx context.Context, r taskruntime.JSONRequest) ([]byte, taskruntime.Usage, error) {
	r = taskruntime.ApplyInvocation(ctx, r)
	key, err := s.learningKey(ctx, r.TenantID)
	if err != nil {
		return nil, taskruntime.Usage{}, err
	}
	var setting Setting
	if key != nil {
		setting = key.setting()
	} else if j := jobs.CurrentJob(ctx); j != nil {
		err = json.Unmarshal([]byte(j.AIConfiguration), &setting)
	} else {
		setting, err = s.Configuration(ctx, r.TenantID, r.Purpose)
	}
	if err != nil {
		return nil, taskruntime.Usage{}, err
	}
	logical := r.JobID + ":" + r.OperationID + ":" + r.Purpose + ":" + canonical(r.CallIndex)
	out, _, err := s.completeWithKey(ctx, r.TenantID, setting, r.System, []Message{{Role: "user", Content: r.User}}, logical, true, nil, key)
	if err == nil && r.Purpose == "extract_note" && r.CallIndex < 100 {
		visible, e := CountText(out.Text)
		if e != nil {
			err = e
		} else if visible > 24000 {
			err = failure("incomplete_generation", 422)
		}
	}
	var providerErr *Error
	if errors.As(err, &providerErr) {
		if providerErr.Code == "chatgpt_plan_unavailable" {
			return nil, taskruntime.Usage{}, jobs.MarkNonRetryable(err)
		}
		switch providerErr.Status {
		case 401, 403, 409, 429:
			err = pausedError{providerErr}
		case 400, 413, 422:
			err = jobs.MarkNonRetryable(err)
		}
	}
	return []byte(out.Text), taskruntime.Usage{SelectedModel: setting.Model, Reasoning: setting.Reasoning, PromptVersion: taskruntime.DefaultTaskVersion, Model: out.Model, InputTokens: out.Input, OutputTokens: out.Output}, err
}

// Reply reports the text and model metadata for an interactive tutor reply.
type Reply struct {
	Text, Model, SelectedModel, Reasoning string
}

// StreamReply generates tutor text using the user's current provider settings.
func (s *Service) StreamReply(ctx context.Context, user, instructions string, messages []Message, onDelta func(string) error) (Reply, error) {
	key, err := s.learningKey(ctx, user)
	if err != nil {
		return Reply{}, err
	}
	var setting Setting
	if key == nil {
		setting, err = s.Configuration(ctx, user, "chat")
		if err != nil {
			return Reply{}, err
		}
	} else {
		setting = key.setting()
	}
	result, _, err := s.completeWithKey(ctx, user, setting, instructions, messages, "", false, onDelta, key)
	return Reply{Text: result.Text, Model: result.Model, SelectedModel: setting.Model, Reasoning: setting.Reasoning}, err
}
