package openai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/aleemkin/reka/internal/ai/transport"
	sdk "github.com/sashabaranov/go-openai"
)

// ResponsesRequest constructs the payload also used in checkpoint fingerprints.
func ResponsesRequest(model, reasoning, instructions string, messages []transport.Message, jsonMode bool) sdk.CreateResponseRequest {
	store := false
	payload := sdk.CreateResponseRequest{Model: model, Reasoning: &sdk.ResponseReasoning{Effort: reasoning}, Instructions: instructions, Input: messages, Store: &store, Stream: true}
	if jsonMode {
		payload.Text = &sdk.ResponseTextConfig{Format: &sdk.ResponseTextFormat{Type: "json_object"}}
	}
	return payload
}

func StreamResponses(ctx context.Context, client *http.Client, endpoint, access string, payload sdk.CreateResponseRequest, onDelta func(string) error) (transport.Result, error) {
	var result transport.Result
	api := NewResponsesClient(client, endpoint, access)
	stream, err := api.CreateResponseStream(ctx, payload)
	if err != nil {
		var apiError *sdk.APIError
		var requestError *sdk.RequestError
		if errors.As(err, &requestError) && requestError.HTTPStatusCode != 0 {
			return result, &transport.HTTPError{Status: requestError.HTTPStatusCode}
		}
		if errors.As(err, &apiError) {
			return result, &transport.HTTPError{Status: apiError.HTTPStatusCode}
		}
		return result, transport.ErrUnknownOutcome
	}
	defer stream.Close()
	var text strings.Builder
	completed := false
	for {
		event, recvErr := stream.Recv()
		if errors.Is(recvErr, io.EOF) {
			break
		}
		if recvErr != nil {
			var apiError *sdk.APIError
			if errors.As(recvErr, &apiError) {
				code, _ := apiError.Code.(string)
				return result, &transport.StreamError{Code: code, Type: apiError.Type}
			}
			return result, transport.ErrUnknownOutcome
		}
		switch event.Type {
		case sdk.ResponseStreamEventOutputTextDelta:
			if text.Len()+len(event.Delta) > 32<<20 {
				return result, transport.ErrUnknownOutcome
			}
			text.WriteString(event.Delta)
			if onDelta != nil {
				if err = onDelta(event.Delta); err != nil {
					return result, err
				}
			}
		case sdk.ResponseStreamEventFailed, sdk.ResponseStreamEventError:
			code := event.Code
			if event.Error != nil {
				code = event.Error.Code
			}
			if event.Response != nil && event.Response.Error != nil {
				code = event.Response.Error.Code
			}
			return result, &transport.StreamError{Code: code}
		case sdk.ResponseStreamEventIncomplete:
			return result, transport.ErrIncomplete
		case sdk.ResponseStreamEventCompleted:
			if event.Response == nil || event.Response.Status != "completed" {
				return result, transport.ErrIncomplete
			}
			completed = true
			result.Model = event.Response.Model
			if event.Response.Usage != nil {
				result.Input = event.Response.Usage.InputTokens
				result.Output = event.Response.Usage.OutputTokens
			}
			if text.Len() == 0 {
				fallback := event.Response.GetOutputText()
				text.WriteString(fallback)
				if onDelta != nil && fallback != "" {
					if err = onDelta(fallback); err != nil {
						return result, err
					}
				}
			}
		}
	}
	if !completed {
		return result, transport.ErrUnknownOutcome
	}
	result.Text = text.String()
	return result, nil
}
