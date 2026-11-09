package httpapi

import (
	"net/http"
	"time"

	"github.com/aleemkin/reka/internal/httpapi/httputil"
)

type HealthResponse struct {
	Status    string `json:"status"`
	ServerID  string `json:"server_id"`
	Version   string `json:"version"`
	Host      string `json:"host"`
	UptimeSec int64  `json:"uptime_sec"`
	Time      int64  `json:"time"`
}

func HealthHandler(serverID, version, host string, startTime time.Time) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp := HealthResponse{
			Status:    "ok",
			ServerID:  serverID,
			Version:   version,
			Host:      host,
			UptimeSec: int64(time.Since(startTime).Seconds()),
			Time:      time.Now().UnixMilli(),
		}
		httputil.WriteJSON(w, http.StatusOK, resp)
	}
}
