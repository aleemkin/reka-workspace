package httpapi

import (
	"errors"
	"net/http"

	"github.com/aleemkin/reka/internal/httpapi/httputil"
	"github.com/aleemkin/reka/internal/knowledge/notes"
)

// ListNotesHandler returns a paginated list of notes in a vault filtered by lifecycle status.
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
