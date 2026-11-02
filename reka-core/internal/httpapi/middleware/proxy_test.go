package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTrustedProxyChain(t *testing.T) {
	proxy, err := TrustedProxy([]string{"10.0.0.0/8", "127.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, peer, header, want string
		status                   int
	}{
		{"direct spoof", "203.0.113.7:123", "1.2.3.4", "203.0.113.7:123", 200},
		{"trusted edge", "10.1.2.3:123", "203.0.113.7", "203.0.113.7:0", 200},
		{"rightmost untrusted", "10.1.2.3:123", "1.2.3.4, 203.0.113.7, 10.4.5.6", "203.0.113.7:0", 200},
		{"malformed trusted", "10.1.2.3:123", "not-an-IP", "", 400},
		{"malformed direct ignored", "203.0.113.7:123", "garbage", "203.0.113.7:123", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			h := proxy(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r.RemoteAddr }))
			r := httptest.NewRequest("GET", "https://example.test", nil)
			r.RemoteAddr = tc.peer
			r.Header.Set("X-Forwarded-For", tc.header)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status || got != tc.want {
				t.Fatalf("status=%d peer=%q", w.Code, got)
			}
		})
	}
	if _, err := TrustedProxy([]string{"everything"}); err == nil {
		t.Fatal("invalid CIDR accepted")
	}
}
