package auth

import (
	"context"

	storeAuth "github.com/aleemkin/reka/internal/auth/postgres"
)

// Repository defines the persistence operations required by the auth service.
type Repository interface {
	GetUserByID(ctx context.Context, id string) (*storeAuth.User, error)
	GetUserByGoogleID(ctx context.Context, id string) (*storeAuth.User, error)
	GetUserByEmail(ctx context.Context, email string) (*storeAuth.User, error)
	CreateUser(ctx context.Context, user *storeAuth.User) error
	UpsertGoogleUser(ctx context.Context, id, googleID, email, name, avatar string, now int64) (*storeAuth.User, error)

	CreateToken(ctx context.Context, token *storeAuth.AuthToken) error
	ValidateTokenHash(ctx context.Context, hash string, now int64) (*storeAuth.User, *storeAuth.AuthToken, error)
	ListTokensByUser(ctx context.Context, userID string) ([]*storeAuth.AuthToken, error)
	RevokeToken(ctx context.Context, userID, tokenID string, now int64) error

	SaveOAuthState(ctx context.Context, state *storeAuth.OAuthState) error
	ConsumeOAuthState(ctx context.Context, state string, now int64) (*storeAuth.OAuthState, error)
	SaveNativeGrant(ctx context.Context, grant *storeAuth.NativeGrant) error
	ExchangeNativeGrant(ctx context.Context, hash, client, redirect, challenge string, now int64, token *storeAuth.AuthToken) (*storeAuth.User, error)

	PruneExpired(ctx context.Context, now int64, limit int) error
}
