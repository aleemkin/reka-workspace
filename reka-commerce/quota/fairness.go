package quota

import (
	"context"
	"database/sql"
	"time"

	provider "github.com/aleemkin/reka-contracts/invocation"
)

// All replicas register waiting tenants under the same project/model row lock.
// A tenant gets one turn regardless of its number of keys or local workers.
func (ledger *Ledger) fairTurn(ctx context.Context, tx *sql.Tx, project string, request provider.GenerateRequest, now time.Time) (bool, string, int, error) {
	if request.TenantID == "" {
		return true, "", 0, nil
	}
	pool := request.Pool
	if pool != "interactive" {
		pool = "background"
	}
	if _, err := tx.ExecContext(ctx, ledger.bind("INSERT INTO llm_quota_waiters(project,model,tenant_id,pool,last_seen) VALUES(?,?,?,?,?) ON CONFLICT(project,model,tenant_id,pool) DO UPDATE SET last_seen=excluded.last_seen"), project, request.Model, request.TenantID, pool, now.UnixMilli()); err != nil {
		return false, "", 0, err
	}
	if _, err := tx.ExecContext(ctx, ledger.bind("DELETE FROM llm_quota_waiters WHERE project=? AND model=? AND last_seen<?"), project, request.Model, now.Add(-30*time.Second).UnixMilli()); err != nil {
		return false, "", 0, err
	}
	if _, err := tx.ExecContext(ctx, ledger.bind("INSERT INTO llm_quota_fairness(project,model) VALUES(?,?) ON CONFLICT(project,model) DO NOTHING"), project, request.Model); err != nil {
		return false, "", 0, err
	}
	var last string
	var streak int
	if err := tx.QueryRowContext(ctx, ledger.bind("SELECT last_tenant,interactive_streak FROM llm_quota_fairness WHERE project=? AND model=?"), project, request.Model).Scan(&last, &streak); err != nil {
		return false, "", 0, err
	}
	var interactive, background int
	if err := tx.QueryRowContext(ctx, ledger.bind("SELECT COALESCE(SUM(CASE WHEN pool='interactive' THEN 1 ELSE 0 END),0),COALESCE(SUM(CASE WHEN pool='background' THEN 1 ELSE 0 END),0) FROM llm_quota_waiters WHERE project=? AND model=?"), project, request.Model).Scan(&interactive, &background); err != nil {
		return false, "", 0, err
	}
	selectedPool := "interactive"
	if interactive == 0 || (background > 0 && streak >= 3) {
		selectedPool = "background"
	}
	var selected string
	if err := tx.QueryRowContext(ctx, ledger.bind("SELECT tenant_id FROM llm_quota_waiters WHERE project=? AND model=? AND pool=? ORDER BY CASE WHEN tenant_id>? THEN 0 ELSE 1 END,tenant_id LIMIT 1"), project, request.Model, selectedPool, last).Scan(&selected); err != nil {
		return false, "", 0, err
	}
	newStreak := 0
	if selectedPool == "interactive" {
		newStreak = min(streak+1, 3)
	}
	return selected == request.TenantID && selectedPool == pool, selectedPool, newStreak, nil
}
func (ledger *Ledger) finishTurn(ctx context.Context, tx *sql.Tx, project string, request provider.GenerateRequest, pool string, streak int) error {
	if request.TenantID == "" {
		return nil
	}
	if _, err := tx.ExecContext(ctx, ledger.bind("DELETE FROM llm_quota_waiters WHERE project=? AND model=? AND tenant_id=? AND pool=?"), project, request.Model, request.TenantID, pool); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, ledger.bind("UPDATE llm_quota_fairness SET last_tenant=?,interactive_streak=? WHERE project=? AND model=?"), request.TenantID, streak, project, request.Model)
	return err
}
func (ledger *Ledger) ForgetWaiter(ctx context.Context, project string, request provider.GenerateRequest) {
	pool := request.Pool
	if pool != "interactive" {
		pool = "background"
	}
	_, _ = ledger.db.ExecContext(ctx, ledger.bind("DELETE FROM llm_quota_waiters WHERE project=? AND model=? AND tenant_id=? AND pool=?"), project, request.Model, request.TenantID, pool)
}

// ConfigureProjectLimits publishes one shared capacity per project/model. Existing
// replicas read this authoritative row for every admission rather than multiplying it.
func (ledger *Ledger) ConfigureProjectLimits(ctx context.Context, project string, models []string) error {
	tx, err := ledger.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, model := range models {
		limits := ledger.limitsForProject(project, model)
		if _, err = tx.ExecContext(ctx, ledger.bind("INSERT INTO llm_project_limits(project,model,rpm,tpm,rpd,tpd,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(project,model) DO UPDATE SET rpm=excluded.rpm,tpm=excluded.tpm,rpd=excluded.rpd,tpd=excluded.tpd,updated_at=excluded.updated_at"), project, model, limits.RPM, limits.TPM, limits.RPD, limits.TPD, time.Now().UnixMilli()); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (ledger *Ledger) persistedLimits(ctx context.Context, tx *sql.Tx, project, model string, now time.Time) (Limits, error) {
	x := ledger.limitsForProject(project, model)
	if _, err := tx.ExecContext(ctx, ledger.bind("INSERT INTO llm_project_limits(project,model,rpm,tpm,rpd,tpd,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(project,model) DO NOTHING"), project, model, x.RPM, x.TPM, x.RPD, x.TPD, now.UnixMilli()); err != nil {
		return Limits{}, err
	}
	var r Limits
	err := tx.QueryRowContext(ctx, ledger.bind("SELECT rpm,tpm,rpd,tpd FROM llm_project_limits WHERE project=? AND model=?"), project, model).Scan(&r.RPM, &r.TPM, &r.RPD, &r.TPD)
	return r, err
}
