package accounting

import (
	"context"
	"database/sql"
	"errors"
)

func (engine *Engine) HasCheckpoints() bool { return engine.aead != nil }

func (engine *Engine) InputTokenLimit() int { return engine.cfg.InputTokenLimit }

func (engine *Engine) LookupCall(ctx context.Context, tenant, logicalID, fingerprint string) (*Call, error) {

	return engine.lookupCall(ctx, engine.db, tenant, logicalID, fingerprint)
}

// LatestCall permits a resumed worker to continue after definite failures without
// scanning its entire retry history. Unknown and successful calls remain durable
// barriers to repeat dispatch, including across independent provider replicas.
func (engine *Engine) LatestCall(ctx context.Context, tenant, group, fingerprint string) (*Call, error) {

	var logical string
	var attempt int64
	err := engine.db.QueryRowContext(ctx, engine.Bind("SELECT logical_id,call_attempt FROM commerce_calls WHERE tenant_id=? AND call_group=? ORDER BY call_attempt DESC LIMIT 1"), tenant, group).Scan(&logical, &attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	checkpoint, err := engine.lookupCall(ctx, engine.db, tenant, logical, fingerprint)
	if checkpoint != nil {
		checkpoint.Attempt = attempt
	}
	return checkpoint, err
}

func (engine *Engine) lookupCall(ctx context.Context, database DBTX, tenant, logicalID, fingerprint string) (*Call, error) {
	var checkpoint Call
	var sealed []byte
	err := database.QueryRowContext(ctx, engine.Bind("SELECT logical_id,fingerprint,invocation_id,state,response FROM commerce_calls WHERE tenant_id=? AND logical_id=?"), tenant, logicalID).Scan(&checkpoint.ID, &checkpoint.Fingerprint, &checkpoint.InvocationID, &checkpoint.State, &sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if checkpoint.Fingerprint != fingerprint {
		return nil, ErrConflict
	}
	if len(sealed) > 0 {
		if engine.aead == nil {
			return nil, errors.New("checkpoint encryption key unavailable")
		}
		nonceSize := engine.aead.NonceSize()
		if len(sealed) < nonceSize {
			return nil, errors.New("invalid encrypted checkpoint")
		}
		checkpoint.Response, err = engine.aead.Open(nil, sealed[:nonceSize], sealed[nonceSize:], []byte(tenant+":"+logicalID))
		if err != nil {
			return nil, errors.New("checkpoint decryption failed")
		}
	}
	return &checkpoint, nil
}
