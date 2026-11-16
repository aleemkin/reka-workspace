package handlers

import (
	"errors"
	"net/http"

	"github.com/aleemkin/reka/internal/core/httpapi/httputil"
	"github.com/aleemkin/reka/internal/core/notes"
)

// SyncManifestHandler handles POST /api/v1/vaults/{id}/sync/manifest.
func SyncManifestHandler(ss *notes.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vaultID := r.PathValue("id")
		if vaultID == "" {
			httputil.WriteJSONError(w, http.StatusBadRequest, "missing vault id", "")
			return
		}

		var req notes.ManifestRequest
		if err := httputil.DecodeJSON(w, r, &req); err != nil {
			httputil.WriteJSONError(w, http.StatusBadRequest, "invalid request json", "")
			return
		}

		result, err := ss.SyncManifest(r.Context(), vaultID, req)
		if err != nil {
			httputil.WriteJSONError(w, http.StatusInternalServerError, "failed to process manifest", "")
			return
		}

		httputil.WriteJSON(w, http.StatusOK, result)
	}
}

// SyncNotesHandler handles POST /api/v1/vaults/{id}/sync/notes.
func SyncNotesHandler(ss *notes.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vaultID := r.PathValue("id")
		if vaultID == "" {
			httputil.WriteJSONError(w, http.StatusBadRequest, "missing vault id", "")
			return
		}

		var req struct {
			Notes []notes.NoteUploadItem `json:"notes"`
		}
		if err := httputil.DecodeJSONWithLimit(w, r, &req, 32<<20); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				httputil.WriteJSONError(w, http.StatusRequestEntityTooLarge, "upload exceeds 32 MiB", "")
			} else {
				httputil.WriteJSONError(w, http.StatusBadRequest, "invalid request json", "")
			}
			return
		}

		results, err := ss.UploadNotes(r.Context(), vaultID, req.Notes)
		if err != nil {
			httputil.WriteJSONError(w, http.StatusInternalServerError, "failed to upload notes", "")
			return
		}

		httputil.WriteJSON(w, http.StatusOK, map[string]any{"results": results})
	}
}

// RenameNoteHandler handles POST /api/v1/vaults/{id}/notes/rename.
func RenameNoteHandler(ss *notes.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vaultID := r.PathValue("id")
		var req struct {
			OldPath string `json:"old_path"`
			NewPath string `json:"new_path"`
		}
		if err := httputil.DecodeJSON(w, r, &req); err != nil {
			httputil.WriteJSONError(w, http.StatusBadRequest, "invalid request json", "")
			return
		}

		res, err := ss.RenameNote(r.Context(), vaultID, req.OldPath, req.NewPath)
		if err != nil {
			httputil.WriteJSONError(w, http.StatusInternalServerError, "failed to rename note", "")
			return
		}
		httputil.WriteJSON(w, http.StatusOK, res)
	}
}

// ArchiveNoteHandler handles DELETE /api/v1/vaults/{id}/notes.
func ArchiveNoteHandler(ss *notes.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vaultID := r.PathValue("id")
		notePath := r.URL.Query().Get("path")
		if notePath == "" {
			httputil.WriteJSONError(w, http.StatusBadRequest, "missing path query param", "")
			return
		}

		if err := ss.DeleteNote(r.Context(), vaultID, notePath); err != nil {
			httputil.WriteJSONError(w, http.StatusInternalServerError, "failed to archive note", "")
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "archived"})
	}
}

// ListNotesHandler handles GET /api/v1/vaults/{id}/notes.
func ListNotesHandler(ss *notes.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vaultID := r.PathValue("id")
		limit := httputil.QueryInt(r, "limit", 50)
		cursor := r.URL.Query().Get("cursor")

		lifecycle := r.URL.Query().Get("lifecycle")
		if lifecycle == "" {
			lifecycle = "active"
		}
		if lifecycle == "all" {
			lifecycle = ""
		} else if lifecycle != "active" && lifecycle != "archived" && lifecycle != "excluded" {
			httputil.WriteJSONError(w, 400, "invalid lifecycle", "")
			return
		}
		if limit > 200 {
			limit = 200
		}
		notes, nextCursor, err := ss.ListNotes(r.Context(), vaultID, lifecycle, nil, limit, cursor)
		if err != nil {
			httputil.WriteJSONError(w, http.StatusInternalServerError, "failed to list notes", "")
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"notes": notes, "cursor": nextCursor})
	}
}

// PatchNoteHandler handles PATCH /api/v1/notes/{id}.
func PatchNoteHandler(ss *notes.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		noteID := r.PathValue("id")
		if _, err := ss.AuthorizeNote(r.Context(), noteID); err != nil {
			httputil.WriteServiceError(w, err, "note not found")
			return
		}
		var patch notes.NotePatch
		if err := httputil.DecodeJSON(w, r, &patch); err != nil {
			httputil.WriteJSONError(w, http.StatusBadRequest, "invalid request json", "")
			return
		}

		updated, err := ss.PatchNote(r.Context(), noteID, patch)
		if err != nil {
			httputil.WriteJSONError(w, http.StatusInternalServerError, "failed to update note", "")
			return
		}
		httputil.WriteJSON(w, http.StatusOK, updated)
	}
}

// RetryExtractionHandler re-queues extraction of a note whose last extraction
// failed. It answers 409 when the note's extraction has not failed.
func RetryExtractionHandler(ss *notes.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := ss.RetryExtraction(r.Context(), r.PathValue("id"))
		switch {
		case errors.Is(err, notes.ErrExtractionNotFailed):
			httputil.WriteJSONError(w, http.StatusConflict, "extraction has not failed", "")
		case err != nil:
			httputil.WriteServiceError(w, err, "note not found")
		default:
			httputil.WriteJSON(w, http.StatusAccepted, map[string]string{"extraction_state": "pending"})
		}
	}
}
