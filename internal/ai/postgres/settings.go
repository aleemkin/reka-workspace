package postgres

import (
	"context"
	"database/sql"
)

type Setting struct {
	Model     string `json:"model"`
	Reasoning string `json:"reasoning"`
}

func Settings(ctx context.Context, db *sql.DB, user string) (map[string]Setting, error) {
	rows, err := db.QueryContext(ctx, "SELECT task,model,reasoning FROM ai_settings WHERE user_id=$1", user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	settings := make(map[string]Setting)
	for rows.Next() {
		var task string
		var setting Setting
		if err := rows.Scan(&task, &setting.Model, &setting.Reasoning); err != nil {
			return nil, err
		}
		settings[task] = setting
	}
	return settings, rows.Err()
}

func ModelCheckedAt(ctx context.Context, db *sql.DB, user string, setting Setting, profile string) (int64, error) {
	var checkedAt int64
	err := db.QueryRowContext(ctx, `SELECT checked_at FROM ai_model_checks WHERE user_id=$1 AND model=$2 AND reasoning=$3 AND profile=$4`, user, setting.Model, setting.Reasoning, profile).Scan(&checkedAt)
	return checkedAt, err
}

func SaveModelCheck(ctx context.Context, db *sql.DB, user string, setting Setting, profile string, now int64) error {
	_, err := db.ExecContext(ctx, `INSERT INTO ai_model_checks(user_id,model,reasoning,profile,checked_at) VALUES($1,$2,$3,$4,$5) ON CONFLICT(user_id,model,reasoning,profile) DO UPDATE SET checked_at=excluded.checked_at`, user, setting.Model, setting.Reasoning, profile, now)
	return err
}

func DeleteModelChecks(ctx context.Context, tx *sql.Tx, user string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM ai_model_checks WHERE user_id=$1`, user)
	return err
}

func SaveSetting(ctx context.Context, db *sql.DB, user, task string, setting Setting) error {
	_, err := db.ExecContext(ctx, `INSERT INTO ai_settings(user_id,task,model,reasoning) VALUES($1,$2,$3,$4) ON CONFLICT(user_id,task) DO UPDATE SET model=excluded.model,reasoning=excluded.reasoning`, user, task, setting.Model, setting.Reasoning)
	return err
}
