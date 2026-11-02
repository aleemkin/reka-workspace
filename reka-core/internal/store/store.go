// Package store provides the central storage abstraction, unit-of-work transaction management,
// and cohesive access to strongly-typed domain repositories for PostgreSQL persistence.
package store

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"

	"github.com/aleemkin/reka-core/internal/store/auth"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/postgres"
	"github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/system"
)

// Store defines the high-level interface for persistence operations and transaction management.
type Store interface {
	// Vaults returns the repository managing obsidian knowledge vaults and settings.
	Vaults() *knowledge.VaultRepo

	// Cards returns the repository managing markdown notes and revision snapshots.
	Cards() *knowledge.CardRepo

	// Notes is an alias for Cards returning the note repository.
	Notes() *knowledge.NoteRepo

	// Concepts returns the repository managing atomic concepts and FSRS memory schedules.
	Concepts() *cognitive.ConceptRepo

	// Questions returns the repository managing conversational prompts and rubrics.
	Questions() *curriculum.QuestionRepo

	// Prompts is an alias for Questions returning the question repository.
	Prompts() *curriculum.PromptRepo

	// Attempts returns the repository managing learner practice attempts and audio takes.
	Attempts() *practice.AttemptRepo

	// Evaluations returns the repository managing LLM judge verdicts and rubric evidence.
	Evaluations() *practice.EvaluationRepo

	// ReviewLogs returns the repository managing immutable spaced repetition review audit logs.
	ReviewLogs() *practice.ReviewLogRepo

	// Practice returns the repository managing practice queue leasing and candidate ranking.
	Practice() *practice.PracticeRepo

	// Jobs returns the repository managing durable background jobs and worker leases.
	Jobs() *system.JobRepo

	// Flags returns the repository managing review flags and misconception reports.
	Flags() *system.FlagRepo

	// Auth returns the repository managing users, session/API tokens, and OAuth states.
	Auth() *auth.AuthRepo

	// WriteTx executes fn within a PostgreSQL write transaction.
	WriteTx(ctx context.Context, fn func(tx TxStore) error) error

	// ReadTx executes fn within a non-blocking read-only transaction on the reader pool.
	ReadTx(ctx context.Context, fn func(tx TxStore) error) error

	// DB returns the underlying PostgreSQL database handle.
	DB() db.Database

	// Migrate executes all pending schema migrations sequentially.
	Migrate() error

	// Close closes both the writer and reader database connection pools.
	Close() error
}

// TxStore exposes transactional repositories within a WriteTx or ReadTx closure.
// All repository methods invoked on a TxStore are guaranteed to execute on the
// active transaction, avoiding connection starvation from acquiring additional connections.
type TxStore interface {
	// Vaults returns the transactional vault repository.
	Vaults() *knowledge.VaultRepo

	// Cards returns the transactional card and revision repository.
	Cards() *knowledge.CardRepo

	// Notes is an alias for Cards returning the transactional note repository.
	Notes() *knowledge.NoteRepo

	// Concepts returns the transactional concept and memory schedule repository.
	Concepts() *cognitive.ConceptRepo

	// Questions returns the transactional question and prompt repository.
	Questions() *curriculum.QuestionRepo

	// Prompts is an alias for Questions returning the transactional prompt repository.
	Prompts() *curriculum.PromptRepo

	// Attempts returns the transactional attempt and audio take repository.
	Attempts() *practice.AttemptRepo

	// Evaluations returns the transactional evaluation repository.
	Evaluations() *practice.EvaluationRepo

	// ReviewLogs returns the transactional review log repository.
	ReviewLogs() *practice.ReviewLogRepo

	// Practice returns the transactional practice candidate and lease repository.
	Practice() *practice.PracticeRepo

	// Jobs returns the transactional durable job repository.
	Jobs() *system.JobRepo

	// Flags returns the transactional flag repository.
	Flags() *system.FlagRepo

	// Auth returns the transactional auth repository.
	Auth() *auth.AuthRepo

	// Tx returns the active transaction handle conforming to db.DBTX.
	Tx() db.DBTX
}

