package handlers

import (
	"errors"
	"net/http"
	"strings"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/httpapi/httputil"
	"github.com/aleemkin/reka-core/internal/httpapi/middleware"
	"github.com/aleemkin/reka-core/internal/service/vault"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
)

// ListVaultsHandler handles GET /api/v1/vaults, returning all vaults owned by the authenticated user.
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
			vaults = []*knowledge.Vault{}
		}

		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"vaults": vaults,
		})
	}
}

// CreateVaultRequest defines the incoming JSON payload for registering or updating a knowledge vault.
type CreateVaultRequest struct {
	// VaultID is the unique identifier for the vault. Optional; generated if omitted.
	VaultID string `json:"vault_id,omitempty"`

	// Name is a human-readable title for the vault.
	Name string `json:"name"`
}

// CreateVaultHandler handles POST /api/v1/vaults, binding the created vault to the authenticated user.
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

// GetVaultHandler handles GET /api/v1/vaults/{id}.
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

// UpdateVaultSettingsHandler handles PATCH /api/v1/vaults/{id}/settings.
func UpdateVaultSettingsHandler(vs *vault.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vaultID := r.PathValue("id")
		if vaultID == "" {
			httputil.WriteJSONError(w, http.StatusBadRequest, "missing vault id", "")
			return
		}

		// Verify vault ownership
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
