package httputil

import (
	"context"
	"errors"
	"github.com/aleemkin/reka-core/internal/speech/audio"
	"io"
	"log/slog"
	"net/http"
	"time"
)

const MaxAudioBytes int64 = 32 << 20

func ReadAudio(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	// The router may install a smaller configured cap. Nesting preserves that cap.
	if r.ContentLength > MaxAudioBytes {
		return nil, &http.MaxBytesError{Limit: MaxAudioBytes}
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxAudioBytes)
	return io.ReadAll(r.Body)
}
func AudioReadError(w http.ResponseWriter, err error) {
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		WriteJSONError(w, http.StatusRequestEntityTooLarge, "audio payload too large", "")
		return
	}
	WriteJSONError(w, http.StatusBadRequest, "invalid audio payload", "")
}

func AudioProcessError(w http.ResponseWriter, err error, contexts ...context.Context) {
	ctx := context.Background()
	if len(contexts) > 0 && contexts[0] != nil {
		ctx = contexts[0]
	}
	var busy interface{ RetryAt() time.Time }
	if errors.As(err, &busy) {
		w.Header().Set("Retry-After", busy.RetryAt().UTC().Format(http.TimeFormat))
		WriteJSONError(w, http.StatusTooManyRequests, "speech temporarily unavailable", "")
		return
	}
	status, message := http.StatusInternalServerError, "audio processing failed"
	switch {
	case errors.Is(err, audio.ErrAudioTooLong) || errors.Is(err, audio.ErrAudioTooLarge):
		status, message = http.StatusRequestEntityTooLarge, "audio exceeds configured limits"
	case errors.Is(err, audio.ErrEmptyAudio) || errors.Is(err, audio.ErrUnsupportedAudioFormat):
		status, message = http.StatusBadRequest, "invalid audio payload"
	case errors.Is(err, context.DeadlineExceeded):
		status, message = http.StatusRequestTimeout, "audio processing timed out"
	}
	slog.ErrorContext(ctx, "audio processing failed", "status", status, "error", err)
	WriteJSONError(w, status, message, "")
}
