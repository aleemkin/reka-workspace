package health_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/billing/migrations"
	"github.com/aleemkin/reka/internal/core/health"
	"github.com/aleemkin/reka/internal/core/store/testdb"
)

func TestCheckReportsCostlyAndStuckConditions(t *testing.T) {
	ctx := context.Background()
	database := testdb.Open(t)
	db := database.Writer()
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ms := func(d time.Duration) int64 { return now.Add(d).UnixMilli() }
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	checks := func() map[string]string {
		t.Helper()
		findings, err := health.Check(ctx, db, now)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, f := range findings {
			got[f.Check] = f.Detail
		}
		return got
	}
	exec(`INSERT INTO workers_ai_accounts(name,weight) VALUES('a',1),('b',1)`)
	if got := checks(); len(got) != 0 {
		t.Fatalf("idle system reported %v", got)
	}

	call := func(id int, outcome string, at time.Duration) {
		exec(`INSERT INTO workers_ai_calls(id,account,day,task,model,tenant_id,operation_id,billable,estimated_neurons,outcome,reserved_at) VALUES($1,'a',0,'extract_note','m','t','o',0,10,$2,$3)`, fmt.Sprintf("%032x", id), outcome, ms(at))
	}
	for i := range 12 {
		outcome := "failed"
		if i < 4 {
			outcome = "success"
		}
		call(i, outcome, -10*time.Minute)
	}
	call(100, "unknown", -30*time.Minute)
	exec(`UPDATE workers_ai_accounts SET cooldown_until=$1`, ms(time.Hour))
	job := func(id, status, blocked string, runAfter, updated time.Duration) {
		exec(`INSERT INTO jobs(id,kind,priority,payload,status,run_after,created_at,updated_at,blocked_reason) VALUES($1,'extract_note',1,'{}',$2,$3,$4,$5,$6)`, id, status, ms(runAfter), ms(-2*time.Hour), ms(updated), blocked)
	}
	job("dead", "dead", "", -time.Hour, -5*time.Minute)
	job("blocked", "queued", "upstream_outcome_unresolved", 0, -time.Minute)
	got := checks()
	for _, want := range []string{"workers_ai_failures", "workers_ai_unresolved", "workers_ai_no_capacity", "jobs_dead", "jobs_blocked"} {
		if got[want] == "" {
			t.Errorf("missing %s in %v", want, got)
		}
	}
	if !strings.Contains(got["workers_ai_failures"], "8 of 13") {
		t.Errorf("failure detail = %q", got["workers_ai_failures"])
	}
	// A stalled queue is only reported while capacity exists.
	job("waiting", "queued", "", -2*time.Hour, -2*time.Hour)
	if got["queue_stalled"] != "" || checks()["queue_stalled"] != "" {
		t.Error("queue reported stalled while every account is cooling down")
	}
	exec(`UPDATE workers_ai_accounts SET cooldown_until=0`)
	if checks()["queue_stalled"] == "" {
		t.Error("stalled queue not reported")
	}
}