type storeImpl struct {
	db          db.Database
	vaults      *knowledge.VaultRepo
	cards       *knowledge.CardRepo
	concepts    *cognitive.ConceptRepo
	questions   *curriculum.QuestionRepo
	attempts    *practice.AttemptRepo
	evaluations *practice.EvaluationRepo
	reviewLogs  *practice.ReviewLogRepo
	practice    *practice.PracticeRepo
	jobs        *system.JobRepo
	flags       *system.FlagRepo
	auth        *auth.AuthRepo
}

// New wraps an opened database in a unified Store abstraction.
func New(db db.Database) Store {
	return &storeImpl{
		db:          db,
		vaults:      knowledge.NewVaultRepo(db),
		cards:       knowledge.NewCardRepo(db),
		concepts:    cognitive.NewConceptRepo(db),
		questions:   curriculum.NewQuestionRepo(db),
		attempts:    practice.NewAttemptRepo(db),
		evaluations: practice.NewEvaluationRepo(db),
		reviewLogs:  practice.NewReviewLogRepo(db),
		practice:    practice.NewPracticeRepo(db),
		jobs:        system.NewJobRepo(db),
		flags:       system.NewFlagRepo(db),
		auth:        auth.NewAuthRepo(db),
	}
}

// Open opens PostgreSQL without changing the schema.
func Open(path string, logger *slog.Logger) (Store, error) {
	var opened db.Database
	var err error
	if strings.HasPrefix(path, "postgres://") || strings.HasPrefix(path, "postgresql://") {
		opened, err = postgres.Open(path, logger)
	} else {
		return nil, errors.New("PostgreSQL DATABASE_URL is required")
	}
	if err != nil {
		return nil, err
	}
	return New(opened), nil
}

// Vaults returns the underlying vault repository.
func (s *storeImpl) Vaults() *knowledge.VaultRepo { return s.vaults }

// Cards returns the underlying card and note repository.
func (s *storeImpl) Cards() *knowledge.CardRepo { return s.cards }

// Notes returns the underlying note repository.
func (s *storeImpl) Notes() *knowledge.NoteRepo { return s.cards }

// Concepts returns the underlying concept repository.
func (s *storeImpl) Concepts() *cognitive.ConceptRepo { return s.concepts }

// Questions returns the underlying question repository.
func (s *storeImpl) Questions() *curriculum.QuestionRepo { return s.questions }

// Prompts returns the underlying prompt repository.
func (s *storeImpl) Prompts() *curriculum.PromptRepo { return s.questions }

// Attempts returns the underlying attempt repository.
func (s *storeImpl) Attempts() *practice.AttemptRepo { return s.attempts }

// Evaluations returns the underlying evaluation repository.
func (s *storeImpl) Evaluations() *practice.EvaluationRepo { return s.evaluations }

// ReviewLogs returns the underlying review log repository.
func (s *storeImpl) ReviewLogs() *practice.ReviewLogRepo { return s.reviewLogs }

// Practice returns the underlying practice repository.
func (s *storeImpl) Practice() *practice.PracticeRepo { return s.practice }

// Jobs returns the underlying durable job repository.
func (s *storeImpl) Jobs() *system.JobRepo { return s.jobs }

// Flags returns the underlying flag repository.
func (s *storeImpl) Flags() *system.FlagRepo { return s.flags }

// Auth returns the underlying auth repository.
func (s *storeImpl) Auth() *auth.AuthRepo { return s.auth }

// DB returns the underlying PostgreSQL connection pool handle.
func (s *storeImpl) DB() db.Database { return s.db }

// Migrate applies all pending schema migrations sequentially.
func (s *storeImpl) Migrate() error {
	return s.db.Migrate()
}

// Close closes both writer and reader connection pools.
func (s *storeImpl) Close() error {
	return s.db.Close()
}

