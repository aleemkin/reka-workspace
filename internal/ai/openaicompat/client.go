package openaicompat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/aleemkin/reka/internal/ai/transport"
)

type chatCompletionRequest struct {
	Model           string              `json:"model"`
	Messages        []transport.Message `json:"messages"`
	Stream          bool                `json:"stream"`
	StreamOptions   map[string]bool     `json:"stream_options"`
	MaxTokens       int                 `json:"max_tokens"`
	Thinking        map[string]string   `json:"thinking,omitempty"`
	ReasoningEffort string              `json:"reasoning_effort,omitempty"`
	ResponseFormat  map[string]string   `json:"response_format,omitempty"`
}

type chatCompletionChunk struct {
	Model   string `json:"model"`
	Choices []struct {
		Delta        transport.Message `json:"delta"`
		FinishReason string            `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		Input  int `json:"prompt_tokens"`
		Output int `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Code json.RawMessage `json:"code"`
		Type string          `json:"type"`
	} `json:"error"`
}

func Stream(ctx context.Context, client *http.Client, endpoint, provider, model, reasoning, key, instructions string, messages []transport.Message, maxTokens int, jsonMode bool, onDelta func(string) error) (transport.Result, error) {
	var result transport.Result
	system := instructions
	input := make([]transport.Message, 1, len(messages)+1)
	for _, message := range messages {
		if message.Role == "developer" {
			system += "\n\n" + message.Content
		} else {
			input = append(input, message)
		}
	}
	input[0] = transport.Message{Role: "system", Content: system}
	payload := chatCompletionRequest{
		Model: model, Messages: input, Stream: true,
		StreamOptions: map[string]bool{"include_usage": true},
		MaxTokens:     maxTokens,
	}
	if provider == "deepseek" {
		payload.Thinking = map[string]string{"type": "enabled"}
		if reasoning != "" && reasoning != "default" {
			payload.ReasoningEffort = reasoning
		}
		if jsonMode {
			payload.ResponseFormat = map[string]string{"type": "json_object"}
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return result, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return result, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	resp, err := client.Do(req)
	if err != nil {
		return result, transport.ErrUnknownOutcome
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result, &transport.HTTPError{Status: resp.StatusCode}
	}
	return ReadStream(resp.Body, onDelta)
}

func ReadStream(body io.Reader, onDelta func(string) error) (transport.Result, error) {
	const maxResponse = 32 << 20
	var result transport.Result
	var answer strings.Builder
	var event strings.Builder
	var finished bool
	scanner := bufio.NewScanner(io.LimitReader(body, maxResponse))
	scanner.Buffer(make([]byte, 4096), maxResponse)
	for scanner.Scan() {
		line := scanner.Text()
		if data, ok := strings.CutPrefix(line, "data:"); ok {
			if event.Len() > 0 {
				event.WriteByte('\n')
			}
			event.WriteString(strings.TrimPrefix(data, " "))
			continue
		}
		if line != "" || event.Len() == 0 {
			continue
		}
		data := strings.TrimSpace(event.String())
		event.Reset()
		if data == "[DONE]" {
			if !finished {
				return result, transport.ErrIncomplete
			}
			result.Text = answer.String()
			return result, nil
		}
		var chunk chatCompletionChunk
		if json.Unmarshal([]byte(data), &chunk) != nil {
			return result, transport.ErrUnknownOutcome
		}
		if chunk.Error != nil {
			var status int
			if json.Unmarshal(chunk.Error.Code, &status) == nil && status > 0 {
				return result, &transport.HTTPError{Status: status}
			}
			var code string
			_ = json.Unmarshal(chunk.Error.Code, &code)
			return result, &transport.StreamError{Type: chunk.Error.Type, Code: code}
		}
		if chunk.Model != "" {
			result.Model = chunk.Model
		}
		if chunk.Usage != nil {
			result.Input, result.Output = chunk.Usage.Input, chunk.Usage.Output
		}
		for _, choice := range chunk.Choices {
			switch choice.FinishReason {
			case "stop":
				finished = true
			case "":
			default:
				return result, transport.ErrIncomplete
			}
			if delta := choice.Delta.Content; delta != "" {
				answer.WriteString(delta)
				if onDelta != nil {
					if err := onDelta(delta); err != nil {
						return result, err
					}
				}
			}
		}
	}
	return result, transport.ErrUnknownOutcome
}
