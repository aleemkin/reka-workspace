package httpapi

import (
	"errors"
	"net/http"

	"github.com/aleemkin/reka/internal/ai"
	"github.com/aleemkin/reka/internal/auth/identity"
	"github.com/aleemkin/reka/internal/httpapi/httputil"
	"github.com/aleemkin/reka/internal/httpapi/service"
)

// RegisterAI mounts connection, settings, preflight, and checkpoint recovery routes.
func RegisterAI(mux *http.ServeMux, aiSvc *ai.Service) {
	mux.HandleFunc("GET /api/v1/ai/requests", func(w http.ResponseWriter, r *http.Request) {
		requests, err := aiSvc.PendingRequests(r.Context())
		respond(w, map[string]any{"requests": requests}, err)
	})
	mux.HandleFunc("POST /api/v1/ai/requests/{id}/recover", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			AcceptDuplicateUsage bool `json:"accept_duplicate_usage"`
		}
		if !decode(w, r, &input, 4096) {
			return
		}
		err := aiSvc.RecoverRequest(r.Context(), r.PathValue("id"), input.AcceptDuplicateUsage)
		respond(w, map[string]bool{"recovered": err == nil}, err)
	})
	mux.HandleFunc("GET /api/v1/ai/connection", func(w http.ResponseWriter, r *http.Request) { v, e := aiSvc.Status(r.Context()); respond(w, v, e) })
	mux.HandleFunc("PUT /api/v1/ai/provider", func(w http.ResponseWriter, r *http.Request) {
		var input ai.ProviderInput
		if !decode(w, r, &input, 8192) {
			return
		}
		status, err := aiSvc.SaveProvider(r.Context(), input)
		respond(w, status, err)
	})
	mux.HandleFunc("DELETE /api/v1/ai/provider/key", func(w http.ResponseWriter, r *http.Request) {
		status, err := aiSvc.RemoveAPIKey(r.Context())
		respond(w, status, err)
	})
	mux.HandleFunc("POST /api/v1/ai/connection/start", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Host string `json:"phone_host_id"`
		}
		if !decode(w, r, &input, 4096) {
			return
		}
		v, e := aiSvc.BeginImport(r.Context(), r.Header.Get("Authorization"), input.Host)
		respond(w, v, e)
	})
	mux.HandleFunc("POST /api/v1/ai/connection/import", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			ID          string         `json:"id"`
			Credentials ai.Credentials `json:"credentials"`
		}
		if !decode(w, r, &input, 1<<20) {
			return
		}
		e := aiSvc.Import(r.Context(), r.Header.Get("Authorization"), input.ID, input.Credentials)
		respond(w, map[string]bool{"connected": e == nil}, e)
	})
	mux.HandleFunc("POST /api/v1/ai/connection/check", func(w http.ResponseWriter, r *http.Request) {
		e := aiSvc.CheckConnection(r.Context())
		respond(w, map[string]bool{"verified": e == nil}, e)
	})
	mux.HandleFunc("DELETE /api/v1/ai/connection", func(w http.ResponseWriter, r *http.Request) {
		respond(w, map[string]bool{"disconnected": true}, aiSvc.Disconnect(r.Context()))
	})
	mux.HandleFunc("GET /api/v1/ai/models", func(w http.ResponseWriter, r *http.Request) {
		user, e := identity.Require(r.Context())
		if e != nil {
			respond(w, nil, e)
			return
		}
		v, e := aiSvc.Models(r.Context(), user.UserID)
		respond(w, map[string]any{"models": v}, e)
	})
	mux.HandleFunc("PATCH /api/v1/ai/settings/{task}", func(w http.ResponseWriter, r *http.Request) {
		var v ai.Setting
		if !decode(w, r, &v, 4096) {
			return
		}
		e := aiSvc.SaveSetting(r.Context(), r.PathValue("task"), v)
		respond(w, v, e)
	})
	mux.HandleFunc("POST /api/v1/ai/preflight", func(w http.ResponseWriter, r *http.Request) {
		var v struct {
			Title   string `json:"title"`
			Content string `json:"content"`
		}
		if !decode(w, r, &v, 32<<20) {
			return
		}
		out, e := aiSvc.Preflight(r.Context(), v.Title, v.Content)
		respond(w, out, e)
	})

}

func decode(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	if err := httputil.DecodeJSONWithLimit(w, r, v, limit); err != nil {
		respond(w, nil, &ai.Error{Code: "invalid_request", Status: 400})
		return false
	}
	return true
}

func respond(w http.ResponseWriter, v any, err error) {
	if err != nil {
		status := 500
		message := "operation_unavailable"
		var e *ai.Error
		if errors.As(err, &e) {
			status = e.Status
			message = e.Code
		}
		httputil.WriteJSONError(w, status, message, "")
		return
	}
	httputil.WriteJSON(w, 200, v)
}

func event(w http.ResponseWriter, kind string, v any) error {
	return service.SSEEvent(w, kind, v)
}
