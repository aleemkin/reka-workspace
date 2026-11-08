package auth

import (
	"context"
	"crypto/subtle"
	"fmt"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/store/auth"
)

// CreateBrowserSession stores only hashes, independently of bearer credentials.
func (s *Service) CreateBrowserSession(ctx context.Context, userID string) (raw, csrf string, err error) {
	principal, e := identity.Require(ctx)
	if e != nil {
		return "", "", e
	}
	if principal.UserID != userID {
		return "", "", identity.ErrNotFound
	}
	if _, err = s.authRepo.GetUserByID(ctx, userID); err != nil {
		return "", "", err
	}
	raw, err = GenerateRandomState()
	if err != nil {
		return
	}
	csrf, err = GenerateRandomState()
	if err != nil {
		return
	}
	now := s.clock.Now().UnixMilli()
	if _, err = s.authRepo.Writer().ExecContext(ctx, `DELETE FROM browser_sessions WHERE session_hash IN(SELECT session_hash FROM browser_sessions WHERE expires_at<=? ORDER BY expires_at LIMIT 500)`, now); err != nil {
		return "", "", err
	}
	_, err = s.authRepo.Writer().ExecContext(ctx, `INSERT INTO browser_sessions(session_hash,user_id,csrf_hash,created_at,expires_at) VALUES(?,?,?,?,?)`, HashToken(raw), userID, HashToken(csrf), now, now+86400000)
	return
}
func (s *Service) AuthenticateBrowserSession(ctx context.Context, raw string) (*auth.User, error) {
	if len(raw) != 32 {
		return nil, fmt.Errorf("invalid browser session")
	}
	var userID string
	if err := s.authRepo.Reader().QueryRowContext(ctx, `SELECT user_id FROM browser_sessions WHERE session_hash=? AND expires_at>?`, HashToken(raw), s.clock.Now().UnixMilli()).Scan(&userID); err != nil {
		return nil, fmt.Errorf("invalid browser session")
	}
	return s.authRepo.GetUserByID(ctx, userID)
}
func (s *Service) CheckBrowserCSRF(ctx context.Context, raw, csrf string) bool {
	if len(raw) != 32 || len(csrf) != 32 {
		return false
	}
	var hash string
	if err := s.authRepo.Reader().QueryRowContext(ctx, `SELECT csrf_hash FROM browser_sessions WHERE session_hash=? AND expires_at>?`, HashToken(raw), s.clock.Now().UnixMilli()).Scan(&hash); err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hash), []byte(HashToken(csrf))) == 1
}
func (s *Service) RevokeBrowserSession(ctx context.Context, raw string) error {
	_, err := s.authRepo.Writer().ExecContext(ctx, `DELETE FROM browser_sessions WHERE session_hash=?`, HashToken(raw))
	return err
}
