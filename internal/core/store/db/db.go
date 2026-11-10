// Package db defines the PostgreSQL storage boundary.
package db

import (
	"context"
	"database/sql"
	"github.com/aleemkin/reka/internal/platform/telemetry"
	"strconv"
	"strings"
)

// DBTX is implemented by database/sql pools and transactions.
type DBTX interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	PrepareContext(context.Context, string) (*sql.Stmt, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Database owns pools, migrations, and transaction lifetimes. Repository access
// must use Bind so the same SQL works on both pooled and transactional handles.
type Database interface {
	Reader() *sql.DB
	Writer() *sql.DB
	WriteTx(context.Context, func(*sql.Tx) error) error
	ReadTx(context.Context, func(*sql.Tx) error) error
	Migrate() error
	Close() error
}

type bound struct {
	executor DBTX
}

func Bind(executor DBTX) DBTX {
	if executor == nil {
		return nil
	}
	if b, ok := executor.(*bound); ok {
		return b
	}
	return &bound{executor: executor}
}
func (b *bound) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	ctx, finish := telemetry.Start(ctx, "db.exec")
	result, err := b.executor.ExecContext(ctx, Rebind(query), args...)
	finish(err)
	return result, err
}
func (b *bound) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	ctx, finish := telemetry.Start(ctx, "db.prepare")
	stmt, err := b.executor.PrepareContext(ctx, Rebind(query))
	finish(err)
	return stmt, err
}
func (b *bound) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	ctx, finish := telemetry.Start(ctx, "db.query")
	rows, err := b.executor.QueryContext(ctx, Rebind(query), args...)
	finish(err)
	return rows, err
}
func (b *bound) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	ctx, finish := telemetry.Start(ctx, "db.query_row")
	row := b.executor.QueryRowContext(ctx, Rebind(query), args...)
	finish(row.Err())
	return row
}

// Rebind rewrites anonymous parameters without touching quoted literals,
// identifiers or comments. PostgreSQL operators/literals should use explicit
// backend SQL instead of embedding ambiguous question marks in shared queries.
func Rebind(query string) string {

	var out strings.Builder
	out.Grow(len(query) + 16)
	parameter := 0
	for i := 0; i < len(query); {
		c := query[i]
		switch {
		case c == '\'' || c == '"' || c == '`':
			quote := c
			start := i
			i++
			for i < len(query) {
				if query[i] == quote {
					i++
					if i < len(query) && query[i] == quote {
						i++
						continue
					}
					break
				}
				i++
			}
			out.WriteString(query[start:i])
		case c == '-' && i+1 < len(query) && query[i+1] == '-':
			start := i
			i += 2
			for i < len(query) && query[i] != '\n' {
				i++
			}
			out.WriteString(query[start:i])
		case c == '/' && i+1 < len(query) && query[i+1] == '*':
			start := i
			i += 2
			depth := 1
			for i < len(query) && depth > 0 {
				if i+1 < len(query) && query[i:i+2] == "/*" {
					depth++
					i += 2
				} else if i+1 < len(query) && query[i:i+2] == "*/" {
					depth--
					i += 2
				} else {
					i++
				}
			}
			out.WriteString(query[start:i])
		case c == '$':
			// Dollar-quoted PostgreSQL strings may contain question marks.
			end := i + 1
			for end < len(query) && ((query[end] >= 'a' && query[end] <= 'z') || (query[end] >= 'A' && query[end] <= 'Z') || (query[end] >= '0' && query[end] <= '9') || query[end] == '_') {
				end++
			}
			if end < len(query) && query[end] == '$' {
				tag := query[i : end+1]
				if close := strings.Index(query[end+1:], tag); close >= 0 {
					last := end + 1 + close + len(tag)
					out.WriteString(query[i:last])
					i = last
					continue
				}
			}
			out.WriteByte(c)
			i++
		case c == '?':
			parameter++
			out.WriteByte('$')
			out.WriteString(strconv.Itoa(parameter))
			i++
		default:
			out.WriteByte(c)
			i++
		}
	}
	return out.String()
}
