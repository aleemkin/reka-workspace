package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/aleemkin/reka/internal/core/httpapi/httputil"
)

func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/ai/requests", func(w http.ResponseWriter, r *http.Request) {
		requests, err := s.PendingRequests(r.Context())
		respond(w, map[string]any{"requests": requests}, err)
	})
	mux.HandleFunc("POST /api/v1/ai/requests/{id}/recover", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			AcceptDuplicateUsage bool `json:"accept_duplicate_usage"`
		}
		if !decode(w, r, &input, 4096) {
			return
		}
		err := s.RecoverRequest(r.Context(), r.PathValue("id"), input.AcceptDuplicateUsage)
		respond(w, map[string]bool{"recovered": err == nil}, err)
	})
	mux.HandleFunc("GET /api/v1/ai/connection", func(w http.ResponseWriter, r *http.Request) { v, e := s.Status(r.Context()); respond(w, v, e) })
	mux.HandleFunc("POST /api/v1/ai/connection/start", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Host string `json:"phone_host_id"`
		}
		if !decode(w, r, &input, 4096) {
			return
		}
		v, e := s.BeginImport(r.Context(), r.Header.Get("Authorization"), input.Host)
		respond(w, v, e)
	})
	mux.HandleFunc("POST /api/v1/ai/connection/import", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			ID          string      `json:"id"`
			Credentials Credentials `json:"credentials"`
		}
		if !decode(w, r, &input, 1<<20) {
			return
		}
		e := s.Import(r.Context(), r.Header.Get("Authorization"), input.ID, input.Credentials)
		respond(w, map[string]bool{"connected": e == nil}, e)
	})
	mux.HandleFunc("POST /api/v1/ai/connection/check", func(w http.ResponseWriter, r *http.Request) {
		user, e := userID(r.Context())
		if e != nil {
			respond(w, nil, e)
			return
		}
		setting, e := s.Configuration(r.Context(), user, "study")
		if e == nil {
			e = s.SaveSetting(r.Context(), "study", setting)
		}
		if e == nil {
			_, e = s.DB.Writer().ExecContext(r.Context(), `UPDATE ai_connections SET verified_at=$1 WHERE user_id=$2`, time.Now().UnixMilli(), user)
		}
		if e == nil {
			_, e = s.DB.Writer().ExecContext(r.Context(), `UPDATE jobs SET run_after=$1,blocked_reason='' WHERE tenant_id=$2 AND status='queued' AND blocked_reason IN ('chatgpt_connection_required','chatgpt_reconnect_required')`, time.Now().UnixMilli(), user)
		}
		respond(w, map[string]bool{"verified": e == nil}, e)
	})
	mux.HandleFunc("DELETE /api/v1/ai/connection", func(w http.ResponseWriter, r *http.Request) {
		respond(w, map[string]bool{"disconnected": true}, s.Disconnect(r.Context()))
	})
	mux.HandleFunc("GET /api/v1/ai/models", func(w http.ResponseWriter, r *http.Request) {
		user, e := userID(r.Context())
		if e != nil {
			respond(w, nil, e)
			return
		}
		v, e := s.Models(r.Context(), user)
		respond(w, map[string]any{"models": v}, e)
	})
	mux.HandleFunc("PATCH /api/v1/ai/settings/{task}", func(w http.ResponseWriter, r *http.Request) {
		var v Setting
		if !decode(w, r, &v, 4096) {
			return
		}
		e := s.SaveSetting(r.Context(), r.PathValue("task"), v)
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
		out, e := s.Preflight(r.Context(), v.Title, v.Content)
		respond(w, out, e)
	})
	mux.HandleFunc("POST /api/v1/chats", s.createThreadHTTP)
	mux.HandleFunc("GET /api/v1/chats", s.listThreadsHTTP)
	mux.HandleFunc("GET /api/v1/chats/{id}", s.readThreadHTTP)
	mux.HandleFunc("DELETE /api/v1/chats/{id}", s.deleteThreadHTTP)
	mux.HandleFunc("POST /api/v1/chats/{id}/messages", s.messageHTTP)
}
func decode(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	if err := httputil.DecodeJSONWithLimit(w, r, v, limit); err != nil {
		respond(w, nil, failure("invalid_request", 400))
		return false
	}
	return true
}
func respond(w http.ResponseWriter, v any, err error) {
	if err != nil {
		status := 500
		message := "operation_unavailable"
		var e *Error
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
	data, _ := json.Marshal(v)
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, data); err != nil {
		return err
	}
	return http.NewResponseController(w).Flush()
}
func (s *Service) Maintenance(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		cleanup, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := s.expire(cleanup)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "AI expiry cleanup failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) expire(ctx context.Context) error {
	now := time.Now().UnixMilli()
	if _, err := s.DB.Writer().ExecContext(ctx, `DELETE FROM chat_threads WHERE expires_at<=$1`, now); err != nil {
		return err
	}
	_, err := s.DB.Writer().ExecContext(ctx, `DELETE FROM ai_imports WHERE expires_at<=$1`, now)
	return err
}
