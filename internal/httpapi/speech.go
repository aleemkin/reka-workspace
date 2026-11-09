package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/aleemkin/reka/internal/auth/identity"
	"github.com/aleemkin/reka/internal/httpapi/httputil"
	"github.com/aleemkin/reka/internal/httpapi/service"
	"github.com/aleemkin/reka/internal/speech/tts"
)

// RegisterReadAloud mounts endpoints for user speech settings, voice previews, and attempt TTS audio generation.
func RegisterReadAloud(mux *http.ServeMux, speechSvc *service.SpeechService) {
	if speechSvc == nil {
		return
	}
	h := readAloud{svc: speechSvc}
	mux.HandleFunc("GET /api/v1/me/speech-settings", h.settings)
	mux.HandleFunc("PATCH /api/v1/me/speech-settings", h.settings)
	mux.HandleFunc("GET /api/v1/speech/previews/"+tts.ModelVersion+"/{voice}", h.preview)
	mux.HandleFunc("GET /api/v1/attempts/{id}/speech", h.speech)
	mux.HandleFunc("POST /api/v1/attempts/{id}/speech", h.speech)
}

type readAloud struct {
	svc *service.SpeechService
}

func readSpeechJSON(w http.ResponseWriter, r *http.Request, value any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
	decoder.DisallowUnknownFields()
	if decoder.Decode(value) != nil || decoder.Decode(new(any)) != io.EOF {
		httputil.WriteJSONError(w, 400, "invalid speech request", "")
		return false
	}
	return true
}

func (h readAloud) settings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, err := identity.Require(r.Context())
	if err != nil {
		httputil.WriteServiceError(w, err, "speech settings unavailable")
		return
	}
	var settings struct {
		Voice string `json:"voice_id"`
	}
	if r.Method == http.MethodPatch {
		if !readSpeechJSON(w, r, &settings) {
			return
		}
		voice, err := h.svc.SetVoice(r.Context(), user.UserID, settings.Voice)
		if err != nil {
			if errors.Is(err, service.ErrUnknownVoice) {
				httputil.WriteJSONError(w, 400, "unknown speech voice", "")
				return
			}
			httputil.WriteServiceError(w, err, "speech settings unavailable")
			return
		}
		settings.Voice = voice
	} else {
		voice, err := h.svc.GetVoice(r.Context(), user.UserID)
		if err != nil {
			httputil.WriteServiceError(w, err, "speech settings unavailable")
			return
		}
		settings.Voice = voice
	}
	httputil.WriteJSON(w, 200, settings)
}

func (h readAloud) preview(w http.ResponseWriter, r *http.Request) {
	if _, err := identity.Require(r.Context()); err != nil {
		httputil.WriteServiceError(w, err, "preview unavailable")
		return
	}
	if !h.svc.HasClient() {
		httputil.WriteJSONError(w, 503, "speech service is not configured", "")
		return
	}
	voice := r.PathValue("voice")
	if !tts.ValidVoice(voice) {
		http.NotFound(w, r)
		return
	}
	response, err := h.svc.Preview(r.Context(), voice)
	if err != nil {
		httputil.WriteJSONError(w, 503, "voice preview unavailable", "")
		return
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		httputil.WriteJSONError(w, 503, "voice preview unavailable", "")
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = io.Copy(w, response.Body)
}

func (h readAloud) speech(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store, no-transform")
	user, err := identity.Require(r.Context())
	if err != nil {
		httputil.WriteServiceError(w, err, "speech unavailable")
		return
	}
	if !h.svc.HasClient() {
		httputil.WriteJSONError(w, 503, "speech service is not configured", "")
		return
	}
	kind := r.URL.Query().Get("kind")
	if r.Method == http.MethodPost {
		var input struct {
			Kind string `json:"kind"`
		}
		if !readSpeechJSON(w, r, &input) {
			return
		}
		kind = input.Kind
	}
	if kind != "question" && kind != "feedback" {
		httputil.WriteJSONError(w, 400, "unknown speech content kind", "")
		return
	}
	text, err := h.svc.Text(r.Context(), r.PathValue("id"), kind)
	if err != nil {
		if errors.Is(err, service.ErrInvalidSpeechContent) {
			httputil.WriteJSONError(w, 422, "speech content is empty or too long", "")
			return
		}
		httputil.WriteServiceError(w, err, "speech content unavailable")
		return
	}
	voice, err := h.svc.GetVoice(r.Context(), user.UserID)
	if err != nil {
		httputil.WriteServiceError(w, err, "speech settings unavailable")
		return
	}
	revision := h.svc.Revision(voice, text)
	if r.Method == http.MethodGet {
		httputil.WriteJSON(w, 200, map[string]string{"revision": revision})
		return
	}
	response, err := h.svc.Synthesize(r.Context(), user.UserID, text, voice)
	if err != nil {
		httputil.WriteJSONError(w, 503, "speech service unavailable", "")
		return
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", "3")
		httputil.WriteJSONError(w, 429, "speech service is busy or rate limited", "")
		return
	}
	if response.StatusCode != 200 {
		httputil.WriteJSONError(w, 503, "speech service unavailable", "")
		return
	}
	_ = h.svc.StreamAudio(w, revision, response.Body)
}
