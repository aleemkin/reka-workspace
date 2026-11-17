package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRouterCORS(t *testing.T) {
	router := NewRouter(RouterConfig{})
	for method, status := range map[string]int{"OPTIONS": http.StatusNoContent, "GET": http.StatusOK} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, "/healthz", nil))
		if rec.Code != status || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("%s: status=%d headers=%v", method, rec.Code, rec.Header())
		}
	}
}
