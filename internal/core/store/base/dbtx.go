// Package base provides shared database and transaction abstraction helpers for store repositories.
package base

import (
	"github.com/aleemkin/reka/internal/core/store/db"
)

// DBTXBase encapsulates pooled or transaction-scoped database handles.
// When Tx is non-nil, both reads and writes are routed to Tx to maintain transactional isolation.
// When Tx is nil, writes route to DB.Writer() and reads route to DB.Reader().
type DBTXBase struct {
	db db.Database
	tx db.DBTX
}

// NewDBTXBase initializes a base with an active DB handle.
func NewDBTXBase(db db.Database) DBTXBase {
	return DBTXBase{db: db}
}

// NewTxDBTXBase initializes a base scoped to a specific transaction.
func NewTxDBTXBase(db db.Database, tx db.DBTX) DBTXBase {
	return DBTXBase{db: db, tx: tx}
}

// Writer returns the active transaction if set, otherwise the single-writer database handle.
func (b *DBTXBase) Writer() db.DBTX {
	if b.tx != nil {
		return db.Bind(b.tx)
	}
	return db.Bind(b.db.Writer())
}

// Reader returns the active transaction if set, otherwise the multi-connection reader handle.
func (b *DBTXBase) Reader() db.DBTX {
	if b.tx != nil {
		return db.Bind(b.tx)
	}
	return db.Bind(b.db.Reader())
}

// DB returns the underlying PostgreSQL database.
func (b *DBTXBase) DB() db.Database {
	return b.db
}

// Tx returns the active transaction handle, if any.
func (b *DBTXBase) Tx() db.DBTX {
	if b.tx == nil {
		return nil
	}
	return db.Bind(b.tx)
}
