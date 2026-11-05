package handlers

import (
	"github.com/aleemkin/reka-core/internal/httpapi/httputil"
	"github.com/aleemkin/reka-core/internal/service/vault"
	"net/http"
)

func NoteContentHandler(s *vault.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		content, err := s.ReadNoteContent(r.Context(), r.PathValue("id"))
		if err != nil {
			httputil.WriteServiceError(w, err, "note content not found")
			return
		}
		httputil.WriteJSON(w, http.StatusOK, content)
	}
}
func ListConceptsHandler(s *vault.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		concepts, next, err := s.ReadConcepts(r.Context(), r.PathValue("id"), httputil.QueryInt(r, "limit", 100), r.URL.Query().Get("cursor"))
		if err != nil {
			httputil.WriteServiceError(w, err, "vault not found")
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"concepts": concepts, "next_cursor": next})
	}
}
