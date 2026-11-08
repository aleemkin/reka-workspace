package middleware

import (
	"net/http"

	"github.com/aleemkin/reka/internal/core/httpapi/httputil"
	"github.com/aleemkin/reka/internal/core/service/vault"
)

// RequireVaultAccess wraps a vault-scoped handler func and validates that the authenticated
// user is authorized to access the vault specified in r.PathValue("id").
// If unauthorized, it responds with 404 Not Found to prevent leaking the existence of other users' vaults.
func RequireVaultAccess(vs *vault.Service, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vaultID := r.PathValue("id")
		if vaultID != "" && vs != nil {
			user, ok := UserFromContext(r.Context())
			if !ok {
				httputil.WriteJSONError(w, http.StatusUnauthorized, "unauthorized", "")
				return
			}

			if err := vs.AuthorizeVaultAccess(r.Context(), vaultID, user.ID); err != nil {
				httputil.WriteServiceError(w, err, "vault not found")
				return
			}
		}

		next(w, r)
	}
}
