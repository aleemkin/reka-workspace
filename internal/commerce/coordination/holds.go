// Package coordination defines the shared PostgreSQL transaction boundary between Core and Commerce.
package coordination

import (
	"context"
	"database/sql"
	"errors"
	"github.com/aleemkin/reka/internal/contracts/commerce"
)

// TransferHold attaches an admitted audio hold to a job in the caller's transaction.
// Lock order matches Commerce: account before hold. A rollback leaves both unchanged.
func TransferHold(ctx context.Context, tx *sql.Tx, tenant, id, jobID string) error {
	if tenant == "" || id == "" || jobID == "" {
		return commerce.ErrInvalidRequest
	}
	var account string
	err := tx.QueryRowContext(ctx, "SELECT tenant_id FROM commerce_accounts WHERE tenant_id=$1 FOR UPDATE", tenant).Scan(&account)
	if errors.Is(err, sql.ErrNoRows) {
		return commerce.ErrNotFound
	}
	if err != nil {
		return err
	}
	var state, owner string
	err = tx.QueryRowContext(ctx, "SELECT state,job_id FROM commerce_holds WHERE id=$1 AND tenant_id=$2 FOR UPDATE", id, tenant).Scan(&state, &owner)
	if errors.Is(err, sql.ErrNoRows) {
		return commerce.ErrNotFound
	}
	if err != nil {
		return err
	}
	if state != "active" || owner != "" && owner != jobID {
		return commerce.ErrConflict
	}
	_, err = tx.ExecContext(ctx, "UPDATE commerce_holds SET job_id=$1 WHERE id=$2 AND tenant_id=$3", jobID, id, tenant)
	return err
}
