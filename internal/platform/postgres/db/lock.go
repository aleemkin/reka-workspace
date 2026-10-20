package db

import "context"

func LockVault(ctx context.Context, tx DBTX, vaultID string) error {
	query := "SELECT id FROM vaults WHERE id=? FOR UPDATE"
	var existing string
	return Bind(tx).QueryRowContext(ctx, query, vaultID).Scan(&existing)
}
