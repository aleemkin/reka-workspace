package handlers

import (
	"net/http"
	"time"

	"github.com/aleemkin/reka/internal/core/httpapi/httputil"
)

// HealthResponse represents diagnostic and identification information returned by /healthz.
type HealthResponse struct {
	Status    string `json:"status"`
	ServerID  string `json:"server_id"`
	Version   string `json:"version"`
	SPKIPin   string `json:"spki_pin,omitempty"`
	TLSMode   string `json:"tls_mode"`
	Host      string `json:"host"`
	UptimeSec int64  `json:"uptime_sec"`
	Time      int64  `json:"time"`
}

// HealthHandler returns an HTTP handler func that reports the service health.
func HealthHandler(serverID, version, spkiPin, host string, startTime time.Time) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp := HealthResponse{
			Status:    "ok",
			ServerID:  serverID,
			Version:   version,
			SPKIPin:   spkiPin,
			Host:      host,
			UptimeSec: int64(time.Since(startTime).Seconds()),
			Time:      time.Now().UnixMilli(),
		}
		resp.TLSMode = "pinned"
		if spkiPin == "" {
			resp.TLSMode = "webpki"
		}
		httputil.WriteJSON(w, http.StatusOK, resp)
	}
}
