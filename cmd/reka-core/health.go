package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/aleemkin/reka/internal/core/health"
	"github.com/aleemkin/reka/internal/core/store/postgres"
)

// runHealth checks for operational failures and reports them to the alert
// webhook named by ALERT_WEBHOOK_FILE. It exits non-zero when it finds any.
func runHealth(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: reka-core health (the database comes from DATABASE_URL)")
	}
	database, err := postgres.Open(os.Getenv("DATABASE_URL"), nil)
	if err != nil {
		return err
	}
	defer database.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	findings, err := health.Check(ctx, database.Reader(), time.Now())
	if err != nil {
		return err
	}
	if len(findings) == 0 {
		fmt.Println(`{"event":"reka_health","status":"ok"}`)
		return nil
	}
	alert := healthAlert(os.Getenv("SERVICE_INSTANCE_ID"), findings)
	fmt.Println(string(alert))
	if err := sendAlert(ctx, os.Getenv("ALERT_WEBHOOK_FILE"), alert); err != nil {
		return err
	}
	return fmt.Errorf("%d health checks failed", len(findings))
}

// healthAlert carries the summary as "text" and "content" so Slack and
// Discord webhooks display it, plus the structured findings.
func healthAlert(instance string, findings []health.Finding) []byte {
	lines := []string{"Reka health (" + instance + "):"}
	for _, f := range findings {
		lines = append(lines, "- "+f.Detail)
	}
	summary := strings.Join(lines, "\n")
	body, _ := json.Marshal(map[string]any{"event": "reka_health", "instance_id": instance, "text": summary, "content": summary, "findings": findings})
	return body
}

// sendAlert posts to the HTTPS URL stored in file. A missing or empty file
// means no webhook is configured; the alert is still printed to the log.
func sendAlert(ctx context.Context, file string, body []byte) error {
	if file == "" {
		return nil
	}
	raw, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	endpoint := strings.TrimSpace(string(raw))
	if endpoint == "" {
		return nil
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return errors.New("alert webhook must be an HTTPS URL without credentials")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := (&http.Client{Timeout: 10 * time.Second}).Do(request)
	if err != nil {
		return fmt.Errorf("sending alert: %w", err)
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	if response.StatusCode >= 300 {
		return fmt.Errorf("alert webhook answered %d", response.StatusCode)
	}
	return nil
}
