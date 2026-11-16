// Package ai owns personal ChatGPT connections, model routing and request checkpoints.
package ai

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/store/db"
)

const DefaultModel = "gpt-6.1-sol"
const authOrigin = "https://auth.openai.com"
const apiOrigin = "https://api.openai.com/v1"

type Service struct {
	DB              db.Database
	HTTP            *http.Client
	AuthURL, APIURL string
	seal            cipher.AEAD
	mu              sync.Mutex
	keys            map[string]json.RawMessage
	keysUntil       time.Time
}

type Setting struct {
	Model     string `json:"model"`
	Reasoning string `json:"reasoning"`
}
type Credentials struct {
	ClientID     string `json:"client_id"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	Scope        string `json:"scope"`
	ExpiresIn    int64  `json:"expires_in"`
}
type Connection struct {
	Connected bool               `json:"connected"`
	ClientID  string             `json:"client_id,omitempty"`
	Email     string             `json:"email,omitempty"`
	Status    string             `json:"status"`
	Settings  map[string]Setting `json:"settings"`
}

type Error struct {
	Code   string
	Status int
	After  time.Time
}

func (e *Error) Error() string { return e.Code }

type pausedError struct{ cause *Error }

func (e pausedError) Error() string       { return e.cause.Error() }
func (e pausedError) Unwrap() error       { return e.cause }
func (e pausedError) PauseReason() string { return e.cause.Code }
func (e pausedError) RetryAt() time.Time {
	if !e.cause.After.IsZero() {
		return e.cause.After
	}
	return time.Now().Add(5 * time.Minute)
}
func failure(code string, status int) error { return &Error{Code: code, Status: status} }

func New(database db.Database, key string) (*Service, error) {
	s := &Service{DB: database, HTTP: &http.Client{Timeout: 5 * time.Minute}, AuthURL: authOrigin, APIURL: apiOrigin}
	if key != "" {
		raw, err := base64.StdEncoding.DecodeString(key)
		if err != nil || len(raw) != 32 {
			return nil, fmt.Errorf("CHATGPT_CREDENTIAL_KEY must be base64 of 32 bytes")
		}
		block, err := aes.NewCipher(raw)
		if err != nil {
			return nil, err
		}
		s.seal, err = cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}
func randomID() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func sessionHash(session string) string {
	h := sha256.Sum256([]byte(session))
	return hex.EncodeToString(h[:])
}
func (s *Service) encrypt(user string, v any) ([]byte, error) {
	if s.seal == nil {
		return nil, failure("chatgpt_not_configured", 503)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, s.seal.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return nil, err
	}
	return s.seal.Seal(nonce, nonce, raw, []byte(user)), nil
}
func (s *Service) decrypt(user string, raw []byte, v any) error {
	if s.seal == nil {
		return failure("chatgpt_not_configured", 503)
	}
	n := s.seal.NonceSize()
	if len(raw) < n {
		return errors.New("invalid encrypted credentials")
	}
	value, err := s.seal.Open(nil, raw[:n], raw[n:], []byte(user))
	if err != nil {
		return errors.New("credential decryption failed")
	}
	return json.Unmarshal(value, v)
}
func userID(ctx context.Context) (string, error) { p, e := identity.Require(ctx); return p.UserID, e }
func taskName(task string) string {
	switch task {
	case "extract_note":
		return "study"
	case "generate_questions":
		return "question"
	case "evaluate_attempt":
		return "judge"
	}
	return task
}
func validTask(task string) bool {
	return task == "study" || task == "question" || task == "judge" || task == "chat"
}
func (s *Service) Settings(ctx context.Context, user string) (map[string]Setting, error) {
	result := map[string]Setting{}
	for _, task := range []string{"study", "question", "judge", "chat"} {
		result[task] = Setting{DefaultModel, "low"}
	}
	rows, err := s.DB.Reader().QueryContext(ctx, `SELECT task,model,reasoning FROM ai_settings WHERE user_id=$1`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t string
		var v Setting
		if err = rows.Scan(&t, &v.Model, &v.Reasoning); err != nil {
			return nil, err
		}
		result[t] = v
	}
	return result, rows.Err()
}
func (s *Service) Configuration(ctx context.Context, user, task string) (Setting, error) {
	settings, err := s.Settings(ctx, user)
	if err != nil {
		return Setting{}, err
	}
	v, ok := settings[taskName(task)]
	if !ok {
		return v, errors.New("unknown task")
	}
	return v, nil
}
func (s *Service) Status(ctx context.Context) (Connection, error) {
	user, err := userID(ctx)
	if err != nil {
		return Connection{}, err
	}
	v := Connection{Status: "disconnected"}
	v.Settings, err = s.Settings(ctx, user)
	if err != nil {
		return v, err
	}
	err = s.DB.Reader().QueryRowContext(ctx, `SELECT client_id,email,status FROM ai_connections WHERE user_id=$1`, user).Scan(&v.ClientID, &v.Email, &v.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return v, nil
	}
	v.Connected = err == nil && v.Status == "connected"
	return v, err
}
func (s *Service) Disconnect(ctx context.Context) error {
	user, err := userID(ctx)
	if err != nil {
		return err
	}
	return s.DB.WriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, user); err != nil {
			return err
		}
		for _, table := range []string{"ai_connections", "ai_imports", "ai_model_checks"} {
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE user_id=$1", user); err != nil {
				return err
			}
		}
		return nil
	})
}
func (s *Service) doJSON(ctx context.Context, method, url, token string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return failure("provider_unavailable", 503)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return providerError(resp)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out)
}
func providerError(resp *http.Response) error {
	code := "provider_unavailable"
	status := 503
	switch resp.StatusCode {
	case 401:
		code = "chatgpt_reconnect_required"
		status = 409
	case 403:
		code = "model_or_scope_unavailable"
		status = 403
	case 429:
		code = "chatgpt_usage_limit"
		status = 429
	case 400:
		code = "model_request_rejected"
		status = 422
	case 404, 405:
		code = "endpoint_unavailable"
		status = 404
	}
	// Provider response bodies may contain user content or credentials; never log them.
	return &Error{Code: code, Status: status, After: time.Now().Add(5 * time.Minute)}
}
