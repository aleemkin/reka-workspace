// Package ai manages model generation, token budgets, and provider connections.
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
	"net/http"
	"time"

	"github.com/aleemkin/reka/internal/ai/openai"
	aidb "github.com/aleemkin/reka/internal/ai/postgres"
	"github.com/aleemkin/reka/internal/auth/identity"
	"github.com/aleemkin/reka/internal/platform/postgres/db"
)

// DefaultModel is the fallback model slug used when none is configured by the user.
const DefaultModel = "gpt-6.1-sol"
const authOrigin = "https://auth.openai.com"
const apiOrigin = "https://api.openai.com/v1"

// Service manages provider credentials and executes model requests.
type Service struct {
	DB              db.Database
	HTTP            *http.Client
	AuthURL, APIURL string
	providerURLs    map[string]string
	seal            cipher.AEAD
	verifier        openai.IdentityVerifier
}

// Setting specifies the chosen model slug and reasoning effort for an AI task.
type Setting = aidb.Setting

// Credentials holds OAuth tokens for user-authenticated OpenAI access.
type Credentials struct {
	ClientID     string `json:"client_id"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	Scope        string `json:"scope"`
	ExpiresIn    int64  `json:"expires_in"`
}

// Connection summarizes the active connection status and settings for a user.
type Connection struct {
	Connected bool               `json:"connected"`
	ClientID  string             `json:"client_id,omitempty"`
	Email     string             `json:"email,omitempty"`
	Status    string             `json:"status"`
	Settings  map[string]Setting `json:"settings"`
	Provider  ProviderStatus     `json:"provider"`
}

// Error represents an application-level AI error with HTTP status and retry backoff.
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
	v.Provider.Mode = subscriptionMode
	connection, err := aidb.ConnectionStatus(ctx, s.DB.Reader(), user)
	if errors.Is(err, sql.ErrNoRows) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	v.ClientID, v.Email, v.Status = connection.ClientID, connection.Email, connection.Status
	var stored storedConnection
	if err = s.decrypt(user, connection.Credentials, &stored); err != nil {
		return v, err
	}
	v.Provider = stored.providerStatus()
	v.Connected = v.Status == "connected"
	return v, err
}
func (s *Service) Disconnect(ctx context.Context) error {
	user, err := userID(ctx)
	if err != nil {
		return err
	}
	return s.DB.WriteTx(ctx, func(tx *sql.Tx) error {
		if err := aidb.LockUser(ctx, tx, user); err != nil {
			return err
		}
		stored, err := s.lockConnection(ctx, tx, user)
		if err != nil {
			return err
		}
		stored.Credentials = Credentials{}
		if err = s.saveProvider(ctx, tx, user, stored, true); err != nil {
			return err
		}
		if err := aidb.DeleteImports(ctx, tx, user); err != nil {
			return err
		}
		return aidb.DeleteModelChecks(ctx, tx, user)
	})
}
