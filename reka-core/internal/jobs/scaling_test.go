package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func TestScalingDemandExcludesDeferredUnfundedAndStaleWork(t *testing.T) {
	database := testdb.Open(t)
	repo := system.NewJobRepo(database)
	now := time.Now().UnixMilli()
	for _, j := range []struct {
		id, status, blocked string
		priority            int
		after, lease        int64
	}{
		{"ready", "queued", "", 0, now - 1000, 0},
		{"running", "running", "", 1, now - 1000, now + 60000},
		{"deferred", "queued", "", 0, now + 60000, 0},
		{"unfunded", "queued", "billing_required", 0, now - 1000, 0},
		{"quarantined", "queued", "ownerless_data", 0, now - 1000, 0},
		{"stale", "running", "", 0, now - 1000, now - 1},
		{"maintenance", "queued", "", 2, now - 1000, 0},
	} {
		_, err := repo.Writer().ExecContext(context.Background(), "INSERT INTO jobs(id,kind,priority,payload,status,run_after,lease_until,created_at,updated_at,blocked_reason,model) VALUES($1,'test',$2,'{}',$3,$4,$5,$6,$7,$8,'model')", j.id, j.priority, j.status, j.after, j.lease, now, now, j.blocked)
		if err != nil {
			t.Fatal(err)
		}
	}
	runner := NewRunner(NewJobQueue(repo))
	stats := runner.collectScaling(context.Background())
	if stats.demand != 2 || stats.future != 1 || stats.billing != 1 || stats.headroom != 0 {
		t.Fatalf("unexpected pressure %+v", stats)
	}

	_, err := database.Writer().Exec(`CREATE TABLE llm_project_limits(project TEXT,model TEXT,rpm BIGINT,tpm BIGINT,rpd BIGINT,tpd BIGINT);CREATE TABLE llm_project_quota(project TEXT,model TEXT,next_at BIGINT,minute_at BIGINT,minute_tokens BIGINT,day_at BIGINT,day_requests BIGINT,day_tokens BIGINT)`)
	if err != nil {
		t.Fatal(err)
	}
	zone, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	local := time.Now().In(zone)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, zone).UnixMilli()
	if _, err := database.Writer().Exec(`INSERT INTO llm_project_limits VALUES('project','model',15,0,10,0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Writer().Exec(`INSERT INTO llm_project_quota VALUES('project','model',0,0,0,$1,0,0)`, day); err != nil {
		t.Fatal(err)
	}
	if got := runner.collectScaling(context.Background()); got.headroom != 1 {
		t.Fatalf("available quota not recognized %+v", got)
	}
	if _, err := database.Writer().Exec(`UPDATE llm_project_quota SET day_requests=10`); err != nil {
		t.Fatal(err)
	}
	if got := runner.collectScaling(context.Background()); got.headroom != 0 {
		t.Fatalf("exhausted quota permitted expansion %+v", got)
	}
	if _, err := database.Writer().Exec(`UPDATE llm_project_quota SET day_at=0`); err != nil {
		t.Fatal(err)
	}
	if got := runner.collectScaling(context.Background()); got.headroom != 1 {
		t.Fatalf("expired quota window blocked expansion %+v", got)
	}
}
