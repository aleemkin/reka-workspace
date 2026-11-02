package provider

import (
	"context"
	"github.com/aleemkin/reka-contracts/invocation"
)

type Provider interface {
	GenerateContent(context.Context, GenerateRequest) (*GenerateResponse, error)
	Close() error
}
type Identity = invocation.Identity
type GenerateRequest = invocation.GenerateRequest
type GenerateResponse = invocation.GenerateResponse
