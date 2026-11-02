package knowledge

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/aleemkin/reka-core/internal/domain/notes"
	"github.com/aleemkin/reka-core/internal/store/base"
	"github.com/aleemkin/reka-core/internal/store/db"
)

// CardRepo provides data access for cards, notes, and their revisions.
type CardRepo struct {
	base.DBTXBase
}

// NewCardRepo creates a new CardRepo.
func NewCardRepo(db db.Database) *CardRepo {
	return &CardRepo{DBTXBase: base.NewDBTXBase(db)}
}

// WithTx returns a CardRepo operating within an active transaction.
func (r *CardRepo) WithTx(tx db.DBTX) *CardRepo {
	return &CardRepo{DBTXBase: base.NewTxDBTXBase(r.DB(), tx)}
}

// NoteRepo is the domain-aligned alias for CardRepo.
type NoteRepo = CardRepo

// GetCardByID retrieves a card by ID.
func (r *CardRepo) GetCardByID(ctx context.Context, id string) (*Card, error) {
	query := `
		SELECT id, vault_id, path, title, lifecycle, enrolled, knowledge_state,
		       importance, marked_for_review_at, current_revision_id, last_seen_at, updated_at, archived_at
		FROM cards WHERE id = ?
	`
	row := r.Reader().QueryRowContext(ctx, query, id)
	return scanCard(row)
}

// GetCardByPath gets a card by its path within a vault.
func (r *CardRepo) GetCardByPath(ctx context.Context, vaultID, path string) (*Card, error) {
	query := `
		SELECT id, vault_id, path, title, lifecycle, enrolled, knowledge_state,
		       importance, marked_for_review_at, current_revision_id, last_seen_at, updated_at, archived_at
		FROM cards WHERE vault_id = ? AND path = ?
	`
	row := r.Reader().QueryRowContext(ctx, query, vaultID, path)
	return scanCard(row)
}

// UpsertCard inserts a new card or updates an existing one.
func (r *CardRepo) UpsertCard(ctx context.Context, c *Card) error {
	query := `
		INSERT INTO cards (
			id, vault_id, path, title, lifecycle, enrolled, knowledge_state,
			importance, marked_for_review_at, current_revision_id, last_seen_at, updated_at, archived_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			path = excluded.path, title = excluded.title, lifecycle = excluded.lifecycle,
			enrolled = excluded.enrolled, knowledge_state = excluded.knowledge_state,
			importance = excluded.importance, marked_for_review_at = excluded.marked_for_review_at,
			current_revision_id = excluded.current_revision_id, last_seen_at = excluded.last_seen_at,
			updated_at = excluded.updated_at, archived_at = excluded.archived_at
	`
	enrolled := 0
	if c.Enrolled {
		enrolled = 1
	}
	_, err := r.Writer().ExecContext(ctx, query,
		c.ID, c.VaultID, c.Path, c.Title, c.Lifecycle, enrolled, c.KnowledgeState,
		c.Importance, c.MarkedForReviewAt, c.CurrentRevisionID, c.LastSeenAt, c.UpdatedAt, c.ArchivedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to upsert card: %w", err)
	}
	return nil
}

