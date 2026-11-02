package handlers

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/aleemkin/reka-core/internal/httpapi/httputil"
	"github.com/aleemkin/reka-core/internal/speech"
	"github.com/aleemkin/reka-core/internal/speech/audio"
)

// AudioHealthResponse represents the health payload for the ASR service connection.
type AudioHealthResponse struct {
	Status    string `json:"status"`
	ASRURL    string `json:"asr_url"`
	LatencyMS int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// AudioHealthHandler creates an HTTP handler that verifies connectivity to the Whisper audio server.
func AudioHealthHandler(speechService *speech.Service, asrURL string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		var pingErr error
		if speechService != nil {
			pingErr = speechService.Ping(r.Context())
		}

		latency := time.Since(start).Milliseconds()

		resp := AudioHealthResponse{
			ASRURL:    asrURL,
			LatencyMS: latency,
		}

		if pingErr != nil {
			resp.Status = "unhealthy"
			slog.ErrorContext(r.Context(), "ASR health check failed", "error", pingErr)
			resp.Error = "ASR unavailable"
			httputil.WriteJSON(w, http.StatusServiceUnavailable, resp)
			return
		}

		resp.Status = "ok"
		httputil.WriteJSON(w, http.StatusOK, resp)
	})
}

// AudioTranscribeHandler creates an HTTP handler that accepts audio recordings and returns transcripts.
func AudioTranscribeHandler(speechService *speech.Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if speechService == nil {
			httputil.WriteJSONError(w, http.StatusServiceUnavailable, "speech service not configured", "")
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, audio.DefaultMaxBytes)
		var audioBytes []byte
		var language string
		var prompt string

		contentType := r.Header.Get("Content-Type")

		// 1. Check for multipart/form-data upload
		if strings.HasPrefix(contentType, "multipart/form-data") {
			if err := r.ParseMultipartForm(32 << 20); err != nil { // 32 MB max
				httputil.AudioReadError(w, err)
				return
			}
			defer r.MultipartForm.RemoveAll()
			file, _, err := r.FormFile("file")
			if err == nil {
				defer file.Close()
				audioBytes, err = io.ReadAll(io.LimitReader(file, audio.DefaultMaxBytes+1))
				if err != nil {
					httputil.AudioReadError(w, err)
					return
				}
				if int64(len(audioBytes)) > audio.DefaultMaxBytes {
					httputil.AudioReadError(w, &http.MaxBytesError{Limit: audio.DefaultMaxBytes})
					return
				}
			}
			language = r.FormValue("language")
			prompt = r.FormValue("prompt")
		} else {
			// 2. Direct binary audio body
			var err error
			audioBytes, err = httputil.ReadAudio(w, r)
			if err != nil {
				httputil.AudioReadError(w, err)
				return
			}
			language = r.URL.Query().Get("language")
			prompt = r.URL.Query().Get("prompt")
		}

		if len(audioBytes) == 0 {
			httputil.WriteJSONError(w, http.StatusBadRequest, "missing audio payload", "")
			return
		}

		req := speech.TranscribeRequest{
			AudioData:     audioBytes,
			Language:      language,
			InitialPrompt: prompt,
		}

		result, err := speechService.ProcessAndTranscribe(r.Context(), req)
		if err != nil {
			httputil.AudioProcessError(w, err, r.Context())
			return
		}

		httputil.WriteJSON(w, http.StatusOK, result)
	})
}
