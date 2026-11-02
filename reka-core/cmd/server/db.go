package main

import (
	"context"
	"errors"
	"github.com/aleemkin/reka-core/internal/store/postgres"
	"os"
	"time"
)

func runDBCommand(args []string) error {
	if len(args) != 1 || args[0] != "migrate" {
		return errors.New("usage: reka-server db migrate; target comes from DATABASE_URL")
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
	return database.MigrateConn(ctx, conn)
}
