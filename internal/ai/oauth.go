package ai

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/aleemkin/reka/internal/ai/openai"
	aidb "github.com/aleemkin/reka/internal/ai/postgres"
	"github.com/aleemkin/reka/internal/ai/transport"
	"github.com/aleemkin/reka/internal/platform/jobs"
)

type ImportStart struct {
	ID          string `json:"id"`
	Nonce       string `json:"nonce"`
	ClientID    string `json:"client_id"`
	PhoneHostID string `json:"phone_host_id"`
	ExpiresAt   int64  `json:"expires_at"`
}

var hostPattern = regexp.MustCompile(`^urn:uuid:[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-4[0-9a-fA-F]{3}-[89aAbB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)

func (s *Service) BeginImport(ctx context.Context, session, host string) (ImportStart, error) {
	user, err := userID(ctx)
	if err != nil {
		return ImportStart{}, err
	}
	if s.seal == nil {
		return ImportStart{}, failure("chatgpt_not_configured", 503)
	}
	if !hostPattern.MatchString(host) {
		return ImportStart{}, failure("invalid_phone_host", 400)
	}
	if err = aidb.EnsureHost(ctx, s.DB.Writer(), "urn:uuid:"+uuid()); err != nil {
		return ImportStart{}, err
	}
	v := ImportStart{ID: randomID(), Nonce: randomID(), ClientID: "dynamic_agent_client", PhoneHostID: host, ExpiresAt: time.Now().Add(10 * time.Minute).UnixMilli()}
	v.ClientID, err = aidb.ClientID(ctx, s.DB.Reader(), user)
	if errors.Is(err, sql.ErrNoRows) {
		v.ClientID = "dynamic_agent_client"
	} else if err != nil {
		return v, err
	}
	err = aidb.InsertImport(ctx, s.DB.Writer(), v.ID, user, sessionHash(session), v.Nonce, host, v.ExpiresAt)
	return v, err
}

func (s *Service) validateID(ctx context.Context, token, client, nonce string) (openai.Claims, error) {
	claims, err := s.verifier.Verify(ctx, s.HTTP, s.AuthURL, authOrigin, token, client, nonce)
	var invalid openai.IdentityError
	if errors.As(err, &invalid) {
		return claims, failure(string(invalid), 400)
	}
	return claims, providerRequestError(err)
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
	nonce, expiry, used, err := aidb.PendingImport(ctx, s.DB.Reader(), id, user, sessionHash(session))
	if err != nil || used || expiry <= time.Now().UnixMilli() {
		return failure("connection_attempt_expired", 400)
	}
	verified, err := s.validateID(ctx, c.IDToken, c.ClientID, nonce)
	if err != nil {
		return err
	}
	models, err := openai.ListModels(ctx, s.HTTP, s.APIURL, c.AccessToken)
	if err != nil {
		return providerRequestError(err)
	}
	if len(models) == 0 {
		return failure("no_eligible_models", 403)
	}
	return s.DB.WriteTx(ctx, func(tx *sql.Tx) error {
		if err := aidb.LockUser(ctx, tx, user); err != nil {
			return err
		}
		stored, err := s.lockConnection(ctx, tx, user)
		if err != nil {
			return err
		}
		if stored.clientID != "" && (stored.clientID != c.ClientID || stored.subject != verified.Subject) {
			return failure("disconnect_before_switching_account", 409)
		}
		stored.Credentials = c
		encrypted, err := s.encrypt(user, stored)
		if err != nil {
			return err
		}
		if err := aidb.DeleteModelChecks(ctx, tx, user); err != nil {
			return err
		}
		now := time.Now().UnixMilli()
		consumed, err := aidb.ConsumeImport(ctx, tx, id, user, sessionHash(session), now)
		if err != nil {
			return err
		}
		if !consumed {
			return failure("connection_attempt_expired", 400)
		}
		err = aidb.SaveConnection(ctx, tx, user, aidb.Connection{
			ClientID: c.ClientID, Subject: verified.Subject, Email: verified.Email,
			Credentials: encrypted, ExpiresAt: now + c.ExpiresIn*1000,
		}, now)
		if err != nil {
			return err
		}
		err = aidb.EnsureHost(ctx, tx, "urn:uuid:"+uuid())
		if err != nil {
			return err
		}
		if stored.Mode != customMode {
			return jobs.ResumeTenantTx(ctx, s.DB.Writer(), tx, user, "chatgpt_connection_required", "chatgpt_reconnect_required")
		}
		return nil
	})
}
func uuid() string {
	v := randomID()[:32]
	return fmt.Sprintf("%s-%s-%s-%s-%s", v[:8], v[8:12], "4"+v[13:16], "a"+v[17:20], v[20:32])
}
func (s *Service) access(ctx context.Context, user string) (string, error) {
	var access string
	err := s.DB.WriteTx(ctx, func(tx *sql.Tx) error {
		connection, err := aidb.LockRefresh(ctx, tx, user)
		if errors.Is(err, sql.ErrNoRows) {
			return failure("chatgpt_connection_required", 409)
		}
		if err != nil {
			return err
		}
		if connection.Status == "disconnected" {
			return failure("chatgpt_connection_required", 409)
		}
		if connection.Status != "connected" {
			return failure("chatgpt_reconnect_required", 409)
		}
		var stored storedConnection
		if err = s.decrypt(user, connection.Credentials, &stored); err != nil {
			return err
		}
		c := &stored.Credentials
		if connection.ExpiresAt > time.Now().Add(time.Minute).UnixMilli() {
			access = c.AccessToken
			return nil
		}
		renewed, err := openai.Refresh(ctx, s.HTTP, s.AuthURL, apiOrigin, c.ClientID, c.RefreshToken)
		if err != nil {
			var upstream *transport.HTTPError
			switch {
			case errors.As(err, &upstream) && (upstream.Status == http.StatusBadRequest || upstream.Status == http.StatusUnauthorized):
				return failure("chatgpt_reconnect_required", 409)
			case errors.Is(err, openai.ErrInvalidRefresh):
				return failure("invalid_token_refresh", 503)
			default:
				return providerRequestError(err)
			}
		}
		if renewed.IDToken != "" {
			verified, err := s.validateID(ctx, renewed.IDToken, c.ClientID, "")
			if err != nil || verified.Subject != connection.Subject {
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
		encrypted, err := s.encrypt(user, stored)
		if err != nil {
			return err
		}
		err = aidb.SaveRefresh(ctx, tx, user, encrypted, time.Now().Add(time.Duration(c.ExpiresIn)*time.Second).UnixMilli(), time.Now().UnixMilli())
		access = c.AccessToken
		return err
	})
	var problem *Error
	if errors.As(err, &problem) && (problem.Code == "chatgpt_reconnect_required" || problem.Code == "refresh_identity_changed" || problem.Code == "chatgpt_plan_permission_required") {
		_ = aidb.RequireReconnect(ctx, s.DB.Writer(), user, time.Now().Add(time.Minute).UnixMilli())
	}
	return access, err
}

// ExpireImports removes expired credential import attempts.
func (s *Service) ExpireImports(ctx context.Context, now time.Time) error {
	return aidb.ExpireImports(ctx, s.DB.Writer(), now.UnixMilli())
}
