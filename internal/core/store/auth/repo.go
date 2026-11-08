package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aleemkin/reka/internal/core/store/base"
	"github.com/aleemkin/reka/internal/core/store/db"
)

// AuthRepo manages persistence for users, bearer auth tokens, and OAuth states.
type AuthRepo struct {
	base.DBTXBase
}

// NewAuthRepo initializes a new AuthRepo.
func NewAuthRepo(db db.Database) *AuthRepo {
	return &AuthRepo{DBTXBase: base.NewDBTXBase(db)}
}

// WithTx returns an AuthRepo operating within an active transaction.
func (r *AuthRepo) WithTx(tx db.DBTX) *AuthRepo {
	return &AuthRepo{DBTXBase: base.NewTxDBTXBase(r.DB(), tx)}
}

// UpsertGoogleUser inserts or updates a user matched by their unique Google Subject ID.
func (r *AuthRepo) UpsertGoogleUser(ctx context.Context, id, googleID, email, name, avatarURL string, now int64) (*User, error) {
	query := `
		INSERT INTO users (id, google_id, email, name, avatar_url, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(google_id) DO UPDATE SET
			email = excluded.email,
			name = excluded.name,
			avatar_url = excluded.avatar_url,
			updated_at = excluded.updated_at
	`
	_, err := r.Writer().ExecContext(ctx, query, id, googleID, email, name, avatarURL, now, now)
	if err != nil {
		return nil, fmt.Errorf("upserting google user: %w", err)
	}

	return r.GetUserByGoogleID(ctx, googleID)
}

// CreateUser creates a user directly (e.g. for testing or CLI bootstrapping).
func (r *AuthRepo) CreateUser(ctx context.Context, u *User) error {
	query := `
		INSERT INTO users (id, google_id, email, name, avatar_url, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`
	_, err := r.Writer().ExecContext(ctx, query, u.ID, u.GoogleID, u.Email, u.Name, u.AvatarURL, u.CreatedAt, u.UpdatedAt)
	if err != nil {
		return fmt.Errorf("creating user: %w", err)
	}
	return nil
}

// GetUserByID retrieves a user by their internal ULID.
func (r *AuthRepo) GetUserByID(ctx context.Context, id string) (*User, error) {
	query := `SELECT id, google_id, email, name, avatar_url, created_at, updated_at FROM users WHERE id = ?`
	row := r.Reader().QueryRowContext(ctx, query, id)
	return scanUser(row)
}

// GetUserByGoogleID retrieves a user by their Google Subject ID.
func (r *AuthRepo) GetUserByGoogleID(ctx context.Context, googleID string) (*User, error) {
	query := `SELECT id, google_id, email, name, avatar_url, created_at, updated_at FROM users WHERE google_id = ?`
	row := r.Reader().QueryRowContext(ctx, query, googleID)
	return scanUser(row)
}

// GetUserByEmail retrieves a user by their email address.
func (r *AuthRepo) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	rows, err := r.Reader().QueryContext(ctx, `SELECT id, google_id, email, name, avatar_url, created_at, updated_at FROM users WHERE email = ? LIMIT 2`, email)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, sql.ErrNoRows
	}
	user, err := scanUser(rows)
	if err != nil {
		return nil, err
	}
	if rows.Next() {
		return nil, ErrAmbiguousEmail
	}
	return user, rows.Err()
}

func scanUser(row interface{ Scan(...any) error }) (*User, error) {
	var u User
	if err := row.Scan(&u.ID, &u.GoogleID, &u.Email, &u.Name, &u.AvatarURL, &u.CreatedAt, &u.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("user not found: %w", err)
		}
		return nil, fmt.Errorf("scanning user: %w", err)
	}
	return &u, nil
}

