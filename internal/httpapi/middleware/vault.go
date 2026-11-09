package middleware

import (
	"net/http"

	"github.com/aleemkin/reka/internal/httpapi/httputil"
	"github.com/aleemkin/reka/internal/knowledge/vault"
)

// RequireVaultAccess verifies that the authenticated user possesses read/write permission for the target vault.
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
