package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/aleemkin/reka/internal/ai/tutor"
)

// ChatStreamService manages server-sent event streaming, heartbeats, and synchronization for tutor chat.
type ChatStreamService struct {
	service *tutor.Service
}

// NewChatStreamService constructs a new ChatStreamService instance.
func NewChatStreamService(service *tutor.Service) *ChatStreamService {
	return &ChatStreamService{service: service}
}

// StreamReply orchestrates reply generation and real-time SSE streaming with periodic heartbeats.
func (c *ChatStreamService) StreamReply(ctx context.Context, w http.ResponseWriter, threadID string, input tutor.ChatInput, onBeforeStream func()) error {
	var outputMu sync.Mutex
	started := false
	streamStarted := make(chan struct{})
	stopHeartbeat, heartbeatStopped := make(chan struct{}), make(chan struct{})

	send := func(kind string, value any) error {
		outputMu.Lock()
		defer outputMu.Unlock()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !started {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Accel-Buffering", "no")
			started = true
			if onBeforeStream != nil {
				onBeforeStream()
			}
			close(streamStarted)
		}
		return SSEEvent(w, kind, value)
	}

	go func() {
		defer close(heartbeatStopped)
		select {
		case <-streamStarted:
		case <-stopHeartbeat:
			return
		case <-ctx.Done():
			return
		}
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopHeartbeat:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				outputMu.Lock()
				if started {
					_ = SSEEvent(w, "heartbeat", map[string]bool{"waiting": true})
				}
				outputMu.Unlock()
			}
		}
	}()

	defer func() {
		close(stopHeartbeat)
		<-heartbeatStopped
	}()

	return c.service.Reply(ctx, threadID, input, send)
}

// SSEEvent formats and flushes a single Server-Sent Event frame.
func SSEEvent(w http.ResponseWriter, kind string, v any) error {
	data, _ := json.Marshal(v)
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, data); err != nil {
		return err
	}
	return http.NewResponseController(w).Flush()
}
