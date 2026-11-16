package main

import (
	"context"
	"database/sql"
	"errors"
	"github.com/aleemkin/reka/internal/core/billing/bootstrap"
	"github.com/aleemkin/reka/internal/core/billing/migrations"
	"os"
	"time"

	"github.com/aleemkin/reka/internal/core/store/postgres"
)

func runMigrate(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: reka-core migrate (the target comes from DATABASE_URL)")
	}
	database, err := postgres.Open(os.Getenv("DATABASE_URL"), nil)
	if err != nil {
		return err
	}
	defer database.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	conn, err := database.Writer().Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := database.MigrateConn(ctx, conn); err != nil {
		return err
	}
	conn.Close()
	if err := migrations.Apply(ctx, database.Writer()); err != nil {
		return err
	}
	return bootstrap.WithLock(ctx, database.Writer(), func(conn *sql.Conn) error { return bootstrap.Activate(ctx, conn) })
}
