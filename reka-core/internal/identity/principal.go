// Package identity carries authenticated tenant identity without depending on HTTP.
package identity

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/aleemkin/reka-core/internal/store/knowledge"
)

var (
	ErrUnauthenticated = errors.New("unauthorized")
	ErrNotFound        = errors.New("not found")
)

// Principal identifies one authenticated tenant. Empty principals never grant access.
type Principal struct{ UserID string }

type principalKey struct{}

func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok && strings.TrimSpace(p.UserID) != ""
}

func Require(ctx context.Context) (Principal, error) {
	p, ok := FromContext(ctx)
	if !ok {
		return Principal{}, ErrUnauthenticated
	}
	return p, nil
}

// AuthorizeVault conceals missing, ownerless, and other tenants' vaults alike.
func AuthorizeVault(ctx context.Context, repo *knowledge.VaultRepo, vaultID string) error {
	p, err := Require(ctx)
	if err != nil {
		return err
	}
	if repo == nil || vaultID == "" {
		return ErrNotFound
	}
	v, err := repo.GetVault(ctx, vaultID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if v == nil || v.UserID == "" || v.UserID != p.UserID {
		return ErrNotFound
	}
	return nil
}
