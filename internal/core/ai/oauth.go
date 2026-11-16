package ai

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type ImportStart struct {
	ID          string `json:"id"`
	Nonce       string `json:"nonce"`
	ClientID    string `json:"client_id"`
	PhoneHostID string `json:"phone_host_id"`
	ExpiresAt   int64  `json:"expires_at"`
}

var hostPattern = regexp.MustCompile(`^urn:uuid:[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-4[0-9a-fA-F]{3}-[89aAbB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)

func validHost(host string) bool { return hostPattern.MatchString(host) }
func (s *Service) BeginImport(ctx context.Context, session, host string) (ImportStart, error) {
	user, err := userID(ctx)
	if err != nil {
		return ImportStart{}, err
	}
	if s.seal == nil {
		return ImportStart{}, failure("chatgpt_not_configured", 503)
	}
	if !validHost(host) {
		return ImportStart{}, failure("invalid_phone_host", 400)
	}
	// Establish the VM's identity before any credential transfer. Never import a phone ID.
	if _, err = s.DB.Writer().ExecContext(ctx, `INSERT INTO ai_hosts(name,host_id) VALUES('vm',$1) ON CONFLICT DO NOTHING`, "urn:uuid:"+uuid()); err != nil {
		return ImportStart{}, err
	}
	v := ImportStart{ID: randomID(), Nonce: randomID(), ClientID: "dynamic_agent_client", PhoneHostID: host, ExpiresAt: time.Now().Add(10 * time.Minute).UnixMilli()}
	err = s.DB.Reader().QueryRowContext(ctx, `SELECT client_id FROM ai_connections WHERE user_id=$1`, user).Scan(&v.ClientID)
	if errors.Is(err, sql.ErrNoRows) {
		v.ClientID = "dynamic_agent_client"
	} else if err != nil {
		return v, err
	}
	_, err = s.DB.Writer().ExecContext(ctx, `INSERT INTO ai_imports(id,user_id,session_hash,nonce,phone_host_id,expires_at) VALUES($1,$2,$3,$4,$5,$6)`, v.ID, user, sessionHash(session), v.Nonce, host, v.ExpiresAt)
	return v, err
}

type claims struct {
	Issuer   string          `json:"iss"`
	Subject  string          `json:"sub"`
	Audience json.RawMessage `json:"aud"`
	Expiry   int64           `json:"exp"`
	Issued   int64           `json:"iat"`
	Nonce    string          `json:"nonce"`
	Email    string          `json:"email"`
}

func (s *Service) validateID(ctx context.Context, token, client, nonce string) (claims, error) {
	var c claims
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return c, failure("invalid_identity_token", 400)
	}
	decode := base64.RawURLEncoding.DecodeString
	header, err := decode(parts[0])
	if err != nil {
		return c, failure("invalid_identity_token", 400)
	}
	var h struct {
		Algorithm string `json:"alg"`
		Key       string `json:"kid"`
	}
	if json.Unmarshal(header, &h) != nil || h.Algorithm != "RS256" || h.Key == "" {
		return c, failure("invalid_identity_signature", 400)
	}
	s.mu.Lock()
	if time.Now().After(s.keysUntil) || s.keys[h.Key] == nil {
		var set struct {
			Keys []json.RawMessage `json:"keys"`
		}
		err = s.doJSON(ctx, "GET", s.AuthURL+"/.well-known/jwks.json", "", nil, &set)
		if err == nil {
			s.keys = map[string]json.RawMessage{}
			for _, raw := range set.Keys {
				var key struct {
					ID string `json:"kid"`
				}
				if json.Unmarshal(raw, &key) == nil {
					s.keys[key.ID] = raw
				}
			}
			s.keysUntil = time.Now().Add(time.Hour)
		}
	}
	rawKey := s.keys[h.Key]
	s.mu.Unlock()
	if err != nil {
		return c, err
	}
	var key struct {
		Kind string `json:"kty"`
		N    string `json:"n"`
		E    string `json:"e"`
	}
	if json.Unmarshal(rawKey, &key) != nil || key.Kind != "RSA" {
		return c, failure("unknown_identity_key", 400)
	}
	n, err := decode(key.N)
	if err != nil {
		return c, err
	}
	e, err := decode(key.E)
	if err != nil || len(e) > 4 {
		return c, failure("invalid_identity_key", 400)
	}
	exponent := 0
	for _, b := range e {
		exponent = exponent<<8 | int(b)
	}
	signature, err := decode(parts[2])
	if err != nil {
		return c, failure("invalid_identity_signature", 400)
	}
	hash := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(&rsa.PublicKey{N: new(big.Int).SetBytes(n), E: exponent}, crypto.SHA256, hash[:], signature) != nil {
		return c, failure("invalid_identity_signature", 400)
	}
	payload, err := decode(parts[1])
	if err != nil || json.Unmarshal(payload, &c) != nil {
		return c, failure("invalid_identity_claims", 400)
	}
	var audiences []string
	var single string
	if json.Unmarshal(c.Audience, &single) == nil {
		audiences = []string{single}
	} else {
		_ = json.Unmarshal(c.Audience, &audiences)
	}
	found := false
	for _, aud := range audiences {
		found = found || aud == client
	}
	now := time.Now().Unix()
	if c.Issuer != authOrigin || c.Subject == "" || !found || c.Expiry <= now || c.Issued > now+60 || (nonce != "" && c.Nonce != nonce) {
		return c, failure("invalid_identity_claims", 400)
	}
	return c, nil
}
func hasScope(scope, required string) bool {
	for _, v := range strings.Fields(scope) {
		if v == required {
			return true
		}
	}
	return false
}
func (s *Service) Import(ctx context.Context, session, id string, c Credentials) error {
	user, err := userID(ctx)
	if err != nil {
		return err
	}
	if c.ClientID == "" || c.ClientID == "dynamic_agent_client" || len(c.ClientID) > 512 || c.AccessToken == "" || c.RefreshToken == "" || c.ExpiresIn < 1 || c.ExpiresIn > 86400 || (!hasScope(c.Scope, "chatgpt.tokens.use.direct") || !hasScope(c.Scope, "resource.invoke") || !hasScope(c.Scope, "offline_access")) {
		return failure("chatgpt_plan_permission_required", 400)
	}
	var nonce string
	var expiry int64
	var used sql.NullInt64
	err = s.DB.Reader().QueryRowContext(ctx, `SELECT nonce,expires_at,consumed_at FROM ai_imports WHERE id=$1 AND user_id=$2 AND session_hash=$3`, id, user, sessionHash(session)).Scan(&nonce, &expiry, &used)
	if err != nil || used.Valid || expiry <= time.Now().UnixMilli() {
		return failure("connection_attempt_expired", 400)
	}
	verified, err := s.validateID(ctx, c.IDToken, c.ClientID, nonce)
	if err != nil {
		return err
	}
	// Verify that the supplied bearer credential can access the real account catalog.
	var models catalogResponse
	if err = s.doJSON(ctx, "GET", s.APIURL+"/models", c.AccessToken, nil, &models); err != nil {
		return err
	}
	if len(models.Models) == 0 {
		return failure("no_eligible_models", 403)
	}
	encrypted, err := s.encrypt(user, c)
	if err != nil {
		return err
	}
	return s.DB.WriteTx(ctx, func(tx *sql.Tx) error {
		// This also serializes the first connection, where no connection row exists.
		if _, err := tx.ExecContext(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, user); err != nil {
			return err
		}
		var previousClient, previousSubject string
		err := tx.QueryRowContext(ctx, `SELECT client_id,subject FROM ai_connections WHERE user_id=$1 FOR UPDATE`, user).Scan(&previousClient, &previousSubject)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil && (previousClient != c.ClientID || previousSubject != verified.Subject) {
			return failure("disconnect_before_switching_account", 409)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM ai_model_checks WHERE user_id=$1`, user); err != nil {
			return err
		}
		now := time.Now().UnixMilli()
		result, err := tx.ExecContext(ctx, `UPDATE ai_imports SET consumed_at=$1 WHERE id=$2 AND user_id=$3 AND session_hash=$4 AND consumed_at IS NULL AND expires_at>$1`, now, id, user, sessionHash(session))
		if err != nil {
			return err
		}
		count, _ := result.RowsAffected()
		if count != 1 {
			return failure("connection_attempt_expired", 400)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO ai_connections(user_id,client_id,subject,email,credentials,expires_at,status,updated_at) VALUES($1,$2,$3,$4,$5,$6,'connected',$7) ON CONFLICT(user_id) DO UPDATE SET credentials=excluded.credentials,expires_at=excluded.expires_at,email=excluded.email,status='connected',updated_at=excluded.updated_at`, user, c.ClientID, verified.Subject, verified.Email, encrypted, now+c.ExpiresIn*1000, now)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO ai_hosts(name,host_id) VALUES('vm',$1) ON CONFLICT DO NOTHING`, "urn:uuid:"+uuid())
		return err
	})
}
func uuid() string {
	v := randomID()[:32]
	return fmt.Sprintf("%s-%s-%s-%s-%s", v[:8], v[8:12], "4"+v[13:16], "a"+v[17:20], v[20:32])
}
func (s *Service) access(ctx context.Context, user string) (string, error) {
	var access string
	err := s.DB.WriteTx(ctx, func(tx *sql.Tx) error {
		var encrypted []byte
		var expiry int64
		var subject, status string
		err := tx.QueryRowContext(ctx, `SELECT credentials,expires_at,subject,status FROM ai_connections WHERE user_id=$1 FOR UPDATE`, user).Scan(&encrypted, &expiry, &subject, &status)
		if errors.Is(err, sql.ErrNoRows) {
			return failure("chatgpt_connection_required", 409)
		}
		if err != nil {
			return err
		}
		if status != "connected" {
			return failure("chatgpt_reconnect_required", 409)
		}
		var c Credentials
		if err = s.decrypt(user, encrypted, &c); err != nil {
			return err
		}
		if expiry > time.Now().Add(time.Minute).UnixMilli() {
			access = c.AccessToken
			return nil
		}
		values := url.Values{"grant_type": {"refresh_token"}, "client_id": {c.ClientID}, "refresh_token": {c.RefreshToken}, "resource": {apiOrigin}}
		req, err := http.NewRequestWithContext(ctx, "POST", s.AuthURL+"/api/accounts/oauth/token", strings.NewReader(values.Encode()))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := s.HTTP.Do(req)
		if err != nil {
			return failure("provider_unavailable", 503)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			if resp.StatusCode == 400 || resp.StatusCode == 401 {
				return failure("chatgpt_reconnect_required", 409)
			}
			return providerError(resp)
		}
		var renewed Credentials
		if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&renewed) != nil || renewed.AccessToken == "" || renewed.ExpiresIn <= 0 {
			return failure("invalid_token_refresh", 503)
		}
		if renewed.IDToken != "" {
			verified, err := s.validateID(ctx, renewed.IDToken, c.ClientID, "")
			if err != nil || verified.Subject != subject {
				return failure("refresh_identity_changed", 409)
			}
			c.IDToken = renewed.IDToken
		}
		if renewed.Scope != "" {
			if !hasScope(renewed.Scope, "chatgpt.tokens.use.direct") {
				return failure("chatgpt_plan_permission_required", 409)
			}
			c.Scope = renewed.Scope
		}
		c.AccessToken = renewed.AccessToken
		if renewed.RefreshToken != "" {
			c.RefreshToken = renewed.RefreshToken
		}
		c.ExpiresIn = renewed.ExpiresIn
		encrypted, err = s.encrypt(user, c)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE ai_connections SET credentials=$1,expires_at=$2,updated_at=$3 WHERE user_id=$4`, encrypted, time.Now().Add(time.Duration(c.ExpiresIn)*time.Second).UnixMilli(), time.Now().UnixMilli(), user)
		access = c.AccessToken
		return err
	})
	var problem *Error
	if errors.As(err, &problem) && (problem.Code == "chatgpt_reconnect_required" || problem.Code == "refresh_identity_changed" || problem.Code == "chatgpt_plan_permission_required") {
		_, _ = s.DB.Writer().ExecContext(ctx, `UPDATE ai_connections SET status='reconnect_required' WHERE user_id=$1 AND expires_at<=$2`, user, time.Now().Add(time.Minute).UnixMilli())
	}
	return access, err
}
