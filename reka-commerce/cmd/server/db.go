package main

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/aleemkin/reka-commerce/bootstrap"
	"github.com/aleemkin/reka-commerce/migrations"
	"github.com/aleemkin/reka-commerce/quota"
	"github.com/aleemkin/reka-commerce/speechquota"
)

func runDBCommand(args []string) error {
	if len(args) != 1 || (args[0] != "migrate" && args[0] != "activate") {
		return errors.New("usage: reka-commerce db <migrate|activate>")
	}
	dsn := os.Getenv("DATABASE_URL")
	if !strings.HasPrefix(dsn, "postgres://") && !strings.HasPrefix(dsn, "postgresql://") {
		return errors.New("PostgreSQL DATABASE_URL is required")
	}
	pool, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if args[0] == "activate" {
		return bootstrap.WithLock(ctx, pool, func(conn *sql.Conn) error { return bootstrap.Activate(ctx, conn) })
	}
	// Each component migration is transactional and serialized by its schema lock.
	if err = migrations.Apply(ctx, pool); err != nil {
		return err
	}
	if err = quota.Migrate(ctx, pool); err != nil {
		return err
	}
	return speechquota.Migrate(ctx, pool)
}
