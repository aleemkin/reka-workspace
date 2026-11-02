package db

import "context"

// LockVault serializes a vault's mutations for the duration of a write
// transaction. PostgreSQL row locks coordinate independent processes.
func LockVault(ctx context.Context, tx DBTX, vaultID string) error {
	query := "SELECT id FROM vaults WHERE id=? FOR UPDATE"
	var existing string
	return Bind(tx).QueryRowContext(ctx, query, vaultID).Scan(&existing)
}
