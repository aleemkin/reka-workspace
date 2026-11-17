package store_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/aleemkin/reka/internal/ai/llm"
	"github.com/aleemkin/reka/internal/knowledge/learning/extract"
	"github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/platform/jobs"
	"github.com/aleemkin/reka/internal/testkit"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
)

func TestEnqueueSnapshotsJobMetadataInWriteTransaction(t *testing.T) {
	ctx := context.Background()
	database := testdb.Open(t)
	fixture := testkit.NewLearning(t, database)
	fixture.BuildNote()
	queue := fixture.Store.NewJobQueue()
	abort := errors.New("roll back enqueue")

	err := fixture.Store.WriteTx(ctx, func(tx *store.Store) error {
		_, err := tx.Tx().ExecContext(ctx, `INSERT INTO ai_settings(user_id,task,model,reasoning) VALUES($1,'study','test-model','high')`, fixture.User.ID)
		if err != nil {
			return err
		}
		for _, item := range []struct {
			context context.Context
			key     string
			revive  bool
			limit   int
		}{
			{ctx, "automatic", true, 6},
			{jobs.UserRequested(ctx), "requested", false, 3},
		} {
			payload := extract.Job{NoteID: fixture.Note.ID, VaultID: fixture.Vault.ID}
			if err := queue.EnqueueTx(item.context, tx.Jobs(), "extract_note", 1, payload, item.key, 0); err != nil {
				return err
			}
			var tenant, version, model, reasoning string
			var revive bool
			var limit int
			err := tx.Tx().QueryRowContext(ctx, `SELECT args->>'tenant_id', args->>'task_version',
 (args->>'configuration')::jsonb->>'model', (args->>'configuration')::jsonb->>'reasoning',
 (args->>'daily_revival')::boolean, max_attempts FROM river_job WHERE args->>'dedupe_key'=$1`, item.key).
				Scan(&tenant, &version, &model, &reasoning, &revive, &limit)
			if err != nil {
				return err
			}
			if tenant != fixture.User.ID || version != llm.DefaultTaskVersion || model != "test-model" || reasoning != "high" || revive != item.revive || limit != item.limit {
				return fmt.Errorf("%s job metadata: tenant=%q version=%q model=%q reasoning=%q revival=%t attempts=%d", item.key, tenant, version, model, reasoning, revive, limit)
			}
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatal(err)
	}
	var count int
	if err := database.Reader().QueryRowContext(ctx, `SELECT count(*) FROM river_job`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("rolled back job count %d: %v", count, err)
	}
}