// CreateToken inserts a hashed auth token.
func (r *AuthRepo) CreateToken(ctx context.Context, token *AuthToken) error {
	query := `
		INSERT INTO auth_tokens (
			id, user_id, name, token_hash, token_prefix,
			created_at, expires_at, last_used_at, revoked_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := r.Writer().ExecContext(ctx, query,
		token.ID, token.UserID, token.Name, token.TokenHash, token.TokenPrefix,
		token.CreatedAt, token.ExpiresAt, token.LastUsedAt, token.RevokedAt,
	)
	if err != nil {
		return fmt.Errorf("inserting auth token: %w", err)
	}
	return nil
}

// ValidateTokenHash checks if a token hash is valid, active, and unexpired.
// Returns the associated User and AuthToken, updating last_used_at.
func (r *AuthRepo) ValidateTokenHash(ctx context.Context, tokenHash string, now int64) (*User, *AuthToken, error) {
	query := `
		SELECT t.id, t.user_id, t.name, t.token_prefix, t.created_at, t.expires_at, t.last_used_at, t.revoked_at,
		       u.id, u.google_id, u.email, u.name, u.avatar_url, u.created_at, u.updated_at
		FROM auth_tokens t
		JOIN users u ON t.user_id = u.id
		WHERE t.token_hash = ? AND t.revoked_at IS NULL
	`
	row := r.Reader().QueryRowContext(ctx, query, tokenHash)

	var t AuthToken
	var u User
	t.TokenHash = tokenHash

	err := row.Scan(
		&t.ID, &t.UserID, &t.Name, &t.TokenPrefix, &t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt, &t.RevokedAt,
		&u.ID, &u.GoogleID, &u.Email, &u.Name, &u.AvatarURL, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, fmt.Errorf("invalid or revoked token: %w", err)
		}
		return nil, nil, fmt.Errorf("querying token: %w", err)
	}

	if t.ExpiresAt != nil && *t.ExpiresAt <= now {
		return nil, nil, fmt.Errorf("token expired")
	}

	// Update last_used_at asynchronously/best-effort
	_, _ = r.Writer().ExecContext(ctx, "UPDATE auth_tokens SET last_used_at = ? WHERE id = ?", now, t.ID)

	return &u, &t, nil
}

// ListTokensByUser returns all active (unrevoked) tokens belonging to a user.
func (r *AuthRepo) ListTokensByUser(ctx context.Context, userID string) ([]*AuthToken, error) {
	query := `
		SELECT id, user_id, name, token_prefix, created_at, expires_at, last_used_at, revoked_at
		FROM auth_tokens
		WHERE user_id = ? AND revoked_at IS NULL
		ORDER BY created_at DESC
	`
	rows, err := r.Reader().QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("listing tokens: %w", err)
	}
	defer rows.Close()

	var tokens []*AuthToken
	for rows.Next() {
		var t AuthToken
		if err := rows.Scan(&t.ID, &t.UserID, &t.Name, &t.TokenPrefix, &t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt, &t.RevokedAt); err != nil {
			return nil, fmt.Errorf("scanning token: %w", err)
		}
		tokens = append(tokens, &t)
	}
	return tokens, rows.Err()
}

// RevokeToken marks an auth token as revoked.
func (r *AuthRepo) RevokeToken(ctx context.Context, userID, tokenID string, now int64) error {
	query := `
		UPDATE auth_tokens
		SET revoked_at = ?
		WHERE id = ? AND user_id = ? AND revoked_at IS NULL
	`
	res, err := r.Writer().ExecContext(ctx, query, now, tokenID, userID)
	if err != nil {
		return fmt.Errorf("revoking token: %w", err)
	}
	rowsAffected, _ := res.RowsAffected()
	if rowsAffected == 0 {
		return fmt.Errorf("token not found or already revoked")
	}
	return nil
}

// SaveOAuthState stores an ephemeral OAuth state and PKCE verifier.
func (r *AuthRepo) SaveOAuthState(ctx context.Context, s *OAuthState) error {
	query := `
		INSERT INTO oauth_states (state, redirect_uri, client_redirect, code_verifier, created_at, expires_at, client_id, client_state, client_challenge, login_intent)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := r.Writer().ExecContext(ctx, query, s.State, s.RedirectURI, s.ClientRedirect, s.CodeVerifier, s.CreatedAt, s.ExpiresAt, s.ClientID, s.ClientState, s.ClientChallenge, s.LoginIntent)
	if err != nil {
		return fmt.Errorf("saving oauth state: %w", err)
	}
	return nil
}

