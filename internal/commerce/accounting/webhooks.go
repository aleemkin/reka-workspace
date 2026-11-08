package accounting

import (
	"context"
	"errors"
	"time"
)

func (engine *Engine) IngestWebhook(ctx context.Context, id, kind string, body []byte) (bool, error) {

	if id == "" || len(id) > 200 || len(body) > 512*1024 {
		return false, errors.New("invalid webhook envelope")
	}
	r, err := engine.db.ExecContext(ctx, engine.Bind("INSERT INTO commerce_webhooks(id,kind,body,state,created_at) VALUES(?,?,?,'pending',?) ON CONFLICT(id) DO NOTHING"), id, kind, body, time.Now().UnixMilli())
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n == 1, err
}

func (engine *Engine) PendingWebhooks(ctx context.Context, limit int) ([]Webhook, error) {

	ids, err := engine.claimReconciliation(ctx, "commerce_webhooks", "state='pending'", limit)
	if err != nil {
		return nil, err
	}
	result := make([]Webhook, 0, len(ids))
	for _, id := range ids {
		var w Webhook
		if err = engine.db.QueryRowContext(ctx, engine.Bind("SELECT id,kind,body,created_at FROM commerce_webhooks WHERE id=?"), id).Scan(&w.ID, &w.Kind, &w.Body, &w.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, w)
	}
	return result, nil
}

func (engine *Engine) CompleteWebhook(ctx context.Context, id string) error {

	_, err := engine.db.ExecContext(ctx, engine.Bind("UPDATE commerce_webhooks SET state='done',completed_at=? WHERE id=?"), time.Now().UnixMilli(), id)
	return err
}
