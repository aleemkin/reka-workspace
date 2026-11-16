// Package postgres implements hosted storage using the pure-Go pgx SQL driver.
package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/aleemkin/reka/internal/core/store/db"
	"github.com/aleemkin/reka/internal/platform/telemetry"
	_ "github.com/jackc/pgx/v5/stdlib"
	"gorm.io/gorm"
)

type DB struct {
	pool   *sql.DB
	orm    *gorm.DB
	logger *slog.Logger
}

func Open(dsn string, logger *slog.Logger) (*DB, error) {
	if logger == nil {
		logger = slog.Default()
	}
	pool, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("opening PostgreSQL: %w", err)
	}
	pool.SetMaxOpenConns(16)
	pool.SetMaxIdleConns(4)
	pool.SetConnMaxIdleTime(5 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err = pool.PingContext(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connecting PostgreSQL: %w", err)
	}
	orm, err := db.OpenORM(pool)
	if err != nil {
		pool.Close()
		return nil, err
	}
	return &DB{pool: pool, orm: orm, logger: logger}, nil
}
func (d *DB) ORM() *gorm.DB   { return d.orm }
func (d *DB) Reader() *sql.DB { return d.pool }
func (d *DB) Writer() *sql.DB { return d.pool }
func (d *DB) Close() error    { return d.pool.Close() }
func (d *DB) WriteTx(ctx context.Context, fn func(*sql.Tx) error) error {
	return d.transaction(ctx, nil, fn)
}
func (d *DB) ReadTx(ctx context.Context, fn func(*sql.Tx) error) error {
	return d.transaction(ctx, &sql.TxOptions{ReadOnly: true}, fn)
}
func (d *DB) transaction(ctx context.Context, options *sql.TxOptions, fn func(*sql.Tx) error) (resultErr error) {
	name := "db.transaction.write"
	if options != nil && options.ReadOnly {
		name = "db.transaction.read"
	}
	ctx, finish := telemetry.Start(ctx, name)
	defer func() { finish(resultErr) }()
	tx, err := d.pool.BeginTx(ctx, options)
	if err != nil {
		return fmt.Errorf("begin PostgreSQL transaction: %w", err)
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

var _ db.Database = (*DB)(nil)
