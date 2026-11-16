package auth

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/aleemkin/reka/internal/core/store/db"
	"gorm.io/gorm/clause"
)

// AuthRepo manages persistence for users, bearer auth tokens, and OAuth states.
type AuthRepo struct {
	db.Handle
}

// NewAuthRepo initializes a new AuthRepo.
func NewAuthRepo(database db.Database) *AuthRepo {
	return &AuthRepo{Handle: db.NewHandle(database)}
}

// WithTx returns an AuthRepo operating within an active transaction.
func (r *AuthRepo) WithTx(tx db.DBTX) *AuthRepo {
	return &AuthRepo{Handle: r.Handle.WithTx(tx)}
}

func (r *AuthRepo) UpsertGoogleUser(ctx context.Context, id, google, email, name, avatar string, now int64) (*User, error) {
	user := &User{ID: id, GoogleID: google, Email: email, Name: name, AvatarURL: avatar, CreatedAt: now, UpdatedAt: now}
	err := r.Query(ctx).Table("users").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "google_id"}}, DoUpdates: clause.AssignmentColumns([]string{"email", "name", "avatar_url", "updated_at"})}).Create(user).Error
	if err != nil {
		return nil, err
	}
	return r.GetUserByGoogleID(ctx, google)
}
func (r *AuthRepo) CreateUser(ctx context.Context, user *User) error {
	return r.Query(ctx).Table("users").Create(user).Error
}
func (r *AuthRepo) GetUserByID(ctx context.Context, id string) (*User, error) {
	return db.One[User](r.Query(ctx).Table("users").Where("id = ?", id))
}
func (r *AuthRepo) GetUserByGoogleID(ctx context.Context, id string) (*User, error) {
	return db.One[User](r.Query(ctx).Table("users").Where("google_id = ?", id))
}
func (r *AuthRepo) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	var users []User
	if err := r.Query(ctx).Table("users").Where("email = ?", email).Limit(2).Find(&users).Error; err != nil {
		return nil, err
	}
	if len(users) == 0 {
		return nil, sql.ErrNoRows
	}
	if len(users) > 1 {
		return nil, ErrAmbiguousEmail
	}
	return &users[0], nil
}
func (r *AuthRepo) CreateToken(ctx context.Context, token *AuthToken) error {
	return r.Query(ctx).Table("auth_tokens").Create(token).Error
}
func (r *AuthRepo) ValidateTokenHash(ctx context.Context, hash string, now int64) (*User, *AuthToken, error) {
	token, err := db.One[AuthToken](r.Query(ctx).Table("auth_tokens").Where("token_hash = ? AND revoked_at IS NULL", hash))
	if err != nil {
		return nil, nil, err
	}
	if token.ExpiresAt != nil && *token.ExpiresAt <= now {
		return nil, nil, fmt.Errorf("token expired")
	}
	user, err := r.GetUserByID(ctx, token.UserID)
	if err != nil {
		return nil, nil, err
	}
	_ = r.Query(ctx).Table("auth_tokens").Where("id = ?", token.ID).Update("last_used_at", now).Error
	return user, token, nil
}
func (r *AuthRepo) ListTokensByUser(ctx context.Context, user string) ([]*AuthToken, error) {
	var tokens []*AuthToken
	err := r.Query(ctx).Table("auth_tokens").Where("user_id = ? AND revoked_at IS NULL", user).Order("created_at DESC").Find(&tokens).Error
	return tokens, err
}
func (r *AuthRepo) RevokeToken(ctx context.Context, user, id string, now int64) error {
	result := r.Query(ctx).Table("auth_tokens").Where("id = ? AND user_id = ? AND revoked_at IS NULL", id, user).Update("revoked_at", now)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("token not found or already revoked")
	}
	return nil
}
func (r *AuthRepo) SaveOAuthState(ctx context.Context, state *OAuthState) error {
	return r.Query(ctx).Table("oauth_states").Create(state).Error
}

// Delete and return consumes exactly once across replicas, including expired states.
func (r *AuthRepo) ConsumeOAuthState(ctx context.Context, state string, now int64) (*OAuthState, error) {
	var value OAuthState
	err := r.Query(ctx).Raw("DELETE FROM oauth_states WHERE state = ? RETURNING *", state).Scan(&value).Error
	if err != nil {
		return nil, err
	}
	if value.State == "" {
		return nil, sql.ErrNoRows
	}
	if value.ExpiresAt <= now {
		return nil, fmt.Errorf("oauth state expired")
	}
	return &value, nil
}
func (r *AuthRepo) SaveNativeGrant(ctx context.Context, grant *NativeGrant) error {
	return r.Query(ctx).Table("native_auth_grants").Create(grant).Error
}
func (r *AuthRepo) ExchangeNativeGrant(ctx context.Context, hash, client, redirect, challenge string, now int64, token *AuthToken) (*User, error) {
	var user *User
	err := r.DB().WriteTx(ctx, func(tx *sql.Tx) error {
		repo := r.WithTx(tx)
		if err := repo.Query(ctx).Raw(`DELETE FROM native_auth_grants WHERE code_hash=? AND client_id=? AND redirect_uri=? AND code_challenge=? AND expires_at>? RETURNING user_id`, hash, client, redirect, challenge, now).Row().Scan(&token.UserID); err != nil {
			return fmt.Errorf("invalid or expired authorization code: %w", err)
		}
		var err error
		user, err = repo.GetUserByID(ctx, token.UserID)
		if err != nil {
			return err
		}
		return repo.CreateToken(ctx, token)
	})
	return user, err
}
func (r *AuthRepo) PruneExpired(ctx context.Context, now int64, limit int) error {
	if limit <= 0 || limit > 256 {
		limit = 256
	}
	if err := r.Query(ctx).Exec(`DELETE FROM oauth_states WHERE state IN (SELECT state FROM oauth_states WHERE expires_at<=? ORDER BY expires_at LIMIT ?)`, now, limit).Error; err != nil {
		return err
	}
	return r.Query(ctx).Exec(`DELETE FROM native_auth_grants WHERE code_hash IN (SELECT code_hash FROM native_auth_grants WHERE expires_at<=? ORDER BY expires_at LIMIT ?)`, now, limit).Error
}