// InsertRevision inserts a new card revision.
func (r *CardRepo) InsertRevision(ctx context.Context, rev *CardRevision) error {
	query := `
		INSERT INTO card_revisions (
			id, card_id, raw_hash, semantic_hash, word_count, minhash,
			sections, content, client_mtime, observed_at, extraction_state
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := r.Writer().ExecContext(ctx, query,
		rev.ID, rev.CardID, rev.RawHash, rev.SemanticHash, rev.WordCount, rev.Minhash,
		rev.Sections, rev.Content, rev.ClientMtime, rev.ObservedAt, rev.ExtractionState,
	)
	if err != nil {
		return fmt.Errorf("failed to insert revision: %w", err)
	}
	return nil
}

// GetLatestRevision retrieves the latest active revision for a card.
func (r *CardRepo) GetLatestRevision(ctx context.Context, cardID string) (*CardRevision, error) {
	query := `
		SELECT r.id, r.card_id, r.raw_hash, r.semantic_hash, r.word_count, r.minhash,
		       r.sections, r.content, r.client_mtime, r.observed_at, r.extraction_state
		FROM card_revisions r
		JOIN cards c ON c.current_revision_id = r.id
		WHERE c.id = ?
	`
	row := r.Reader().QueryRowContext(ctx, query, cardID)
	var rev CardRevision
	err := row.Scan(
		&rev.ID, &rev.CardID, &rev.RawHash, &rev.SemanticHash, &rev.WordCount, &rev.Minhash,
		&rev.Sections, &rev.Content, &rev.ClientMtime, &rev.ObservedAt, &rev.ExtractionState,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("latest revision not found: %w", err)
		}
		return nil, fmt.Errorf("failed to get latest revision: %w", err)
	}
	return &rev, nil
}

// UpdateCardCurrentRevision updates a card's current revision reference.
func (r *CardRepo) UpdateCardCurrentRevision(ctx context.Context, cardID, revID string, updatedAt int64) error {
	query := `UPDATE cards SET current_revision_id = ?, updated_at = ? WHERE id = ?`
	_, err := r.Writer().ExecContext(ctx, query, revID, updatedAt, cardID)
	if err != nil {
		return fmt.Errorf("failed to update current revision: %w", err)
	}
	return nil
}

// ArchiveCard marks a card as archived.
func (r *CardRepo) ArchiveCard(ctx context.Context, cardID string, now int64) error {
	query := `UPDATE cards SET lifecycle = 'archived', archived_at = ?, updated_at = ? WHERE id = ?`
	_, err := r.Writer().ExecContext(ctx, query, now, now, cardID)
	if err != nil {
		return fmt.Errorf("failed to archive card: %w", err)
	}
	return nil
}

// ListCards returns cards in a vault with pagination and optional filtering by lifecycle and enrollment.
func (r *CardRepo) ListCards(ctx context.Context, vaultID string, lifecycle string, enrolled *bool, limit int, cursor string) ([]Card, string, error) {
	query := `
		SELECT id, vault_id, path, title, lifecycle, enrolled, knowledge_state,
		       importance, marked_for_review_at, current_revision_id, last_seen_at, updated_at, archived_at
		FROM cards
		WHERE vault_id = ?
	`
	args := []any{vaultID}
	if lifecycle != "" {
		query += " AND lifecycle = ?"
		args = append(args, lifecycle)
	}
	if enrolled != nil {
		enrolledInt := 0
		if *enrolled {
			enrolledInt = 1
		}
		query += " AND enrolled = ?"
		args = append(args, enrolledInt)
	}
	if cursor != "" {
		query += " AND id > ?"
		args = append(args, cursor)
	}
	query += " ORDER BY id ASC LIMIT ?"
	args = append(args, limit)

	rows, err := r.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("failed to query cards: %w", err)
	}
	defer rows.Close()

	var cards []Card
	for rows.Next() {
		var c Card
		var enr int
		if err := rows.Scan(
			&c.ID, &c.VaultID, &c.Path, &c.Title, &c.Lifecycle, &enr, &c.KnowledgeState,
			&c.Importance, &c.MarkedForReviewAt, &c.CurrentRevisionID, &c.LastSeenAt, &c.UpdatedAt, &c.ArchivedAt,
		); err != nil {
			return nil, "", fmt.Errorf("failed to scan card row: %w", err)
		}
		c.Enrolled = (enr == 1)
		cards = append(cards, c)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("rows error: %w", err)
	}

	var nextCursor string
	if len(cards) > 0 && len(cards) == limit {
		nextCursor = cards[len(cards)-1].ID
	}
	return cards, nextCursor, nil
}

// GetRevisionByID retrieves a specific card revision by its primary key ULID.
func (r *CardRepo) GetRevisionByID(ctx context.Context, id string) (*CardRevision, error) {
	query := `
		SELECT id, card_id, raw_hash, semantic_hash, word_count, minhash,
		       sections, content, client_mtime, observed_at, extraction_state
		FROM card_revisions
		WHERE id = ?
	`
	row := r.Reader().QueryRowContext(ctx, query, id)
	var rev CardRevision
	err := row.Scan(
		&rev.ID, &rev.CardID, &rev.RawHash, &rev.SemanticHash, &rev.WordCount, &rev.Minhash,
		&rev.Sections, &rev.Content, &rev.ClientMtime, &rev.ObservedAt, &rev.ExtractionState,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("revision not found: %w", err)
		}
		return nil, fmt.Errorf("failed to get revision: %w", err)
	}
	return &rev, nil
}

// UpdateRevisionExtractionState sets the processing status for an asynchronous card revision extraction job.
func (r *CardRepo) UpdateRevisionExtractionState(ctx context.Context, revID, state string) error {
	query := `UPDATE card_revisions SET extraction_state = ? WHERE id = ?`
	_, err := r.Writer().ExecContext(ctx, query, state, revID)
	if err != nil {
		return fmt.Errorf("failed to update revision extraction state: %w", err)
	}
	return nil
}

// ArchiveCardsNotInList marks all active cards in a vault as archived if their path is not in livePaths.
func (r *CardRepo) ArchiveCardsNotInList(ctx context.Context, vaultID string, livePaths []string, now int64) (int64, error) {
	if len(livePaths) == 0 {
		query := `UPDATE cards SET lifecycle = 'archived', archived_at = ?, updated_at = ? WHERE vault_id = ? AND archived_at IS NULL`
		res, err := r.Writer().ExecContext(ctx, query, now, now, vaultID)
		if err != nil {
			return 0, fmt.Errorf("failed to archive all cards: %w", err)
		}
		return res.RowsAffected()
	}

	placeholders := make([]string, len(livePaths))
	args := make([]any, 0, len(livePaths)+3)
	args = append(args, now, now, vaultID)
	for i, p := range livePaths {
		placeholders[i] = "?"
		args = append(args, p)
	}

	query := fmt.Sprintf(`
		UPDATE cards 
		SET lifecycle = 'archived', archived_at = ?, updated_at = ? 
		WHERE vault_id = ? AND archived_at IS NULL AND path NOT IN (%s)
	`, strings.Join(placeholders, ","))

	res, err := r.Writer().ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("failed to archive cards not in list: %w", err)
	}
	return res.RowsAffected()
}

// FindArchivedByMinHash scans archived cards in a vault to find any previously deleted card
// with Jaccard similarity >= threshold against the candidate MinHash signature.
func (r *CardRepo) FindArchivedByMinHash(ctx context.Context, vaultID string, minhash []byte, threshold float64) (*Card, float64, error) {
	query := `
		SELECT c.id, c.vault_id, c.path, c.title, c.lifecycle, c.enrolled, c.knowledge_state, 
		       c.importance, c.marked_for_review_at, c.current_revision_id, c.last_seen_at, c.updated_at, c.archived_at,
		       cr.minhash
		FROM cards c
		JOIN card_revisions cr ON c.current_revision_id = cr.id
		WHERE c.vault_id = ? AND c.archived_at IS NOT NULL
	`
	rows, err := r.Reader().QueryContext(ctx, query, vaultID)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query archived cards: %w", err)
	}
	defer rows.Close()

	var bestCard *Card
	var bestSim float64 = -1.0

	for rows.Next() {
		var c Card
		var enr int
		var candHash []byte
		err := rows.Scan(
			&c.ID, &c.VaultID, &c.Path, &c.Title, &c.Lifecycle, &enr, &c.KnowledgeState,
			&c.Importance, &c.MarkedForReviewAt, &c.CurrentRevisionID, &c.LastSeenAt, &c.UpdatedAt, &c.ArchivedAt,
			&candHash,
		)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to scan card: %w", err)
		}
		c.Enrolled = (enr == 1)

		sim := notes.JaccardSimilarity(minhash, candHash)
		if sim >= threshold && sim > bestSim {
			bestSim = sim
			bc := c
			bestCard = &bc
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("rows error: %w", err)
	}
	if bestCard == nil {
		return nil, 0, fmt.Errorf("no matching archived card found")
	}
	return bestCard, bestSim, nil
}

// RenameCard updates the path of an existing card within a vault and updates its updated_at timestamp.
func (r *CardRepo) RenameCard(ctx context.Context, vaultID, fromPath, toPath string, now int64) (*Card, error) {
	query := `
		UPDATE cards 
		SET path = ?, updated_at = ? 
		WHERE vault_id = ? AND path = ?
		RETURNING id, vault_id, path, title, lifecycle, enrolled, knowledge_state, 
		          importance, marked_for_review_at, current_revision_id, last_seen_at, updated_at, archived_at
	`
	row := r.Writer().QueryRowContext(ctx, query, toPath, now, vaultID, fromPath)
	c, err := scanCard(row)
	if err != nil {
		return nil, fmt.Errorf("failed to rename card: %w", err)
	}
	return c, nil
}

func scanCard(row *sql.Row) (*Card, error) {
	var c Card
	var enrolled int
	err := row.Scan(
		&c.ID, &c.VaultID, &c.Path, &c.Title, &c.Lifecycle, &enrolled, &c.KnowledgeState,
		&c.Importance, &c.MarkedForReviewAt, &c.CurrentRevisionID, &c.LastSeenAt, &c.UpdatedAt, &c.ArchivedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("card not found: %w", err)
		}
		return nil, fmt.Errorf("failed to get card: %w", err)
	}
	c.Enrolled = (enrolled == 1)
	return &c, nil
}