// ConsumeOAuthState retrieves and deletes an OAuth state atomically, verifying it has not expired.
func (r *AuthRepo) ConsumeOAuthState(ctx context.Context, state string, now int64) (*OAuthState, error) {
	query := `DELETE FROM oauth_states WHERE state = ? RETURNING state, redirect_uri, COALESCE(client_redirect, ''), code_verifier, created_at, expires_at, client_id, client_state, client_challenge,login_intent`
	var s OAuthState
	err := r.Writer().QueryRowContext(ctx, query, state).Scan(&s.State, &s.RedirectURI, &s.ClientRedirect, &s.CodeVerifier, &s.CreatedAt, &s.ExpiresAt, &s.ClientID, &s.ClientState, &s.ClientChallenge, &s.LoginIntent)
	if err != nil {
		return nil, fmt.Errorf("invalid oauth state: %w", err)
	}
	if s.ExpiresAt <= now {
		return nil, fmt.Errorf("oauth state expired")
	}
	return &s, nil
}

// SaveNativeGrant persists only the hash of a short-lived authorization code.
func (r *AuthRepo) SaveNativeGrant(ctx context.Context, g *NativeGrant) error {
	_, err := r.Writer().ExecContext(ctx, `INSERT INTO native_auth_grants (code_hash,user_id,client_id,redirect_uri,code_challenge,created_at,expires_at) VALUES (?,?,?,?,?,?,?)`, g.CodeHash, g.UserID, g.ClientID, g.RedirectURI, g.CodeChallenge, g.CreatedAt, g.ExpiresAt)
	return err
}

// ExchangeNativeGrant consumes a code and inserts its bearer credential in one transaction.
// A failed token insert rolls back code consumption, and mismatched PKCE never consumes it.
func (r *AuthRepo) ExchangeNativeGrant(ctx context.Context, codeHash, clientID, redirectURI, challenge string, now int64, token *AuthToken) (*User, error) {
	var user *User
	err := r.DB().WriteTx(ctx, func(tx *sql.Tx) error {
		repo := r.WithTx(tx)
		err := repo.Writer().QueryRowContext(ctx, `DELETE FROM native_auth_grants WHERE code_hash = ? AND client_id = ? AND redirect_uri = ? AND code_challenge = ? AND expires_at > ? RETURNING user_id`, codeHash, clientID, redirectURI, challenge, now).Scan(&token.UserID)
		if err != nil {
			return fmt.Errorf("invalid or expired authorization code: %w", err)
		}
		user, err = repo.GetUserByID(ctx, token.UserID)
		if err != nil {
			return err
		}
		return repo.CreateToken(ctx, token)
	})
	return user, err
}

// PruneExpired bounds cleanup so login traffic cannot grow expired state
// indefinitely or monopolize the writer with a large deletion.
func (r *AuthRepo) PruneExpired(ctx context.Context, now int64, limit int) error {
	if limit <= 0 || limit > 256 {
		limit = 256
	}
	if _, err := r.Writer().ExecContext(ctx, `DELETE FROM oauth_states WHERE state IN (SELECT state FROM oauth_states WHERE expires_at <= ? ORDER BY expires_at LIMIT ?)`, now, limit); err != nil {
		return err
	}
	_, err := r.Writer().ExecContext(ctx, `DELETE FROM native_auth_grants WHERE code_hash IN (SELECT code_hash FROM native_auth_grants WHERE expires_at <= ? ORDER BY expires_at LIMIT ?)`, now, limit)
	return err
}
