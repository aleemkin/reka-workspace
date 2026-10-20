package postgres

import "context"

func (r *JobRepo) DomainCommitted(ctx context.Context, id string) (bool, error) {
	var committed bool
	err := r.SQL().QueryRowContext(ctx, `SELECT COALESCE((metadata->>'reka_committed')::boolean,false) FROM river_job WHERE id=?`, id).Scan(&committed)
	return committed, err
}
func (r *JobRepo) MarkDomainCommitted(ctx context.Context, id, token string) error {
	return fenced(r.SQL().ExecContext(ctx, `UPDATE river_job SET metadata=metadata||'{"reka_committed":true}'::jsonb WHERE id=? AND state='running' AND metadata->>'reka_claim'=?`, id, token))
}
