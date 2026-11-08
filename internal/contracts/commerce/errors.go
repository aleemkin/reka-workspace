package commerce

import (
	"context"
	"errors"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
)

var reasons = map[string]error{
	"invalid_request": ErrInvalidRequest, "payments_unavailable": ErrPaymentsUnavailable,
	"billing_required": ErrBillingRequired, "conflict": ErrConflict,
	"not_found": ErrNotFound, "suspended": ErrSuspended, "paused": ErrRecoveryPaused,
	"unknown_call": ErrUnknownCall, "claim_lost": ErrClaimLost,
	"invalid_usage": ErrInvalidUsage, "input_limit": ErrInputLimit,
}

type RetryError struct{ At time.Time }

func (e *RetryError) Error() string      { return "no Workers AI capacity available" }
func (e *RetryError) RetryAt() time.Time { return e.At }

// EncodeError keeps business reasons typed and excludes internal error text.
func EncodeError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return status.FromContextError(err).Err()
	}
	var retry interface{ RetryAt() time.Time }
	if errors.As(err, &retry) {
		s, _ := status.New(codes.ResourceExhausted, "quota exhausted").WithDetails(&errdetails.RetryInfo{RetryDelay: durationpb.New(max(time.Until(retry.RetryAt()), 0))})
		return s.Err()
	}
	for reason, target := range reasons {
		if errors.Is(err, target) {
			code := codes.FailedPrecondition
			if target == ErrInvalidRequest || target == ErrInvalidUsage || target == ErrInputLimit {
				code = codes.InvalidArgument
			}
			if target == ErrPaymentsUnavailable {
				code = codes.Unavailable
			}
			if target == ErrNotFound {
				code = codes.NotFound
			}
			if target == ErrConflict || target == ErrClaimLost {
				code = codes.Aborted
			}
			s, _ := status.New(code, reason).WithDetails(&errdetails.ErrorInfo{Reason: reason, Domain: "reka.commerce"})
			return s.Err()
		}
	}
	switch status.Code(err) {
	case codes.InvalidArgument, codes.PermissionDenied, codes.FailedPrecondition:
		return err
	}
	return status.Error(codes.Internal, "service operation failed")
}

func DecodeError(err error) error {
	if err == nil {
		return nil
	}
	switch status.Code(err) {
	case codes.Canceled:
		return context.Canceled
	case codes.DeadlineExceeded:
		return context.DeadlineExceeded
	}
	for _, detail := range status.Convert(err).Details() {
		switch d := detail.(type) {
		case *errdetails.ErrorInfo:
			if d.Domain == "reka.commerce" {
				if reason, ok := reasons[d.Reason]; ok {
					return reason
				}
			}
		case *errdetails.RetryInfo:
			return &RetryError{At: time.Now().Add(d.RetryDelay.AsDuration())}
		}
	}
	return err
}
