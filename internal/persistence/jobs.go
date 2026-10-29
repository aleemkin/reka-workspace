package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/aleemkin/reka/internal/ai/llm"
	"github.com/aleemkin/reka/internal/platform/jobs"
	system "github.com/aleemkin/reka/internal/platform/jobs/postgres"
)

func (s *Store) NewJobQueue() *jobs.JobQueue {
	return jobs.NewJobQueue(s.Jobs(), prepareJob)
}

func prepareJob(ctx context.Context, repo *system.JobRepo, job *system.Job) (bool, error) {
	job.TaskVersion = llm.DefaultTaskVersion
	dailyRevival := job.Kind == "extract_note" || job.Kind == "generate_questions"
	return dailyRevival, snapshotJob(ctx, repo, job)
}

func snapshotJob(ctx context.Context, repo *system.JobRepo, j *system.Job) error {
	var payload map[string]any
	if err := json.Unmarshal(j.Payload, &payload); err != nil {
		return nil
	}
	var query string
	var id any
	switch j.Kind {
	case "extract_note":
		query = `SELECT COALESCE(v.user_id,'') FROM notes c JOIN vaults v ON v.id=c.vault_id WHERE c.id=?`
		id = payload["note_id"]
	case "generate_questions":
		query = `SELECT COALESCE(v.user_id,'') FROM concepts co JOIN notes c ON co.note_id=c.id JOIN vaults v ON v.id=c.vault_id WHERE co.id=?`
		id = payload["concept_id"]
	case "evaluate_attempt", "transcribe_attempt":
		query = `SELECT COALESCE(v.user_id,'') FROM attempts a JOIN vaults v ON v.id=a.vault_id WHERE a.id=?`
		id = payload["attempt_id"]
	default:
		return nil
	}
	if err := repo.SQL().QueryRowContext(ctx, query, id).Scan(&j.TenantID); err != nil {
		return fmt.Errorf("snapshot job owner: %w", err)
	}
	if j.Kind == "transcribe_attempt" {
		return nil
	}
	task := map[string]string{"extract_note": "study", "generate_questions": "question", "evaluate_attempt": "judge"}[j.Kind]
	model, reasoning := "gpt-6.1-sol", "low"
	err := repo.SQL().QueryRowContext(ctx, `SELECT model,reasoning FROM ai_settings WHERE user_id=? AND task=?`, j.TenantID, task).Scan(&model, &reasoning)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	config, _ := json.Marshal(map[string]string{"model": model, "reasoning": reasoning})
	j.AIConfiguration = string(config)

	return nil
}
