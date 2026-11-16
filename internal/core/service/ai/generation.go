package ai

import (
	"bufio"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/core/jobs"
	taskruntime "github.com/aleemkin/reka/internal/learning/tasks/runtime"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// JSON mode validates the input messages separately from top-level instructions
// on some inference routes. Put the format instruction in a trusted message so
// acceptance never depends on the learner's note happening to mention JSON.
func jsonMessages(messages []Message) []Message {
	input := make([]Message, 0, len(messages)+1)
	input = append(input, Message{Role: "developer", Content: "Return exactly one JSON object following the supplied instructions."})
	return append(input, messages...)
}

type streamProblem struct {
	Code string `json:"code"`
	Type string `json:"type"`
}

func streamError(code string, problem *streamProblem) error {
	if problem != nil {
		if problem.Code != "" {
			code = problem.Code
		} else if problem.Type != "" {
			code = problem.Type
		}
	}
	switch code {
	case "rate_limit_exceeded", "insufficient_quota", "usage_limit_reached", "usage_limit_exceeded":
		return failure("chatgpt_usage_limit", 429)
	case "subscription_sharing_usage_limit_exceeded":
		return failure("chatgpt_usage_limit", 429)
	case "subscription_sharing_usage_unavailable", "subscription_sharing_user_unavailable":
		return failure("provider_unavailable", 503)
	case "subscription_sharing_invalid_user":
		return failure("chatgpt_reconnect_required", 409)
	case "subscription_sharing_user_not_eligible", "subscription_sharing_route_not_supported", "chatpass_v2_scope_not_authorized", "chatpass_v2_invalid_authorization_context":
		return failure("chatgpt_plan_unavailable", 403)
	case "subscription_sharing_unsupported_capability":
		return failure("model_request_rejected", 422)
	case "invalid_api_key", "authentication_error", "token_expired", "session_expired":
		return failure("chatgpt_reconnect_required", 409)
	case "permission_denied", "model_not_found":
		return failure("model_or_scope_unavailable", 403)
	case "unsupported_parameter", "invalid_request_error", "invalid_prompt":
		return failure("model_request_rejected", 422)
	}
	return failure("provider_generation_failed", 503)
}

type generation struct {
	Text   string `json:"text"`
	Model  string `json:"model"`
	Input  int    `json:"input_tokens"`
	Output int    `json:"output_tokens"`
}

func (s *Service) complete(ctx context.Context, user string, setting Setting, instructions string, messages []Message, logicalID string, jsonMode bool, onDelta func(string) error) (generation, Preflight, error) {
	var result generation
	var pre Preflight
	var err error
	if jsonMode {
		messages = jsonMessages(messages)
	}
	payload := map[string]any{"model": setting.Model, "reasoning": map[string]string{"effort": setting.Reasoning}, "instructions": instructions, "input": messages, "store": false, "stream": true}
	if jsonMode {
		payload["text"] = map[string]any{"format": map[string]string{"type": "json_object"}}
	}
	serialized := canonical(payload)
	hash := sha256.Sum256([]byte(user + "\x00" + serialized))
	fingerprint := hex.EncodeToString(hash[:])
	checkpoint := ""
	if logicalID != "" {
		idHash := sha256.Sum256([]byte(user + "\x00" + logicalID + "\x00" + fingerprint))
		checkpoint = hex.EncodeToString(idHash[:])
		var encrypted []byte
		err = s.DB.Reader().QueryRowContext(ctx, `SELECT content FROM ai_checkpoints WHERE id=$1 AND user_id=$2`, checkpoint, user).Scan(&encrypted)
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
	p, err := s.profile(ctx, user, setting)
	if err != nil {
		return result, Preflight{}, err
	}
	pre, err = s.count(ctx, user, setting, instructions, messages, p)
	if err != nil {
		return result, pre, err
	}
	if !pre.Allowed {
		return result, pre, failure("request_exceeds_model_token_budget", 422)
	}
	access, err := s.access(ctx, user)
	if err != nil {
		return result, pre, err
	}
	if checkpoint != "" {
		r, e := s.DB.Writer().ExecContext(ctx, `INSERT INTO ai_checkpoints(id,user_id,fingerprint,configuration,model,created_at) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, checkpoint, user, fingerprint, canonical(setting), setting.Model, time.Now().UnixMilli())
		if e != nil {
			return result, pre, e
		}
		n, _ := r.RowsAffected()
		if n != 1 {
			return result, pre, failure("request_already_running", 409)
		}
	}
	clear := func() {
		if checkpoint != "" {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_, _ = s.DB.Writer().ExecContext(cleanup, `DELETE FROM ai_checkpoints WHERE id=$1 AND content IS NULL`, checkpoint)
		}
	}
	requestTimeout := 5 * time.Minute
	client := s.HTTP
	if logicalID != "" {
		// Checkpointed learning jobs can produce complete document batches. A
		// chat-length deadline must not cut off a healthy background response.
		requestTimeout = backgroundRequestTimeout
		copy := *s.HTTP
		copy.Timeout = requestTimeout
		client = &copy
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", s.APIURL+"/responses", strings.NewReader(serialized))
	if err != nil {
		clear()
		return result, pre, err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	resp, err := client.Do(req)
	if err != nil {
		return result, pre, failure("request_outcome_unknown", 409)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		clear()
		return result, pre, providerError(resp)
	}
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, 32<<20))
	scanner.Buffer(make([]byte, 65536), 4<<20)
	var text strings.Builder
	completed := false
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var event struct {
			Type     string         `json:"type"`
			Code     string         `json:"code"`
			Error    *streamProblem `json:"error"`
			Delta    string         `json:"delta"`
			Response struct {
				Status string         `json:"status"`
				Error  *streamProblem `json:"error"`
				Model  string         `json:"model"`
				Usage  struct {
					Input  int `json:"input_tokens"`
					Output int `json:"output_tokens"`
				} `json:"usage"`
				Output []struct {
					Content []struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"content"`
				} `json:"output"`
			} `json:"response"`
		}
		if json.Unmarshal([]byte(data), &event) != nil {
			return result, pre, failure("invalid_provider_stream", 503)
		}
		switch event.Type {
		case "response.output_text.delta":
			text.WriteString(event.Delta)
			if onDelta != nil {
				if err = onDelta(event.Delta); err != nil {
					return result, pre, err
				}
			}
		case "response.failed", "error":
			clear()
			problem := event.Error
			if event.Response.Error != nil {
				problem = event.Response.Error
			}
			return result, pre, streamError(event.Code, problem)
		case "response.incomplete":
			clear()
			return result, pre, failure("incomplete_generation", 422)
		case "response.completed":
			if event.Response.Status != "completed" {
				clear()
				return result, pre, failure("incomplete_generation", 422)
			}
			completed = true
			result.Model = event.Response.Model
			result.Input = event.Response.Usage.Input
			result.Output = event.Response.Usage.Output
			if text.Len() == 0 {
				for _, out := range event.Response.Output {
					for _, c := range out.Content {
						if c.Type == "output_text" {
							text.WriteString(c.Text)
						}
					}
				}
			}
		}
	}
	if scanner.Err() != nil || !completed {
		return result, pre, failure("request_outcome_unknown", 409)
	}
	result.Text = text.String()
	if result.Model == "" {
		result.Model = setting.Model
	}
	if result.Text == "" {
		clear()
		return result, pre, failure("empty_generation", 422)
	}
	if jsonMode && !json.Valid([]byte(result.Text)) {
		clear()
		return result, pre, failure("invalid_generation_json", 422)
	}
	if checkpoint != "" {
		encrypted, e := s.encrypt(user, result)
		if e != nil {
			return result, pre, e
		}
		commitCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		_, err = s.DB.Writer().ExecContext(commitCtx, `UPDATE ai_checkpoints SET content=$1,input_tokens=$2,output_tokens=$3,completed_at=$4 WHERE id=$5`, encrypted, result.Input, result.Output, time.Now().UnixMilli(), checkpoint)
	}
	return result, pre, err
}
func (s *Service) GenerateJSON(ctx context.Context, r taskruntime.JSONRequest) ([]byte, taskruntime.Usage, error) {
	r = taskruntime.ApplyInvocation(ctx, r)
	setting, err := s.Configuration(ctx, r.TenantID, r.Purpose)
	if err != nil {
		return nil, taskruntime.Usage{}, err
	}
	if j := jobs.CurrentJob(ctx); j != nil {
		var saved string
		if err = s.DB.Reader().QueryRowContext(ctx, `SELECT ai_configuration FROM jobs WHERE id=$1`, j.ID).Scan(&saved); err != nil {
			return nil, taskruntime.Usage{}, err
		}
		if saved != "" {
			if err = json.Unmarshal([]byte(saved), &setting); err != nil {
				return nil, taskruntime.Usage{}, err
			}
		}
	}
	// The task model is routing metadata only; per-user settings are authoritative.
	logical := r.JobID + ":" + r.OperationID + ":" + r.Purpose + ":" + canonical(r.CallIndex)
	out, _, err := s.complete(ctx, r.TenantID, setting, r.System, []Message{{Role: "user", Content: r.User}}, logical, true, nil)
	if err == nil && r.Purpose == "extract_note" && r.CallIndex != 100 {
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
	return []byte(out.Text), taskruntime.Usage{SelectedModel: setting.Model, Reasoning: setting.Reasoning, PromptVersion: learning.TaskVersion, Model: out.Model, InputTokens: out.Input, OutputTokens: out.Output}, err
}
