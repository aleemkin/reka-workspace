// Package schema provides read-only PostgreSQL startup version checks.
package schema

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
)

type Querier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

var identifier = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Require rejects absent, older, and newer schemas. Migrations run as explicit commands.
func Require(ctx context.Context, db Querier, table string, expected int) error {
	if !identifier.MatchString(table) {
		return fmt.Errorf("invalid migration table")
	}
	var exists bool
	if err := db.QueryRowContext(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%s is absent: run migrations before startup", table)
	}
	var actual int
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM "+table).Scan(&actual); err != nil {
		return err
	}
	if actual != expected {
		return fmt.Errorf("%s version %d, required %d: run matching migrations before startup", table, actual, expected)
	}
	return nil
}
