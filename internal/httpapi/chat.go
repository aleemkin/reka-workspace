package httpapi

import (
	"errors"
	"net/http"

	"github.com/aleemkin/reka/internal/ai"
	"github.com/aleemkin/reka/internal/ai/tutor"
	"github.com/aleemkin/reka/internal/httpapi/service"
)

type chatHandlers struct {
	service *tutor.Service
	stream  *service.ChatStreamService
}

func registerTutor(mux *http.ServeMux, tutorSvc *tutor.Service) {
	chat := chatHandlers{
		service: tutorSvc,
		stream:  service.NewChatStreamService(tutorSvc),
	}
	mux.HandleFunc("POST /api/v1/chats", chat.createThreadHTTP)
	mux.HandleFunc("GET /api/v1/chats", chat.listThreadsHTTP)
	mux.HandleFunc("GET /api/v1/chats/{id}", chat.readThreadHTTP)
	mux.HandleFunc("DELETE /api/v1/chats/{id}", chat.deleteThreadHTTP)
	mux.HandleFunc("POST /api/v1/chats/{id}/messages", chat.messageHTTP)
}

func (h chatHandlers) createThreadHTTP(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ConceptID    string `json:"concept_id"`
		EvaluationID string `json:"evaluation_id"`
	}
	if !decode(w, r, &input, 4096) {
		return
	}
	thread, err := h.service.CreateThread(r.Context(), input.ConceptID, input.EvaluationID)
	respond(w, thread, err)
}

func (h chatHandlers) listThreadsHTTP(w http.ResponseWriter, r *http.Request) {
	threads, err := h.service.ListThreads(r.Context())
	respond(w, map[string]any{"threads": threads}, err)
}

func (h chatHandlers) readThreadHTTP(w http.ResponseWriter, r *http.Request) {
	thread, messages, err := h.service.ReadThread(r.Context(), r.PathValue("id"))
	respond(w, map[string]any{"thread": thread, "messages": messages}, err)
}

func (h chatHandlers) deleteThreadHTTP(w http.ResponseWriter, r *http.Request) {
	err := h.service.DeleteThread(r.Context(), r.PathValue("id"))
	respond(w, map[string]bool{"deleted": true}, err)
}

func (h chatHandlers) messageHTTP(w http.ResponseWriter, r *http.Request) {
	var input tutor.ChatInput
	if !decode(w, r, &input, 128<<10) {
		return
	}
	started := false
	err := h.stream.StreamReply(r.Context(), w, r.PathValue("id"), input, func() {
		started = true
	})
	if err == nil {
		return
	}
	if !started {
		respond(w, nil, err)
		return
	}
	code := "chat_unavailable"
	var problem *ai.Error
	if errors.As(err, &problem) {
		code = problem.Code
	}
	_ = service.SSEEvent(w, "error", map[string]string{"code": code})
}
