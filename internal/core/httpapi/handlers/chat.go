package handlers

import (
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/aleemkin/reka/internal/core/ai"
)

type chatHandlers struct{ service *ai.Service }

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
	var input ai.ChatInput
	if !decode(w, r, &input, 128<<10) {
		return
	}
	var outputMu sync.Mutex
	started := false
	streamStarted := make(chan struct{})
	stopHeartbeat, heartbeatStopped := make(chan struct{}), make(chan struct{})
	send := func(kind string, value any) error {
		outputMu.Lock()
		defer outputMu.Unlock()
		if r.Context().Err() != nil {
			return r.Context().Err()
		}
		if !started {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Accel-Buffering", "no")
			started = true
			close(streamStarted)
		}
		return event(w, kind, value)
	}
	go func() {
		defer close(heartbeatStopped)
		select {
		case <-streamStarted:
		case <-stopHeartbeat:
			return
		case <-r.Context().Done():
			return
		}
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopHeartbeat:
				return
			case <-r.Context().Done():
				return
			case <-ticker.C:
				outputMu.Lock()
				if started {
					_ = event(w, "heartbeat", map[string]bool{"waiting": true})
				}
				outputMu.Unlock()
			}
		}
	}()
	defer func() { close(stopHeartbeat); <-heartbeatStopped }()
	err := h.service.Reply(r.Context(), r.PathValue("id"), input, send)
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
	_ = send("error", map[string]string{"code": code})
}
