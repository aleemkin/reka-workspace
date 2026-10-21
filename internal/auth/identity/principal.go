package identity

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	vaultdb "github.com/aleemkin/reka/internal/knowledge/vault/postgres"
)

var (
	ErrUnauthenticated = errors.New("unauthorized")
	ErrNotFound        = errors.New("not found")
)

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

func AuthorizeVault(ctx context.Context, repo *vaultdb.VaultRepo, vaultID string) error {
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
