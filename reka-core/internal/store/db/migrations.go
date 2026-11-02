package db

import (
	"context"
	"database/sql"
	"errors"
)

// MigrateConn applies migrations on the caller's existing locked session rather
// than acquiring a second pool connection. Hosted bootstrap requires this path.
func MigrateConn(ctx context.Context, database Database, conn *sql.Conn) error {
	migrator, ok := database.(interface {
		MigrateConn(context.Context, *sql.Conn) error
	})
	if !ok || conn == nil {
		return errors.New("database does not support session-bound migrations")
	}
	return migrator.MigrateConn(ctx, conn)
}
