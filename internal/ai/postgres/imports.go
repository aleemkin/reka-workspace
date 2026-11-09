package postgres

import (
	"context"
	"database/sql"
	"github.com/aleemkin/reka/internal/platform/postgres/db"
)

func EnsureHost(ctx context.Context, db db.DBTX, host string) error {
	_, err := db.ExecContext(ctx, `INSERT INTO ai_hosts(name,host_id) VALUES('vm',$1) ON CONFLICT DO NOTHING`, host)
	return err
}

func ClientID(ctx context.Context, db *sql.DB, user string) (string, error) {
	var clientID string
	err := db.QueryRowContext(ctx, `SELECT client_id FROM ai_connections WHERE user_id=$1`, user).Scan(&clientID)
	return clientID, err
}

func InsertImport(ctx context.Context, db *sql.DB, id, user, session, nonce, host string, expiry int64) error {
	_, err := db.ExecContext(ctx, `INSERT INTO ai_imports(id,user_id,session_hash,nonce,phone_host_id,expires_at) VALUES($1,$2,$3,$4,$5,$6)`, id, user, session, nonce, host, expiry)
	return err
}

func PendingImport(ctx context.Context, db *sql.DB, id, user, session string) (nonce string, expiry int64, used bool, err error) {
	var consumed sql.NullInt64
	err = db.QueryRowContext(ctx, `SELECT nonce,expires_at,consumed_at FROM ai_imports WHERE id=$1 AND user_id=$2 AND session_hash=$3`, id, user, session).Scan(&nonce, &expiry, &consumed)
	used = consumed.Valid
	return
}

func ConsumeImport(ctx context.Context, tx *sql.Tx, id, user, session string, now int64) (bool, error) {
	result, err := tx.ExecContext(ctx, `UPDATE ai_imports SET consumed_at=$1 WHERE id=$2 AND user_id=$3 AND session_hash=$4 AND consumed_at IS NULL AND expires_at>$1`, now, id, user, session)
	if err != nil {
		return false, err
	}
	count, _ := result.RowsAffected()
	return count == 1, nil
}

func DeleteImports(ctx context.Context, tx *sql.Tx, user string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM ai_imports WHERE user_id=$1`, user)
	return err
}

func ExpireImports(ctx context.Context, db *sql.DB, now int64) error {
	_, err := db.ExecContext(ctx, `DELETE FROM ai_imports WHERE expires_at<=$1`, now)
	return err
}
