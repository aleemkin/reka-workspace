package practice

import (
	"context"
	"database/sql"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/store"
	"time"
)

// RecoverUpload permits an explicit retry only after the dispatch deadline plus
// the provider reservation recovery window. It cannot undo accepted work.
func (s *Service) RecoverUpload(ctx context.Context, vault, id string) error {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, vault); err != nil {
		return err
	}
	return store.New(s.vaultRepo.DB()).WriteTx(ctx, func(tx store.TxStore) error {
		if err := tx.Vaults().LockVault(ctx, vault); err != nil {
			return err
		}
		a, err := tx.Attempts().GetAttemptByID(ctx, id)
		if err != nil {
			return err
		}
		if a == nil || a.VaultID != vault {
			return identity.ErrNotFound
		}
		if a.PipelineState != "awaiting_input" {
			return ErrBusy
		}
		var owner sql.NullString
		var until sql.NullInt64
		err = tx.Attempts().Writer().QueryRowContext(ctx, "SELECT upload_owner,upload_until FROM attempts WHERE id=$1", id).Scan(&owner, &until)
		if err != nil {
			return err
		}
		if !owner.Valid {
			return nil
		}
		if time.Now().UnixMilli() < until.Int64+int64(10*time.Minute/time.Millisecond) {
			return ErrBusy
		}
		_, err = tx.Attempts().Writer().ExecContext(ctx, "UPDATE attempts SET upload_owner=NULL,upload_until=NULL,upload_digest=NULL,rev=rev+1 WHERE id=$1", id)
		return err
	})
}
