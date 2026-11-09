// Package transport defines the values shared by the AI protocol clients.
package transport

import (
	"errors"
	"fmt"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Result struct {
	Text   string `json:"text"`
	Model  string `json:"model"`
	Input  int    `json:"input_tokens"`
	Output int    `json:"output_tokens"`
}

type Profile struct {
	ContextTokens int      `json:"context_tokens"`
	OutputTokens  int      `json:"max_output_tokens"`
	Tokenizer     string   `json:"tokenizer"`
	Reasoning     []string `json:"reasoning_levels"`
	Version       string   `json:"profile_version"`
}

var (
	ErrUnknownOutcome = errors.New("generation outcome unknown")
	ErrIncomplete     = errors.New("incomplete generation")
	ErrUnavailable    = errors.New("provider unavailable")
)

type HTTPError struct{ Status int }

func (e *HTTPError) Error() string { return fmt.Sprintf("provider HTTP status %d", e.Status) }

type StreamError struct{ Code, Type string }

func (e *StreamError) Error() string {
	if e.Code != "" {
		return e.Code
	}
	return e.Type
}
