package accounting

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestPostgresIndependentPoolsAndClaimFencing(t *testing.T) {
	ctx := context.Background()
	e, dsn := postgresEngine(t)
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	peer, err := New(ctx, db, e.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Adjust(ctx, "owner", "seed", 1000, "test funding"); err != nil {
		t.Fatal(err)
	}
	var accepted atomic.Int64
	var wg sync.WaitGroup
	for n := range 20 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			engine := e
			if n%2 != 0 {
				engine = peer
			}
			i := invocation(fmt.Sprintf("concurrent-%d", n))
			i.InputTokens = 5
			i.MaxOutputTokens = 1
			err := reserve(engine, i)
			if err == nil {
				accepted.Add(1)
			} else if !errors.Is(err, ErrBillingRequired) {
				t.Error(err)
			}
		}(n)
	}
	wg.Wait()
	if accepted.Load() != 1 {
		t.Fatal("admitted", accepted.Load())
	}
	invariants(t, e)
	if _, err = e.db.Exec("CREATE TABLE jobs(id TEXT PRIMARY KEY,claim_token TEXT,status TEXT,lease_until BIGINT,tenant_id TEXT,tariff_version TEXT,model TEXT,billing_exempt INTEGER DEFAULT 0)"); err != nil {
		t.Fatal(err)
	}
	if _, err = e.db.Exec("INSERT INTO jobs VALUES('job','claim','running',$1,'owner','v1','model',0)", time.Now().Add(time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err = e.Adjust(ctx, "owner", "more", 100000, "test funding"); err != nil {
		t.Fatal(err)
	}
	i := invocation("fenced")
	i.JobID = "job"
	i.ClaimToken = "stale"
	if err = reserve(e, i); !errors.Is(err, ErrClaimLost) {
		t.Fatal(err)
	}
	i.ClaimToken = "claim"
	i.TenantID = "foreign"
	if err = reserve(e, i); !errors.Is(err, ErrClaimLost) {
		t.Fatal(err)
	}
	i.TenantID = "owner"
	if err = reserve(e, i); err != nil {
		t.Fatal(err)
	}
	if _, err = e.db.Exec("UPDATE jobs SET claim_token='new'"); err != nil {
		t.Fatal(err)
	}
	if err = settle(e, i.ID, "success", measured()); err != nil {
		t.Fatal("financial settlement incorrectly fenced", err)
	}
	if _, err = e.db.Exec("UPDATE jobs SET billing_exempt=1,tariff_version=''"); err != nil {
		t.Fatal(err)
	}
	legacy := invocation("legacy")
	legacy.JobID, legacy.ClaimToken, legacy.TariffVersion = "job", "new", ""
	legacy.InputTokens = 40000
	if err = reserve(e, legacy); err != nil {
		t.Fatal("legacy nonbillable job incorrectly constrained by paid input limits", err)
	}
	if err = settle(e, legacy.ID, "success", measured()); err != nil {
		t.Fatal(err)
	}
	var disposition string
	var charge int64
	if err = e.db.QueryRow("SELECT billing_disposition,charge_units FROM commerce_invocations WHERE id='legacy'").Scan(&disposition, &charge); err != nil || disposition != "legacy_nonbillable" || charge != 0 {
		t.Fatal(disposition, charge, err)
	}
	invariants(t, e)
}

func TestPostgresClaimExpiresWhileWaitingForMoneyLock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	e, _ := postgresEngine(t)
	if err := e.Adjust(ctx, "owner", "fund", 100000, "test funds"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec("CREATE TABLE jobs(id TEXT PRIMARY KEY,claim_token TEXT,status TEXT,lease_until BIGINT,tenant_id TEXT,tariff_version TEXT,model TEXT,billing_exempt INTEGER DEFAULT 0)"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec("INSERT INTO jobs VALUES('job','claim','running',$1,'owner','v1','model',0)", time.Now().Add(150*time.Millisecond).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	blocking, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer blocking.Rollback()
	if _, err = e.lockAccount(ctx, blocking, "owner"); err != nil {
		t.Fatal(err)
	}
	i := invocation("expired-wait")
	i.JobID, i.ClaimToken = "job", "claim"
	i.Now = time.Now().Add(-time.Hour)
	done := make(chan error, 1)
	go func() { done <- reserve(e, i) }()
	time.Sleep(250 * time.Millisecond)
	if err = blocking.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-done:
		if !errors.Is(err, ErrClaimLost) {
			t.Fatal("expired claim admitted after account lock wait", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	var invocations int
	if err = e.db.QueryRow("SELECT COUNT(*) FROM commerce_invocations").Scan(&invocations); err != nil || invocations != 0 {
		t.Fatal(invocations, err)
	}
	invariants(t, e)
}
