package ai

import (
	"context"
	"database/sql"
	"time"

	aidb "github.com/aleemkin/reka/internal/ai/postgres"
	"github.com/aleemkin/reka/internal/platform/jobs"
)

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
		e = aidb.VerifyConnection(ctx, s.DB.Writer(), user, time.Now().UnixMilli())
	}
	if e == nil {
		e = s.DB.WriteTx(ctx, func(tx *sql.Tx) error {
			return jobs.ResumeTenantTx(ctx, s.DB.Writer(), tx, user, "chatgpt_connection_required", "chatgpt_reconnect_required")
		})
	}
	return e
}
