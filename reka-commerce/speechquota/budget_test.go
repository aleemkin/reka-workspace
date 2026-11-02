package speechquota

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestIndependentReplicasShareAudioAllowanceAndKeepUnknownOutcomes(t *testing.T) {
	dsn := os.Getenv("COMMERCE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("COMMERCE_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("speech_%d", time.Now().UnixNano())
	if _, err = admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec("DROP SCHEMA " + schema + " CASCADE"); admin.Close() })
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("options", "-c search_path="+schema)
	u.RawQuery = q.Encode()
	var budgets []*Budget
	for replica := range 2 {
		db, err := sql.Open("pgx", u.String())
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(4)
		t.Cleanup(func() { db.Close() })
		account := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		if replica == 1 {
			account = strings.ToUpper(account)
		}
		if err := Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
		b, err := New(ctx, db, account, 1)
		if err != nil {
			t.Fatal(err)
		}
		budgets = append(budgets, b)
	}
	var admitted atomic.Int64
	var failed atomic.Int64
	var mu sync.Mutex
	var winner string
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id := fmt.Sprintf("%032x", i+1)
			err := budgets[i%2].Reserve(ctx, id, "owner", "practice", 10000)
			if err == nil {
				admitted.Add(1)
				mu.Lock()
				winner = id
				mu.Unlock()
			} else {
				var retry *commerce.RetryError
				if !errors.As(err, &retry) {
					failed.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	if admitted.Load() != 6 || failed.Load() != 0 {
		t.Fatalf("replicas multiplied allowance or admission failed: admitted=%d failed=%d", admitted.Load(), failed.Load())
	}
	if err = budgets[0].Reserve(ctx, winner, "owner", "practice", 10000); !errors.Is(err, commerce.ErrUnknownCall) {
		t.Fatalf("uncertain request repeated: %v", err)
	}
	if err = budgets[0].Settle(ctx, winner, "success"); err != nil {
		t.Fatal(err)
	}
	if err = budgets[1].Settle(ctx, winner, "success"); err != nil {
		t.Fatal(err)
	}
	if err = budgets[1].Settle(ctx, winner, "failed"); !errors.Is(err, commerce.ErrConflict) {
		t.Fatalf("settlement rewritten: %v", err)
	}
	var total, unknown int64
	if err = budgets[0].db.QueryRowContext(ctx, "SELECT reserved_audio_ms FROM asr_project_quota").Scan(&total); err != nil || total != 60000 {
		t.Fatalf("budget was released after settlement: %d %v", total, err)
	}
	if err = budgets[0].db.QueryRowContext(ctx, "SELECT count(*) FROM asr_invocations WHERE outcome='unknown'").Scan(&unknown); err != nil || unknown != 5 {
		t.Fatalf("interrupted outcomes lost: %d %v", unknown, err)
	}
	// Resetting the stored window admits a new day without reusing old call IDs.
	if _, err = budgets[0].db.ExecContext(ctx, "UPDATE asr_project_quota SET day_at=0"); err != nil {
		t.Fatal(err)
	}
	if err = budgets[1].Reserve(ctx, fmt.Sprintf("%032x", 30), "owner", "practice", 60000); err != nil {
		t.Fatal(err)
	}
	if _, err = budgets[0].db.ExecContext(ctx, "INSERT INTO asr_schema_migrations(version) VALUES(99)"); err != nil {
		t.Fatal(err)
	}
	if _, err = New(ctx, budgets[0].db, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 1); err == nil {
		t.Fatal("future schema accepted")
	}
}
