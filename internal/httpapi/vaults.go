package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/aleemkin/reka/internal/httpapi/httputil"
	"github.com/aleemkin/reka/internal/httpapi/middleware"
	"github.com/aleemkin/reka/internal/knowledge/vault"
	vaultdb "github.com/aleemkin/reka/internal/knowledge/vault/postgres"
	"github.com/aleemkin/reka/internal/model"
)

func ListVaultsHandler(vs *vault.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := middleware.UserFromContext(r.Context())
		if !ok {
			httputil.WriteJSONError(w, http.StatusUnauthorized, "unauthorized", "")
			return
		}

		vaults, err := vs.ListVaults(r.Context(), user.ID)
		if err != nil {
			httputil.WriteJSONError(w, http.StatusInternalServerError, "failed to list vaults", "")
			return
		}

		if vaults == nil {
			vaults = []*vaultdb.Vault{}
		}

		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"vaults": vaults,
		})
	}
}

type CreateVaultRequest struct {
	VaultID string `json:"vault_id,omitempty"`

	Name string `json:"name"`
}

func CreateVaultHandler(vs *vault.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req CreateVaultRequest
		if err := httputil.DecodeJSON(w, r, &req); err != nil {
			httputil.WriteJSONError(w, http.StatusBadRequest, "invalid request json", "")
			return
		}

		if strings.TrimSpace(req.Name) == "" {
			httputil.WriteJSONError(w, http.StatusBadRequest, "vault name cannot be empty", "")
			return
		}

		if req.VaultID == "" {
			req.VaultID = model.NewULIDGen().NewID()
		}

		userID := ""
		if user, ok := middleware.UserFromContext(r.Context()); ok {
			userID = user.ID
		}

		if err := vs.UpsertVaultWithUser(r.Context(), req.VaultID, userID, req.Name); err != nil {
			httputil.WriteServiceError(w, err, "vault not found")
			return
		}

		v, err := vs.GetVault(r.Context(), req.VaultID)
		if err != nil {
			httputil.WriteServiceError(w, err, "vault not found")
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"vault": v})
	}
}

func GetVaultHandler(vs *vault.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vaultID := r.PathValue("id")
		if vaultID == "" {
			httputil.WriteJSONError(w, http.StatusBadRequest, "missing vault id", "")
			return
		}

		v, err := vs.GetVault(r.Context(), vaultID)
		if err != nil {
			httputil.WriteServiceError(w, err, "vault not found")
			return
		}

		settings, err := vs.GetSettings(r.Context(), vaultID)
		if err != nil {
			httputil.WriteServiceError(w, err, "vault not found")
			return
		}

		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"vault":    v,
			"settings": settings,
		})
	}
}

func UpdateVaultSettingsHandler(vs *vault.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vaultID := r.PathValue("id")
		if vaultID == "" {
			httputil.WriteJSONError(w, http.StatusBadRequest, "missing vault id", "")
			return
		}

		if user, ok := middleware.UserFromContext(r.Context()); ok {
			if err := vs.AuthorizeVaultAccess(r.Context(), vaultID, user.ID); err != nil {
				httputil.WriteServiceError(w, err, "vault not found")
				return
			}
		}

		var patch vault.SettingsPatch
		if err := httputil.DecodeJSON(w, r, &patch); err != nil {
			httputil.WriteJSONError(w, http.StatusBadRequest, "invalid request json", "")
			return
		}

		updated, err := vs.UpdateSettings(r.Context(), vaultID, patch)
		if err != nil {
			if errors.Is(err, vault.ErrInvalidSettings) {
				httputil.WriteJSONError(w, http.StatusBadRequest, "invalid vault settings", "")
			} else {
				httputil.WriteServiceError(w, err, "vault not found")
			}
			return
		}

		httputil.WriteJSON(w, http.StatusOK, map[string]any{"settings": updated})
	}
}
