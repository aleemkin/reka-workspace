package main

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/aleemkin/reka/internal/commerce/bootstrap"
	"github.com/aleemkin/reka/internal/commerce/migrations"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func runDBCommand(command string) error {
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
	if command == "activate" {
		return bootstrap.WithLock(ctx, pool, func(conn *sql.Conn) error { return bootstrap.Activate(ctx, conn) })
	}
	return migrations.Apply(ctx, pool)
}
