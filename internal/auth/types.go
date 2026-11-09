package auth

import (
	storeAuth "github.com/aleemkin/reka/internal/auth/postgres"
)

// User represents an authenticated account.
type User = storeAuth.User

// AuthToken represents an API token or session record.
type AuthToken = storeAuth.AuthToken

// OAuthState represents a pending OAuth login transaction.
type OAuthState = storeAuth.OAuthState

// NativeGrant represents an authorization code grant for native apps.
type NativeGrant = storeAuth.NativeGrant

// ErrAmbiguousEmail indicates an email matches multiple accounts.
var ErrAmbiguousEmail = storeAuth.ErrAmbiguousEmail

// ErrNotFound indicates an account or token was not found.
var ErrNotFound = storeAuth.ErrNotFound
