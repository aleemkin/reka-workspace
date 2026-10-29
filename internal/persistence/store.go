package store

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"

	auth "github.com/aleemkin/reka/internal/auth/postgres"
	learningdb "github.com/aleemkin/reka/internal/knowledge/learning/postgres"
	knowledge "github.com/aleemkin/reka/internal/knowledge/notes/postgres"
	vaultdb "github.com/aleemkin/reka/internal/knowledge/vault/postgres"
	system "github.com/aleemkin/reka/internal/platform/jobs/postgres"
	"github.com/aleemkin/reka/internal/platform/postgres"
	"github.com/aleemkin/reka/internal/platform/postgres/db"
	practicerepo "github.com/aleemkin/reka/internal/practice/postgres"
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
func (s *Store) Vaults() *vaultdb.VaultRepo { return vaultdb.NewVaultRepo(s.database).WithTx(s.tx) }
func (s *Store) Notes() *knowledge.NoteRepo { return knowledge.NewNoteRepo(s.database).WithTx(s.tx) }
func (s *Store) Concepts() *learningdb.ConceptRepo {
	return learningdb.NewConceptRepo(s.database).WithTx(s.tx)
}
func (s *Store) Schedules() *practicerepo.ScheduleRepo {
	return practicerepo.NewScheduleRepo(s.database).WithTx(s.tx)
}
func (s *Store) Questions() *learningdb.QuestionRepo {
	return learningdb.NewQuestionRepo(s.database).WithTx(s.tx)
}
func (s *Store) Attempts() *practicerepo.AttemptRepo {
	return practicerepo.NewAttemptRepo(s.database).WithTx(s.tx)
}
func (s *Store) Evaluations() *practicerepo.EvaluationRepo {
	return practicerepo.NewEvaluationRepo(s.database).WithTx(s.tx)
}
func (s *Store) ReviewLogs() *practicerepo.ReviewLogRepo {
	return practicerepo.NewReviewLogRepo(s.database).WithTx(s.tx)
}
func (s *Store) Practice() *practicerepo.PracticeRepo {
	return practicerepo.NewPracticeRepo(s.database).WithTx(s.tx)
}
func (s *Store) Jobs() *system.JobRepo { return system.NewJobRepo(s.database).WithTx(s.tx) }
func (s *Store) Flags() *practicerepo.FlagRepo {
	return practicerepo.NewFlagRepo(s.database).WithTx(s.tx)
}
func (s *Store) Auth() *auth.AuthRepo { return auth.NewAuthRepo(s.database).WithTx(s.tx) }
func (s *Store) DB() db.Database      { return s.database }
func (s *Store) Tx() db.DBTX          { return db.Bind(s.tx) }
func (s *Store) WriteTx(ctx context.Context, fn func(*Store) error) error {
	return s.database.WriteTx(ctx, func(tx *sql.Tx) error { return fn(&Store{database: s.database, tx: tx}) })
}
func (s *Store) ReadTx(ctx context.Context, fn func(*Store) error) error {
	return s.database.ReadTx(ctx, func(tx *sql.Tx) error { return fn(&Store{database: s.database, tx: tx}) })
}
