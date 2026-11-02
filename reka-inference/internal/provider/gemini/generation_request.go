package gemini

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/aleemkin/reka-inference/internal/provider"
	"google.golang.org/genai"
)

func generationConfig(request provider.GenerateRequest) *genai.GenerateContentConfig {
	config := &genai.GenerateContentConfig{
		ResponseMIMEType: "application/json",
		HTTPOptions:      &genai.HTTPOptions{RetryOptions: &genai.HTTPRetryOptions{Attempts: genai.Ptr(int32(1))}},
	}

	if request.SystemInstruction != "" {
		config.SystemInstruction = &genai.Content{
			Parts: []*genai.Part{
				{Text: request.SystemInstruction},
			},
		}
	}

	config.Temperature = &request.Temperature

	if request.MaxTokens > 0 {
		config.MaxOutputTokens = int32(request.MaxTokens)
	}

	return config
}

func identifyRequest(request *provider.GenerateRequest) {
	fingerprintBytes, _ := json.Marshal(struct {
		Model, System, Prompt, Schema, Tariff string
		Temperature                           float32
		MaxTokens                             int
	}{request.Model, request.SystemInstruction, request.Prompt, request.JSONSchema, request.TariffVersion, request.Temperature, request.MaxTokens})
	fingerprint := sha256.Sum256(fingerprintBytes)
	request.InputFingerprint = hex.EncodeToString(fingerprint[:])
	if request.LogicalCallID == "" && request.JobID != "" {
		request.LogicalCallID = request.JobID + "/" + request.Purpose
	}
}

// The pinned SDK rejects CountTokensConfig.SystemInstruction on the Developer
// API. Its supported body hook sends the API's complete generateContentRequest
// envelope instead, including precisely the steering and limits used to generate.
// https://ai.google.dev/api/tokens#request-body
func exactCountConfig(request provider.GenerateRequest, config *genai.GenerateContentConfig) *genai.CountTokensConfig {
	options := *config.HTTPOptions
	options.ExtrasRequestProvider = func(body map[string]any) map[string]any {
		generation := map[string]any{
			"model":    "models/" + strings.TrimPrefix(request.Model, "models/"),
			"contents": body["contents"],
			"generationConfig": map[string]any{
				"responseMimeType": config.ResponseMIMEType,
				"temperature":      request.Temperature,
				"maxOutputTokens":  request.MaxTokens,
			},
		}
		if config.SystemInstruction != nil {
			generation["systemInstruction"] = config.SystemInstruction
		}
		return map[string]any{"generateContentRequest": generation}
	}
	return &genai.CountTokensConfig{HTTPOptions: &options}
}
