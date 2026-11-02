package middleware

import (
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/aleemkin/reka-core/internal/httpapi/httputil"
)

// Recovery wraps an HTTP handler with panic recovery, preventing process crashes and
// returning a standardized JSON 500 error response.
func Recovery(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					stack := debug.Stack()
					if logger != nil {
						logger.Error("panic recovered in http handler",
							"panic", rec,
							"method", r.Method,
							"path", r.URL.Path,
							"stack", string(stack),
						)
					}
					httputil.WriteJSONError(w, http.StatusInternalServerError, "internal server error", "an unexpected error occurred")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}
