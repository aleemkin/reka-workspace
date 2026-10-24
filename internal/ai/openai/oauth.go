package openai

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/aleemkin/reka/internal/ai/transport"
)

type IdentityVerifier struct {
	mu        sync.Mutex
	keys      map[string]json.RawMessage
	keysUntil time.Time
}

type IdentityError string

func (err IdentityError) Error() string { return string(err) }

type Claims struct {
	Issuer   string          `json:"iss"`
	Subject  string          `json:"sub"`
	Audience json.RawMessage `json:"aud"`
	Expiry   int64           `json:"exp"`
	Issued   int64           `json:"iat"`
	Nonce    string          `json:"nonce"`
	Email    string          `json:"email"`
}

func (v *IdentityVerifier) Verify(ctx context.Context, httpClient *http.Client, endpoint, issuer, token, client, nonce string) (Claims, error) {
	var c Claims
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return c, IdentityError("invalid_identity_token")
	}
	decode := base64.RawURLEncoding.DecodeString
	header, err := decode(parts[0])
	if err != nil {
		return c, IdentityError("invalid_identity_token")
	}
	var h struct {
		Algorithm string `json:"alg"`
		Key       string `json:"kid"`
	}
	if json.Unmarshal(header, &h) != nil || h.Algorithm != "RS256" || h.Key == "" {
		return c, IdentityError("invalid_identity_signature")
	}
	v.mu.Lock()
	if time.Now().After(v.keysUntil) || v.keys[h.Key] == nil {
		var set struct {
			Keys []json.RawMessage `json:"keys"`
		}
		err = doJSON(ctx, httpClient, "GET", endpoint+"/.well-known/jwks.json", "", nil, &set)
		if err == nil {
			v.keys = map[string]json.RawMessage{}
			for _, raw := range set.Keys {
				var key struct {
					ID string `json:"kid"`
				}
				if json.Unmarshal(raw, &key) == nil {
					v.keys[key.ID] = raw
				}
			}
			v.keysUntil = time.Now().Add(time.Hour)
		}
	}
	rawKey := v.keys[h.Key]
	v.mu.Unlock()
	if err != nil {
		return c, err
	}
	var key struct {
		Kind string `json:"kty"`
		N    string `json:"n"`
		E    string `json:"e"`
	}
	if json.Unmarshal(rawKey, &key) != nil || key.Kind != "RSA" {
		return c, IdentityError("unknown_identity_key")
	}
	n, err := decode(key.N)
	if err != nil {
		return c, err
	}
	e, err := decode(key.E)
	if err != nil || len(e) > 4 {
		return c, IdentityError("invalid_identity_key")
	}
	exponent := 0
	for _, b := range e {
		exponent = exponent<<8 | int(b)
	}
	signature, err := decode(parts[2])
	if err != nil {
		return c, IdentityError("invalid_identity_signature")
	}
	hash := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(&rsa.PublicKey{N: new(big.Int).SetBytes(n), E: exponent}, crypto.SHA256, hash[:], signature) != nil {
		return c, IdentityError("invalid_identity_signature")
	}
	payload, err := decode(parts[1])
	if err != nil || json.Unmarshal(payload, &c) != nil {
		return c, IdentityError("invalid_identity_claims")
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
	if c.Issuer != issuer || c.Subject == "" || !found || c.Expiry <= now || c.Issued > now+60 || (nonce != "" && c.Nonce != nonce) {
		return c, IdentityError("invalid_identity_claims")
	}
	return c, nil
}

type Tokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	Scope        string `json:"scope"`
	ExpiresIn    int64  `json:"expires_in"`
}

var ErrInvalidRefresh = errors.New("invalid token refresh")

func Refresh(ctx context.Context, client *http.Client, endpoint, resource, clientID, refreshToken string) (Tokens, error) {
	values := url.Values{"grant_type": {"refresh_token"}, "client_id": {clientID}, "refresh_token": {refreshToken}, "resource": {resource}}
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint+"/api/accounts/oauth/token", strings.NewReader(values.Encode()))
	if err != nil {
		return Tokens{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return Tokens{}, transport.ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return Tokens{}, &transport.HTTPError{Status: resp.StatusCode}
	}
	var renewed Tokens
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&renewed) != nil || renewed.AccessToken == "" || renewed.ExpiresIn <= 0 {
		return Tokens{}, ErrInvalidRefresh
	}
	return renewed, nil
}
