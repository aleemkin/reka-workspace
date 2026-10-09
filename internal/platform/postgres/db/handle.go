package db

import (
	"context"
	"database/sql"

	"gorm.io/gorm"
)

type Handle struct {
	database Database
	tx       DBTX
}

func NewHandle(database Database) Handle { return Handle{database: database} }
func (h Handle) WithTx(tx DBTX) Handle   { h.tx = tx; return h }
func (h Handle) DB() Database            { return h.database }
func (h Handle) Tx() DBTX                { return Bind(h.tx) }
func (h Handle) SQL() DBTX {
	if h.tx != nil {
		return Bind(h.tx)
	}
	return Bind(h.database.Writer())
}
func (h Handle) Query(ctx context.Context) *gorm.DB {
	query := h.database.ORM().Session(&gorm.Session{NewDB: true}).WithContext(ctx)
	if h.tx != nil {
		query.Statement.ConnPool = h.tx
	}
	return query
}

func (h Handle) SQLTx() *sql.Tx {
	tx, _ := h.tx.(*sql.Tx)
	return tx
}
