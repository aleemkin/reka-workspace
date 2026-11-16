// Package sync orchestrates note synchronization, manifest diffing, file mutations, and note lifecycle.
package sync

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"

	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/store"
	"github.com/aleemkin/reka/internal/core/store/db"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
)

// Service orchestrates note syncing, diff calculation, note revisions,
// and async job scheduling for plain-text or Markdown documents.
type Service struct {
	AdmitNote func(context.Context, string, string, string, string) error
	db        db.Database
	vaultRepo *knowledge.VaultRepo
	noteRepo  *knowledge.NoteRepo
	jobQueue  *jobs.JobQueue
	idGen     model.IDGen
	clock     model.Clock
	logger    *slog.Logger
	tx        *sql.Tx
}

// NewService constructs the sync service from its store and runtime dependencies.
func NewService(st *store.Store, jobQueue *jobs.JobQueue, idGen model.IDGen, clock model.Clock, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		db:        st.DB(),
		vaultRepo: st.Vaults(),
		noteRepo:  st.Notes(),
		jobQueue:  jobQueue,
		idGen:     idGen,
		clock:     clock,
		logger:    logger,
	}
}

// withVaultWrite binds every read and write to one tenant-authorized transaction.
func (s *Service) withVaultWrite(ctx context.Context, vaultID string, fn func(*Service) error) error {
	if _, err := identity.Require(ctx); err != nil {
		return err
	}
	return s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		scoped := *s
		scoped.tx = tx
		scoped.vaultRepo = s.vaultRepo.WithTx(tx)
		scoped.noteRepo = s.noteRepo.WithTx(tx)
		if err := scoped.vaultRepo.LockVault(ctx, vaultID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return identity.ErrNotFound
			}
			return err
		}
		if err := identity.AuthorizeVault(ctx, scoped.vaultRepo, vaultID); err != nil {
			return err
		}
		return fn(&scoped)
	})
}
