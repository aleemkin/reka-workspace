package postgres

import (
	"context"
	"database/sql"
)

type Connection struct {
	ClientID, Subject, Email, Status string
	Credentials                      []byte
	ExpiresAt                        int64
}

func ConnectionStatus(ctx context.Context, db *sql.DB, user string) (Connection, error) {
	var connection Connection
	err := db.QueryRowContext(ctx, `SELECT client_id,email,status,credentials FROM ai_connections WHERE user_id=$1`, user).Scan(&connection.ClientID, &connection.Email, &connection.Status, &connection.Credentials)
	return connection, err
}

func ConnectionCredentials(ctx context.Context, db *sql.DB, user string) ([]byte, error) {
	var credentials []byte
	err := db.QueryRowContext(ctx, `SELECT credentials FROM ai_connections WHERE user_id=$1`, user).Scan(&credentials)
	return credentials, err
}

func LockConnection(ctx context.Context, tx *sql.Tx, user string) (Connection, error) {
	var connection Connection
	err := tx.QueryRowContext(ctx, `SELECT credentials,client_id,subject FROM ai_connections WHERE user_id=$1 FOR UPDATE`, user).Scan(&connection.Credentials, &connection.ClientID, &connection.Subject)
	return connection, err
}

func LockRefresh(ctx context.Context, tx *sql.Tx, user string) (Connection, error) {
	var connection Connection
	err := tx.QueryRowContext(ctx, `SELECT credentials,expires_at,subject,status FROM ai_connections WHERE user_id=$1 FOR UPDATE`, user).Scan(&connection.Credentials, &connection.ExpiresAt, &connection.Subject, &connection.Status)
	return connection, err
}

func LockUser(ctx context.Context, tx *sql.Tx, user string) error {
	_, err := tx.ExecContext(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, user)
	return err
}

func DeleteConnection(ctx context.Context, tx *sql.Tx, user string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM ai_connections WHERE user_id=$1`, user)
	return err
}

func Disconnect(ctx context.Context, tx *sql.Tx, user string, credentials []byte, now int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE ai_connections SET client_id='',subject='',email='',expires_at=0,status='disconnected',verified_at=NULL,credentials=$2,updated_at=$3 WHERE user_id=$1`, user, credentials, now)
	return err
}

func SaveCustomProvider(ctx context.Context, tx *sql.Tx, user string, credentials []byte, now int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO ai_connections(user_id,client_id,subject,email,credentials,expires_at,status,updated_at) VALUES($1,'','','',$2,0,'disconnected',$3) ON CONFLICT(user_id) DO UPDATE SET credentials=excluded.credentials,updated_at=excluded.updated_at`, user, credentials, now)
	return err
}

func SaveConnection(ctx context.Context, tx *sql.Tx, user string, connection Connection, now int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO ai_connections(user_id,client_id,subject,email,credentials,expires_at,status,updated_at) VALUES($1,$2,$3,$4,$5,$6,'connected',$7) ON CONFLICT(user_id) DO UPDATE SET client_id=excluded.client_id,subject=excluded.subject,credentials=excluded.credentials,expires_at=excluded.expires_at,email=excluded.email,status='connected',updated_at=excluded.updated_at`, user, connection.ClientID, connection.Subject, connection.Email, connection.Credentials, connection.ExpiresAt, now)
	return err
}

func SaveRefresh(ctx context.Context, tx *sql.Tx, user string, credentials []byte, expiry, now int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE ai_connections SET credentials=$1,expires_at=$2,updated_at=$3 WHERE user_id=$4`, credentials, expiry, now, user)
	return err
}

func RequireReconnect(ctx context.Context, db *sql.DB, user string, expiry int64) error {
	_, err := db.ExecContext(ctx, `UPDATE ai_connections SET status='reconnect_required' WHERE user_id=$1 AND client_id<>'' AND expires_at<=$2`, user, expiry)
	return err
}

func VerifyConnection(ctx context.Context, db *sql.DB, user string, now int64) error {
	_, err := db.ExecContext(ctx, `UPDATE ai_connections SET verified_at=$1 WHERE user_id=$2`, user, now)
	return err
}