// WriteTx executes the provided callback fn within a PostgreSQL write transaction.
// All repositories accessible via tx are guaranteed to route writes to the active transaction.
func (s *storeImpl) WriteTx(ctx context.Context, fn func(tx TxStore) error) error {
	return s.db.WriteTx(ctx, func(sqlTx *sql.Tx) error {
		txStore := newTxStore(s, sqlTx)
		return fn(txStore)
	})
}

// ReadTx executes the provided callback fn within a non-blocking read-only transaction on the reader pool.
func (s *storeImpl) ReadTx(ctx context.Context, fn func(tx TxStore) error) error {
	return s.db.ReadTx(ctx, func(sqlTx *sql.Tx) error {
		txStore := newTxStore(s, sqlTx)
		return fn(txStore)
	})
}

type txStoreImpl struct {
	tx          db.DBTX
	vaults      *knowledge.VaultRepo
	cards       *knowledge.CardRepo
	concepts    *cognitive.ConceptRepo
	questions   *curriculum.QuestionRepo
	attempts    *practice.AttemptRepo
	evaluations *practice.EvaluationRepo
	reviewLogs  *practice.ReviewLogRepo
	practice    *practice.PracticeRepo
	jobs        *system.JobRepo
	flags       *system.FlagRepo
	auth        *auth.AuthRepo
}

func newTxStore(s *storeImpl, tx db.DBTX) TxStore {
	return &txStoreImpl{
		tx:          db.Bind(tx),
		vaults:      s.vaults.WithTx(tx),
		cards:       s.cards.WithTx(tx),
		concepts:    s.concepts.WithTx(tx),
		questions:   s.questions.WithTx(tx),
		attempts:    s.attempts.WithTx(tx),
		evaluations: s.evaluations.WithTx(tx),
		reviewLogs:  s.reviewLogs.WithTx(tx),
		practice:    s.practice.WithTx(tx),
		jobs:        s.jobs.WithTx(tx),
		flags:       s.flags.WithTx(tx),
		auth:        s.auth.WithTx(tx),
	}
}

// Vaults returns the transactional vault repository.
func (t *txStoreImpl) Vaults() *knowledge.VaultRepo { return t.vaults }

// Cards returns the transactional card repository.
func (t *txStoreImpl) Cards() *knowledge.CardRepo { return t.cards }

// Notes returns the transactional note repository.
func (t *txStoreImpl) Notes() *knowledge.NoteRepo { return t.cards }

// Concepts returns the transactional concept repository.
func (t *txStoreImpl) Concepts() *cognitive.ConceptRepo { return t.concepts }

// Questions returns the transactional question repository.
func (t *txStoreImpl) Questions() *curriculum.QuestionRepo { return t.questions }

// Prompts returns the transactional prompt repository.
func (t *txStoreImpl) Prompts() *curriculum.PromptRepo { return t.questions }

// Attempts returns the transactional attempt repository.
func (t *txStoreImpl) Attempts() *practice.AttemptRepo { return t.attempts }

// Evaluations returns the transactional evaluation repository.
func (t *txStoreImpl) Evaluations() *practice.EvaluationRepo { return t.evaluations }

// ReviewLogs returns the transactional review log repository.
func (t *txStoreImpl) ReviewLogs() *practice.ReviewLogRepo { return t.reviewLogs }

// Practice returns the transactional practice repository.
func (t *txStoreImpl) Practice() *practice.PracticeRepo { return t.practice }

// Jobs returns the transactional job repository.
func (t *txStoreImpl) Jobs() *system.JobRepo { return t.jobs }

// Flags returns the transactional flag repository.
func (t *txStoreImpl) Flags() *system.FlagRepo { return t.flags }

// Auth returns the transactional auth repository.
func (t *txStoreImpl) Auth() *auth.AuthRepo { return t.auth }

// Tx returns the active transactional DBTX handle.
func (t *txStoreImpl) Tx() db.DBTX { return t.tx }
