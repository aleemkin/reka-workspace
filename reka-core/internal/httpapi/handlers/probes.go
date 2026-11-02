package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/aleemkin/reka-core/internal/httpapi/httputil"
)

func Probe(check func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if check != nil && check(ctx) != nil {
			httputil.WriteJSONError(w, http.StatusServiceUnavailable, "unavailable", "")
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}
