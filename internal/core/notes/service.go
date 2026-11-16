// Package notes owns note publishing, revisions, extraction, and reconciliation.
package notes

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"

	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/store"
)

// Service orchestrates note syncing, diff calculation, note revisions,
// and async job scheduling for plain-text or Markdown documents.
type Service struct {
	AdmitNote func(context.Context, string, string, string, string) error
	store     *store.Store
	jobQueue  *jobs.JobQueue
	idGen     model.IDGen
	clock     model.Clock
	logger    *slog.Logger
}

// NewService constructs note publishing from its store and runtime dependencies.
func NewService(st *store.Store, jobQueue *jobs.JobQueue, idGen model.IDGen, clock model.Clock, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{store: st, jobQueue: jobQueue, idGen: idGen, clock: clock, logger: logger}
}

// withVaultWrite binds every read and write to one tenant-authorized transaction.
func (s *Service) withVaultWrite(ctx context.Context, vaultID string, fn func(*Service) error) error {
	if _, err := identity.Require(ctx); err != nil {
		return err
	}
	return s.store.WriteTx(ctx, func(tx *store.Store) error {
		scoped := *s
		scoped.store = tx
		if err := scoped.store.Vaults().LockVault(ctx, vaultID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return identity.ErrNotFound
			}
			return err
		}
		if err := identity.AuthorizeVault(ctx, scoped.store.Vaults(), vaultID); err != nil {
			return err
		}
		return fn(&scoped)
	})
}
