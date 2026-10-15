package postgres

import (
	"context"
	"database/sql"

	"github.com/aleemkin/reka/internal/knowledge/learning/content"
)

func ExistingConceptRefs(ctx context.Context, db *sql.DB, user, vault, path string) ([]content.ExistingConceptRef, error) {
	rows, err := db.QueryContext(ctx, `SELECT c.key,cv.title,cv.statement FROM concepts c JOIN concept_versions cv ON cv.id=c.current_version_id JOIN notes n ON n.id=c.note_id JOIN vaults v ON v.id=n.vault_id WHERE n.vault_id=$1 AND n.path=$2 AND v.user_id=$3 AND c.status='active' ORDER BY c.position,c.id`, vault, path, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	refs := []content.ExistingConceptRef{}
	for rows.Next() {
		var ref content.ExistingConceptRef
		if err = rows.Scan(&ref.Key, &ref.Title, &ref.Statement); err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, rows.Err()
}
