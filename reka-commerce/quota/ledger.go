package quota

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-platform/schema"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// Ledger owns durable project/model quota reservations and per-upstream attempts.
// An invocation starts as unknown and stays unknown when execution is interrupted.
// This is independent of sampled telemetry and never stores prompt or response text.
type Ledger struct {
	db       *sql.DB
	limits   Limits
	commerce *commerce.Engine
}

type Limits struct {
	RPM, TPM, RPD, TPD int
	ProjectModels      map[string]map[string]ModelLimits
	Models             map[string]ModelLimits
	MaxConnections     int
}

type ModelLimits struct {
	RPM int `json:"rpm"`
	TPM int `json:"tpm"`
	RPD int `json:"rpd"`
	TPD int `json:"tpd"`
}

type QuotaError struct{ At time.Time }

func (e *QuotaError) Error() string { return "provider project quota exhausted" }

func (e *QuotaError) RetryAt() time.Time { return e.At }

func OpenLedger(ctx context.Context, dsn string, limits Limits) (*Ledger, error) {
	if limits.RPM <= 0 || limits.RPM > 60000 || limits.TPM < 0 || limits.RPD < 0 || limits.TPD < 0 {
		return nil, errors.New("invalid project quota limits")
	}
	for _, x := range limits.Models {
		if x.RPM <= 0 || x.RPM > 60000 || x.TPM < 0 || x.RPD < 0 || x.TPD < 0 {
			return nil, errors.New("invalid per-model quota limits")
		}
	}
	for project, models := range limits.ProjectModels {
		if strings.TrimSpace(project) == "" {
			return nil, errors.New("invalid quota project")
		}
		for _, x := range models {
			if x.RPM <= 0 || x.RPM > 60000 || x.TPM < 0 || x.RPD < 0 || x.TPD < 0 {
				return nil, errors.New("invalid project model quota limits")
			}
		}
	}
	pg := strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://")
	if !pg {
		return nil, errors.New("quota ledger requires PostgreSQL")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	ledger := &Ledger{db: db, limits: limits}

	connections := limits.MaxConnections
	if connections == 0 {
		connections = 4
	}
	if connections < 1 || connections > 100 {
		db.Close()
		return nil, errors.New("LLM database connections must be 1..100")
	}
	db.SetMaxOpenConns(connections)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	if err = schema.Require(ctx, db, "llm_sidecar_schema_migrations", SchemaVersion); err != nil {
		db.Close()
		return nil, err
	}
	return ledger, nil
}

func (ledger *Ledger) Close() error { return ledger.db.Close() }

func (ledger *Ledger) bind(query string) string {

	var b strings.Builder
	n := 0
	for _, r := range query {
		if r == '?' {
			n++
			fmt.Fprintf(&b, "$%d", n)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ConfigureCommerce shares this pool and transactions with the monetary ledger.
func (ledger *Ledger) ConfigureCommerce(ctx context.Context, cfg commerce.Config) error {
	e, err := commerce.New(ctx, ledger.db, cfg)
	if err != nil {
		return err
	}
	ledger.commerce = e
	return nil
}

func (ledger *Ledger) Commerce() *commerce.Engine { return ledger.commerce }

func (ledger *Ledger) limitsFor(model string) Limits {
	if x, ok := ledger.limits.Models[model]; ok {
		return Limits{RPM: x.RPM, TPM: x.TPM, RPD: x.RPD, TPD: x.TPD}
	}
	return ledger.limits
}

func (ledger *Ledger) DB() *sql.DB { return ledger.db }

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (ledger *Ledger) limitsForProject(project, model string) Limits {
	if x, ok := ledger.limits.ProjectModels[project][model]; ok {
		return Limits{RPM: x.RPM, TPM: x.TPM, RPD: x.RPD, TPD: x.TPD}
	}
	return ledger.limitsFor(model)
}
