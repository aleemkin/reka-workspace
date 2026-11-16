package ai

import (
	"context"
	"time"
)

// CheckConnection validates the selected model and resumes jobs blocked on reconnecting.
func (s *Service) CheckConnection(ctx context.Context) error {
	user, e := userID(ctx)
	if e != nil {
		return e
	}
	setting, e := s.Configuration(ctx, user, "study")
	if e == nil {
		e = s.SaveSetting(ctx, "study", setting)
	}
	if e == nil {
		_, e = s.DB.Writer().ExecContext(ctx, `UPDATE ai_connections SET verified_at=$1 WHERE user_id=$2`, time.Now().UnixMilli(), user)
	}
	if e == nil {
		_, e = s.DB.Writer().ExecContext(ctx, `UPDATE jobs SET run_after=$1,blocked_reason='' WHERE tenant_id=$2 AND status='queued' AND blocked_reason IN ('chatgpt_connection_required','chatgpt_reconnect_required')`, time.Now().UnixMilli(), user)
	}
	return e
}
