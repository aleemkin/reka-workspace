// Package notes coordinates markdown note lifecycle, CouchDB sync ingestion, and concept extraction.
package notes

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"

	"github.com/aleemkin/reka/internal/auth/identity"
	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/platform/jobs"
)

// Service coordinates note persistence, change feeds, and extraction jobs.
type Service struct {
	store    *store.Store
	jobQueue *jobs.JobQueue
	idGen    model.IDGen
	clock    model.Clock
	logger   *slog.Logger
}

// NewService constructs a new notes management service.
func NewService(st *store.Store, jobQueue *jobs.JobQueue, idGen model.IDGen, clock model.Clock, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{store: st, jobQueue: jobQueue, idGen: idGen, clock: clock, logger: logger}
}

// withVaultWrite executes a transactional write with an advisory lock on the target vault.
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
