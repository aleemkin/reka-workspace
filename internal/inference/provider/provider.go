// Package provider defines the language model port used by learning tasks.
package provider

import (
	"context"
	"errors"

	"github.com/aleemkin/reka/internal/contracts/invocation"
)

// Provider generates one structured JSON response per call.
type Provider interface {
	GenerateContent(context.Context, GenerateRequest) (*GenerateResponse, error)
}

type Identity = invocation.Identity
type GenerateRequest = invocation.GenerateRequest
type GenerateResponse = invocation.GenerateResponse

// ErrIdentityRequired rejects calls that cannot be attributed to a tenant.
var ErrIdentityRequired = errors.New("tenant identity is required")

// ErrInvalidLimits rejects out-of-range generation settings.
var ErrInvalidLimits = invocation.ErrInvalidLimits
