package gemini

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"github.com/aleemkin/reka-contracts/commerce"
	"github.com/aleemkin/reka-inference/internal/provider"
	"github.com/aleemkin/reka-platform/transport"
	"time"
)

type QuotaError = commerce.RetryError

// Ledger is a database-free adapter to authoritative Commerce admission.
type Ledger struct{ commerce *commerce.Client }

func OpenRemoteLedger(ctx context.Context, target string) (*Ledger, error) {
	conn, err := transport.DialTimeout(target, 10*time.Second)
	if err != nil {
		return nil, err
	}
	client, err := commerce.NewClient(ctx, conn)
	if err != nil {
		conn.Close()
		return nil, err
	}
	return &Ledger{commerce: client}, nil
}
func (l *Ledger) Close() error { return l.commerce.Close() }
func (l *Ledger) Reserve(ctx context.Context, id, project string, req provider.GenerateRequest, attempt int, now time.Time) (time.Duration, error) {
	return l.commerce.QuotaReserve(ctx, id, project, req, attempt)
}
func (l *Ledger) Settle(ctx context.Context, id, outcome string, r *provider.GenerateResponse) error {
	return l.commerce.QuotaSettle(ctx, id, outcome, r)
}
func (l *Ledger) Cooldown(ctx context.Context, project, model string, until time.Time) error {
	return l.commerce.QuotaCooldown(ctx, project, model, until)
}
func (l *Ledger) forgetWaiter(ctx context.Context, project string, req provider.GenerateRequest) {
	_ = l.commerce.QuotaForgetWaiter(ctx, project, req)
}
func invocationID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
