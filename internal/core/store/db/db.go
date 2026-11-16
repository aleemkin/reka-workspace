// Package db defines the PostgreSQL storage boundary.
package db

import (
	"context"
	"database/sql"

	"github.com/aleemkin/reka/internal/platform/telemetry"
	"gorm.io/gorm"
)

// DBTX is implemented by database/sql pools and transactions.
type DBTX interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	PrepareContext(context.Context, string) (*sql.Stmt, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Database owns the shared pool, GORM handle, migrations and transaction lifetimes.
type Database interface {
	ORM() *gorm.DB
	Reader() *sql.DB
	Writer() *sql.DB
	WriteTx(context.Context, func(*sql.Tx) error) error
	ReadTx(context.Context, func(*sql.Tx) error) error
	Migrate() error
	Close() error
}

// bound executes explicit SQL using GORM's parameter builder on the caller's
// pool/transaction. No SQL values are logged and no extra connections are opened.
type bound struct {
	executor DBTX
	builder  *gorm.DB
}

func Bind(executor DBTX) DBTX {
	if executor == nil {
		return nil
	}
	if existing, ok := executor.(*bound); ok {
		return existing
	}
	builder, err := OpenORM(executor)
	// With an existing connection and automatic ping disabled, an error here is
	// a programming/configuration error, never database availability.
	if err != nil {
		panic(err)
	}
	return &bound{executor: executor, builder: builder}
}
func (b *bound) parameters(ctx context.Context, query string, args []any) (string, []any) {
	stmt := b.builder.WithContext(ctx).Raw(query, args...).Statement
	return stmt.SQL.String(), stmt.Vars
}
func (b *bound) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	ctx, finish := telemetry.Start(ctx, "db.exec")
	query, args = b.parameters(ctx, query, args)
	result, err := b.executor.ExecContext(ctx, query, args...)
	finish(err)
	return result, err
}

// PrepareContext accepts native PostgreSQL placeholders; GORM handles ordinary
// ORM/raw-query parameters without prepared SQL translation.
func (b *bound) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return b.executor.PrepareContext(ctx, query)
}
func (b *bound) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	ctx, finish := telemetry.Start(ctx, "db.query")
	query, args = b.parameters(ctx, query, args)
	rows, err := b.executor.QueryContext(ctx, query, args...)
	finish(err)
	return rows, err
}
func (b *bound) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	ctx, finish := telemetry.Start(ctx, "db.query_row")
	query, args = b.parameters(ctx, query, args)
	row := b.executor.QueryRowContext(ctx, query, args...)
	finish(row.Err())
	return row
}
