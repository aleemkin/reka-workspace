package postgres

import (
	"context"
	"database/sql"
)

func CheckpointContent(ctx context.Context, db *sql.DB, id, user string) ([]byte, error) {
	var content []byte
	err := db.QueryRowContext(ctx, `SELECT content FROM ai_checkpoints WHERE id=$1 AND user_id=$2`, id, user).Scan(&content)
	return content, err
}

func ReserveCheckpoint(ctx context.Context, db *sql.DB, id, user, fingerprint, configuration, model string, now int64) (bool, error) {
	result, err := db.ExecContext(ctx, `INSERT INTO ai_checkpoints(id,user_id,fingerprint,configuration,model,created_at) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, id, user, fingerprint, configuration, model, now)
	if err != nil {
		return false, err
	}
	count, _ := result.RowsAffected()
	return count == 1, nil
}

func ClearIncompleteCheckpoint(ctx context.Context, db *sql.DB, id string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM ai_checkpoints WHERE id=$1 AND content IS NULL`, id)
	return err
}

func CompleteCheckpoint(ctx context.Context, db *sql.DB, id string, content []byte, input, output int, now int64) error {
	_, err := db.ExecContext(ctx, `UPDATE ai_checkpoints SET content=$1,input_tokens=$2,output_tokens=$3,completed_at=$4 WHERE id=$5`, content, input, output, now, id)
	return err
}

type PendingCheckpoint struct {
	ID, Model string
	CreatedAt int64
}

func PendingCheckpoints(ctx context.Context, db *sql.DB, user string) ([]PendingCheckpoint, error) {
	rows, err := db.QueryContext(ctx, `SELECT id,model,created_at FROM ai_checkpoints WHERE user_id=$1 AND content IS NULL ORDER BY created_at,id LIMIT 100`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	checkpoints := []PendingCheckpoint{}
	for rows.Next() {
		var checkpoint PendingCheckpoint
		if err := rows.Scan(&checkpoint.ID, &checkpoint.Model, &checkpoint.CreatedAt); err != nil {
			return nil, err
		}
		checkpoints = append(checkpoints, checkpoint)
	}
	return checkpoints, rows.Err()
}

func LockCheckpoint(ctx context.Context, tx *sql.Tx, id, user string) (created int64, completed bool, err error) {
	err = tx.QueryRowContext(ctx, `SELECT created_at,content IS NOT NULL FROM ai_checkpoints WHERE id=$1 AND user_id=$2 FOR UPDATE`, id, user).Scan(&created, &completed)
	return
}

func DeleteCheckpoint(ctx context.Context, tx *sql.Tx, id, user string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM ai_checkpoints WHERE id=$1 AND user_id=$2`, id, user)
	return err
}
