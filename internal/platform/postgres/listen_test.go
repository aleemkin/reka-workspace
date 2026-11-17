package postgres_test

import (
	"context"
	"database/sql"
	"net/url"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/platform/postgres"
	testdb "github.com/aleemkin/reka/internal/testkit/pgtest"
)

func TestNotificationsReconnectAndReleaseConnection(t *testing.T) {
	writer, dsn := testdb.Open(t)
	u, _ := url.Parse(dsn)
	q := u.Query()
	name := "listener_" + q.Get("search_path")
	q.Set("application_name", name)
	u.RawQuery = q.Encode()
	listener, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	listener.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	events := make(chan string, 8)
	done := make(chan struct{})
	go func() {
		defer close(done)
		postgres.Listen(ctx, listener, "reka_test_notifications", func(p string) { events <- p })
	}()
	next := func(want string) {
		t.Helper()
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("notification %q, want %q", got, want)
			}
		case <-ctx.Done():
			t.Fatal("notification timed out", ctx.Err())
		}
	}
	next("")
	if _, err := writer.ExecContext(ctx, "SELECT pg_notify('reka_test_notifications','notification')"); err != nil {
		t.Fatal(err)
	}
	next("notification")
	var killed bool
	if err = writer.QueryRowContext(ctx, "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE application_name=$1", name).Scan(&killed); err != nil || !killed {
		t.Fatal("terminate listener", err)
	}
	next("")
	if _, err = writer.ExecContext(ctx, "SELECT pg_notify('reka_test_notifications','reconnected')"); err != nil {
		t.Fatal(err)
	}
	next("reconnected")
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("listener did not stop")
	}
	if listener.Stats().InUse != 0 {
		t.Fatal("listener connection leaked")
	}
}
