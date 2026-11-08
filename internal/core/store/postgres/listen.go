package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Listen owns one connection until cancellation. Notifications are wake hints:
// callers must read committed state, including after a reconnect (empty payload).
// A broken listening connection is discarded rather than returned to the pool.
func Listen(ctx context.Context, pool *sql.DB, channel string, receive func(string)) {
	delay := 100 * time.Millisecond
	for ctx.Err() == nil {
		err := listenOnce(ctx, pool, channel, receive)
		if ctx.Err() != nil {
			return
		}
		slog.WarnContext(ctx, "database notification listener restarting", "channel", channel, "error", err)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		delay = min(delay*2, 5*time.Second)
	}
}

func listenOnce(ctx context.Context, pool *sql.DB, channel string, receive func(string)) error {
	conn, err := pool.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(raw any) error {
		pg := raw.(*stdlib.Conn).Conn()
		if _, err := pg.Exec(ctx, "LISTEN "+pgx.Identifier{channel}.Sanitize()); err != nil {
			return errors.Join(err, driver.ErrBadConn)
		}
		receive("")
		for {
			n, err := pg.WaitForNotification(ctx)
			if err != nil {
				return errors.Join(err, driver.ErrBadConn)
			}
			receive(n.Payload)
		}
	})
}
