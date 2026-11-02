// This fixture sends synthetic OTLP through each local agent. No provider call.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const sensitive = "privacy-sentinel-must-not-leave-agent"

func wait(name string, fn func() bool) error {
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			fmt.Println(name + " verified")
			return nil
		}
		time.Sleep(time.Second)
	}
	return fmt.Errorf("timed out: %s", name)
}
func query(endpoint string) ([]byte, int, error) {
	c := &http.Client{Timeout: 3 * time.Second}
	r, _ := http.NewRequest(http.MethodGet, endpoint, nil)
	r.Header.Set("Accept", "application/json")
	response, err := c.Do(r)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	b, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	return b, response.StatusCode, err
}
func check() error {
	ids := make([]byte, 16)
	if _, err := rand.Read(ids); err != nil {
		return err
	}
	traceID := hex.EncodeToString(ids)
	now := time.Now()
	attr := func(k, v string) any { return map[string]any{"key": k, "value": map[string]string{"stringValue": v}} }
	for i, role := range []string{"core", "llm", "whisper", "commerce"} {
		socket := "/agents/" + role + "/run/telemetry/otel.sock"
		if err := wait(role+" protected UDS", func() bool {
			s, e := os.Stat(socket)
			return e == nil && s.Mode()&os.ModeSocket != 0 && s.Mode().Perm() == 0660
		}); err != nil {
			return err
		}
		spanID := fmt.Sprintf("%016x", i+1)
		span := map[string]any{"traceId": traceID, "spanId": spanID, "name": "smoke." + role, "kind": 1, "startTimeUnixNano": fmt.Sprint(now.Add(-time.Second).UnixNano()), "endTimeUnixNano": fmt.Sprint(now.UnixNano()), "attributes": []any{attr("url.full", sensitive), attr("operation", "smoke")}, "status": map[string]any{"code": 2, "message": sensitive}, "events": []any{map[string]any{"timeUnixNano": fmt.Sprint(now.UnixNano()), "name": sensitive}}}
		if i > 0 {
			span["parentSpanId"] = "0000000000000001"
		}
		payload := map[string]any{"resourceSpans": []any{map[string]any{"resource": map[string]any{"attributes": []any{attr("service.name", "reka-"+role), attr("note.content", sensitive)}}, "scopeSpans": []any{map[string]any{"scope": map[string]string{"name": "reka-smoke"}, "spans": []any{span}}}}}}
		tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}}
		c := &http.Client{Transport: tr, Timeout: 3 * time.Second}
		body, _ := json.Marshal(payload)
		if err := wait(role+" OTLP trace", func() bool {
			r, e := c.Post("http://unix/v1/traces", "application/json", bytes.NewReader(body))
			if e != nil {
				return false
			}
			response, _ := io.ReadAll(io.LimitReader(r.Body, 2048))
			r.Body.Close()
			if r.StatusCode != 200 {
				fmt.Fprintf(os.Stderr, "OTLP %s: %d %s\n", role, r.StatusCode, response)
			}
			return r.StatusCode == 200
		}); err != nil {
			return err
		}
		tr.CloseIdleConnections()
		f, err := os.OpenFile("/agents/"+role+"/logs/app-smoke.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0660)
		if err != nil {
			return err
		}
		err = json.NewEncoder(f).Encode(map[string]any{"time": now.UTC().Format(time.RFC3339Nano), "level": "INFO", "msg": "synthetic observability smoke", "service": "reka-" + role, "trace_id": traceID, "span_id": spanID, "token": sensitive, "transcript": sensitive, "error": sensitive})
		f.Close()
		if err != nil {
			return err
		}
	}
	if err := wait("Tempo cross-service trace and privacy", func() bool {
		b, status, e := query("http://reka-tempo:3200/api/traces/" + traceID)
		if e != nil || status != 200 || bytes.Contains(b, []byte(sensitive)) {
			return false
		}
		for _, role := range []string{"core", "llm", "whisper", "commerce"} {
			if !bytes.Contains(b, []byte("smoke."+role)) {
				return false
			}
		}
		return true
	}); err != nil {
		return err
	}
	for _, role := range []string{"core", "llm", "whisper", "commerce"} {
		q := url.Values{"query": {`{service_name="reka-` + role + `"} | json | trace_id="` + traceID + `"`}, "start": {fmt.Sprint(now.Add(-time.Minute).UnixNano())}, "end": {fmt.Sprint(time.Now().Add(time.Minute).UnixNano())}}
		if err := wait(role+" Loki correlated and redacted log", func() bool {
			b, status, e := query("http://reka-loki:3100/loki/api/v1/query_range?" + q.Encode())
			if e != nil || status != 200 || bytes.Contains(b, []byte(sensitive)) {
				return false
			}
			var r struct {
				Data struct {
					Result []json.RawMessage `json:"result"`
				} `json:"data"`
			}
			return json.Unmarshal(b, &r) == nil && len(r.Data.Result) > 0
		}); err != nil {
			return err
		}
	}
	password, err := os.ReadFile("/grafana-secret/password")
	if err != nil {
		return err
	}
	if err := wait("Grafana Loki query backend", func() bool {
		payload := map[string]any{"from": fmt.Sprint(now.Add(-time.Minute).UnixMilli()), "to": fmt.Sprint(time.Now().Add(time.Minute).UnixMilli()), "queries": []any{map[string]any{"refId": "A", "datasource": map[string]string{"type": "loki", "uid": "reka-loki"}, "expr": `{service_name="reka-core"} | json | trace_id="` + traceID + `"`, "queryType": "range", "intervalMs": 1000, "maxDataPoints": 1000}}}
		body, _ := json.Marshal(payload)
		r, _ := http.NewRequest("POST", "http://reka-grafana:3000/api/ds/query", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.SetBasicAuth("admin", strings.TrimSpace(string(password)))
		resp, e := (&http.Client{Timeout: 3 * time.Second}).Do(r)
		if e != nil {
			return false
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		return resp.StatusCode == 200 && bytes.Contains(b, []byte(traceID))
	}); err != nil {
		return err
	}
	for _, path := range []string{"/api/dashboards/uid/reka-operations", "/api/datasources/uid/reka-loki", "/api/datasources/uid/reka-tempo", "/api/v1/provisioning/alert-rules"} {
		if err := wait("Grafana "+path, func() bool {
			r, _ := http.NewRequest("GET", "http://reka-grafana:3000"+path, nil)
			r.SetBasicAuth("admin", strings.TrimSpace(string(password)))
			resp, e := (&http.Client{Timeout: 3 * time.Second}).Do(r)
			if e != nil {
				return false
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
			if resp.StatusCode != 200 {
				return false
			}
			if strings.Contains(path, "reka-loki") && !bytes.Contains(b, []byte("${__value.raw}")) {
				return false
			}
			if strings.Contains(path, "reka-tempo") && !bytes.Contains(b, []byte("${__trace.traceId}")) {
				return false
			}
			return true
		}); err != nil {
			return err
		}
	}
	ca, _ := os.ReadFile("/client-tls/ca.crt")
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(ca)
	unauth := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots}}}
	if r, err := unauth.Post("https://reka-telemetry:4318/v1/traces", "application/json", strings.NewReader("{}")); err == nil {
		r.Body.Close()
		return errors.New("gateway accepted an unauthenticated client")
	}
	fmt.Println("All four services: local UDS → mTLS OTLP → Tempo/Loki → Grafana; privacy, links, alerts and client authentication passed; metrics storage deferred.")
	return nil
}
func main() {
	if err := check(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
