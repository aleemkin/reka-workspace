// Package sync orchestrates note synchronization, manifest diffing, file mutations, and card lifecycle.
package sync

import (
	"context"
	"database/sql"
	"errors"
	"github.com/aleemkin/reka-core/internal/identity"
	"log/slog"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
)

// Service orchestrates note syncing, diff calculation, card revisions,
// and async job scheduling for Obsidian / Markdown notes.
type Service struct {
	db        db.Database
	vaultRepo *knowledge.VaultRepo
	cardRepo  *knowledge.CardRepo
	jobQueue  *jobs.JobQueue
	idGen     model.IDGen
	clock     model.Clock
	logger    *slog.Logger
	tx        *sql.Tx
}

// Storage defines the persistence methods required by the sync service.
type Storage interface {
	// DB returns the underlying PostgreSQL database handle.
	DB() db.Database

	// Vaults returns the repository managing knowledge vaults.
	Vaults() *knowledge.VaultRepo

	// Cards returns the repository managing card notes and revision history.
	Cards() *knowledge.CardRepo
}

// NewFromStore constructs a sync Service from a unified Store and runtime dependencies.
func NewFromStore(
	st Storage,
	jobQueue *jobs.JobQueue,
	idGen model.IDGen,
	clock model.Clock,
	logger *slog.Logger,
) *Service {
	return NewService(st.DB(), st.Vaults(), st.Cards(), jobQueue, idGen, clock, logger)
}

// NewService creates a new Service instance from individual components.
func NewService(
	db db.Database,
	vaultRepo *knowledge.VaultRepo,
	cardRepo *knowledge.CardRepo,
	jobQueue *jobs.JobQueue,
	idGen model.IDGen,
	clock model.Clock,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		db:        db,
		vaultRepo: vaultRepo,
		cardRepo:  cardRepo,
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
		scoped.cardRepo = s.cardRepo.WithTx(tx)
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
