package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/aleemkin/reka/internal/platform/postgres/db"
	"github.com/aleemkin/reka/internal/platform/telemetry"
	_ "github.com/jackc/pgx/v5/stdlib"
	"gorm.io/gorm"
)

type DB struct {
	pool         *sql.DB
	migrationDSN string
	orm          *gorm.DB
	logger       *slog.Logger
}

func Open(dsn string, logger *slog.Logger) (*DB, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return OpenContext(ctx, dsn, logger)
}

func OpenContext(ctx context.Context, dsn string, logger *slog.Logger) (*DB, error) {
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
	if err = pingWithRetry(ctx, pool); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connecting PostgreSQL: %w", err)
	}
	orm, err := db.OpenORM(pool)
	if err != nil {
		pool.Close()
		return nil, err
	}
	return &DB{pool: pool, orm: orm, logger: logger, migrationDSN: dsn}, nil
}

func pingWithRetry(ctx context.Context, pool *sql.DB) error {
	for {
		err := pool.PingContext(ctx)
		if err == nil || !isTransientDialError(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func isTransientDialError(err error) bool {
	var opErr *net.OpError
	var dnsErr *net.DNSError
	return errors.As(err, &opErr) || errors.As(err, &dnsErr)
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
