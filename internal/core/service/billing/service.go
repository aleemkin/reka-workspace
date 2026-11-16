// Package billing adapts authenticated Core requests to local billing operations.
package billing

import (
	"context"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/store/db"
)

// Service owns browser-facing identity and job visibility. Payment workflows
// and all gateway credentials belong to Core.
type Service struct {
	Engine   commerce.Backend
	Database db.Database
}

var ErrInvalidRequest = commerce.ErrInvalidRequest
var ErrPaymentsUnavailable = commerce.ErrPaymentsUnavailable

func (s *Service) User(ctx context.Context) (string, error) {
	p, err := identity.Require(ctx)
	return p.UserID, err
}

func (s *Service) Checkout(ctx context.Context, key string, amount int64) (commerce.Checkout, error) {
	user, err := s.User(ctx)
	if err != nil {
		return commerce.Checkout{}, err
	}
	return s.Engine.Checkout(ctx, user, key, amount)
}
func (s *Service) Verify(ctx context.Context, id, payment, signature string) (commerce.Checkout, error) {
	return s.VerifyIdempotent(ctx, "browser:"+id+":"+payment, id, payment, signature)
}
func (s *Service) VerifyIdempotent(ctx context.Context, key, id, payment, signature string) (commerce.Checkout, error) {
	user, err := s.User(ctx)
	if err != nil {
		return commerce.Checkout{}, err
	}
	return s.Engine.VerifyCheckout(ctx, user, key, id, payment, signature)
}

// Webhook preserves the exact signed body bytes. Local billing verifies and parses them.
func (s *Service) Webhook(ctx context.Context, id string, body []byte, signature string) error {
	return s.Engine.ReceiveWebhook(ctx, id, body, signature)
}

func (s *Service) BlockedJobs(ctx context.Context, tenant string) ([]string, error) {
	out := []string{}
	user, err := s.User(ctx)
	if err != nil {
		return nil, err
	}
	if user != tenant {
		return nil, identity.ErrNotFound
	}
	if s.Database == nil {
		return out, nil
	}
	rows, e := db.Bind(s.Database.Reader()).QueryContext(ctx, `SELECT id,blocked_reason FROM jobs WHERE tenant_id=? AND blocked_reason<>'' ORDER BY created_at LIMIT 50`, tenant)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var id, reason string
		if e = rows.Scan(&id, &reason); e != nil {
			return nil, e
		}
		out = append(out, id+": "+reason)
	}
	return out, rows.Err()
}
