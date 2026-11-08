package system

import "context"

// DomainCommitted is independent of job completion so a crash between the
// domain transaction and queue acknowledgement cannot repeat its effects.
func (r *JobRepo) DomainCommitted(ctx context.Context, id string) (bool, error) {
	var committed bool
	err := r.Reader().QueryRowContext(ctx, `SELECT domain_committed_at IS NOT NULL FROM jobs WHERE id=?`, id).Scan(&committed)
	return committed, err
}
func (r *JobRepo) MarkDomainCommitted(ctx context.Context, id, token string, now int64) error {
	return fenced(r.Writer().ExecContext(ctx, `UPDATE jobs SET domain_committed_at=? WHERE id=? AND claim_token=? AND status='running' AND lease_until>?`, now, id, token, now))
}
