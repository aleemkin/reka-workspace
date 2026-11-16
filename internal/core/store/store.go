// Package store binds domain queries to one PostgreSQL pool or transaction.
package store

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"

	"github.com/aleemkin/reka/internal/core/store/auth"
	"github.com/aleemkin/reka/internal/core/store/cognitive"
	"github.com/aleemkin/reka/internal/core/store/curriculum"
	"github.com/aleemkin/reka/internal/core/store/db"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	"github.com/aleemkin/reka/internal/core/store/postgres"
	"github.com/aleemkin/reka/internal/core/store/practice"
	"github.com/aleemkin/reka/internal/core/store/system"
)

type Store struct {
	database db.Database
	tx       db.DBTX
}

func New(database db.Database) *Store { return &Store{database: database} }
func Open(dsn string, logger *slog.Logger) (*Store, error) {
	if !strings.HasPrefix(dsn, "postgres://") && !strings.HasPrefix(dsn, "postgresql://") {
		return nil, errors.New("PostgreSQL DATABASE_URL is required")
	}
	database, err := postgres.Open(dsn, logger)
	if err != nil {
		return nil, err
	}
	return New(database), nil
}
func (s *Store) Vaults() *knowledge.VaultRepo { return knowledge.NewVaultRepo(s.database).WithTx(s.tx) }
func (s *Store) Notes() *knowledge.NoteRepo   { return knowledge.NewNoteRepo(s.database).WithTx(s.tx) }
func (s *Store) Concepts() *cognitive.ConceptRepo {
	return cognitive.NewConceptRepo(s.database).WithTx(s.tx)
}
func (s *Store) Questions() *curriculum.QuestionRepo {
	return curriculum.NewQuestionRepo(s.database).WithTx(s.tx)
}
func (s *Store) Attempts() *practice.AttemptRepo {
	return practice.NewAttemptRepo(s.database).WithTx(s.tx)
}
func (s *Store) Evaluations() *practice.EvaluationRepo {
	return practice.NewEvaluationRepo(s.database).WithTx(s.tx)
}
func (s *Store) ReviewLogs() *practice.ReviewLogRepo {
	return practice.NewReviewLogRepo(s.database).WithTx(s.tx)
}
func (s *Store) Practice() *practice.PracticeRepo {
	return practice.NewPracticeRepo(s.database).WithTx(s.tx)
}
func (s *Store) Jobs() *system.JobRepo   { return system.NewJobRepo(s.database).WithTx(s.tx) }
func (s *Store) Flags() *system.FlagRepo { return system.NewFlagRepo(s.database).WithTx(s.tx) }
func (s *Store) Auth() *auth.AuthRepo    { return auth.NewAuthRepo(s.database).WithTx(s.tx) }
func (s *Store) DB() db.Database         { return s.database }
func (s *Store) Tx() db.DBTX             { return db.Bind(s.tx) }
func (s *Store) WriteTx(ctx context.Context, fn func(*Store) error) error {
	return s.database.WriteTx(ctx, func(tx *sql.Tx) error { return fn(&Store{database: s.database, tx: tx}) })
}
func (s *Store) ReadTx(ctx context.Context, fn func(*Store) error) error {
	return s.database.ReadTx(ctx, func(tx *sql.Tx) error { return fn(&Store{database: s.database, tx: tx}) })
}
