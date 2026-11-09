package ai

import (
	"errors"
	"net/http"
	"time"

	"github.com/aleemkin/reka/internal/ai/transport"
)

func generationError(err error) error {
	var httpErr *transport.HTTPError
	var streamErr *transport.StreamError
	switch {
	case errors.As(err, &httpErr):
		return upstreamStatus(httpErr.Status)
	case errors.As(err, &streamErr):
		return streamError(streamErr.Error())
	case errors.Is(err, transport.ErrUnknownOutcome):
		return failure("request_outcome_unknown", 409)
	case errors.Is(err, transport.ErrIncomplete):
		return failure("incomplete_generation", 422)
	default:
		return err
	}
}

func streamError(code string) error {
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

func customProviderError(err error) error {
	var problem *Error
	if !errors.As(err, &problem) {
		return err
	}
	code, status := problem.Code, problem.Status
	switch code {
	case "chatgpt_reconnect_required":
		code = "custom_api_key_rejected"
	case "chatgpt_usage_limit":
		code = "custom_api_usage_limit"
	case "model_or_scope_unavailable", "model_request_rejected", "endpoint_unavailable":
		code, status = "custom_api_model_unavailable", 403
	}
	return &Error{Code: code, Status: status, After: problem.After}
}

func upstreamStatus(status int) error {
	if status == http.StatusPaymentRequired {
		return failure("custom_api_usage_limit", 429)
	}
	return providerError(status)
}

func providerRequestError(err error) error {
	var problem *transport.HTTPError
	switch {
	case errors.As(err, &problem):
		return providerError(problem.Status)
	case errors.Is(err, transport.ErrUnavailable):
		return failure("provider_unavailable", 503)
	default:
		return err
	}
}

func providerError(upstreamStatus int) error {
	code := "provider_unavailable"
	status := 503
	switch upstreamStatus {
	case 401:
		code = "chatgpt_reconnect_required"
		status = 409
	case 403:
		code = "model_or_scope_unavailable"
		status = 403
	case 429:
		code = "chatgpt_usage_limit"
		status = 429
	case 400:
		code = "model_request_rejected"
		status = 422
	case 404, 405:
		code = "endpoint_unavailable"
		status = 404
	}
	return &Error{Code: code, Status: status, After: time.Now().Add(5 * time.Minute)}
}
