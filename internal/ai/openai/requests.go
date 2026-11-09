package openai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/aleemkin/reka/internal/ai/transport"
)

type Model struct {
	Slug          string             `json:"slug"`
	Name          string             `json:"display_name"`
	Visibility    string             `json:"visibility"`
	ContextWindow int                `json:"context_window"`
	MaxOutput     int                `json:"max_output_tokens"`
	Profile       *transport.Profile `json:"capabilities"`
}

func ListModels(ctx context.Context, client *http.Client, endpoint, access string) ([]Model, error) {
	var response struct {
		Models []Model `json:"models"`
	}
	err := doJSON(ctx, client, http.MethodGet, endpoint+"/models", access, nil, &response)
	return response.Models, err
}

func CountInputTokens(ctx context.Context, client *http.Client, endpoint, access, model, instructions string, messages []transport.Message) (int, error) {
	var response struct {
		InputTokens int `json:"input_tokens"`
	}
	body := map[string]any{"model": model, "instructions": instructions, "input": messages}
	err := doJSON(ctx, client, http.MethodPost, endpoint+"/responses/input_tokens", access, body, &response)
	return response.InputTokens, err
}

func doJSON(ctx context.Context, client *http.Client, method, url, token string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return transport.ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &transport.HTTPError{Status: resp.StatusCode}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out)
}
