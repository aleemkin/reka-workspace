package postgres

import (
	"bytes"
	"context"
	"io/fs"
	"strconv"
	"strings"
	"testing"

	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/core/billing/bootstrap"
	"github.com/aleemkin/reka/internal/platform/testdb"
)

// Commerce activation checks the Core schema version this release ships.
func TestActivationExpectsCurrentSchemaVersion(t *testing.T) {
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	latest := 0
	for _, entry := range entries {
		version, err := strconv.Atoi(strings.SplitN(entry.Name(), "_", 2)[0])
		if err != nil {
			t.Fatal(err)
		}
		latest = max(latest, version)
	}
	if latest != bootstrap.CoreSchemaVersion {
		t.Fatalf("Core schema version %d, activation expects %d", latest, bootstrap.CoreSchemaVersion)
	}
}

func TestUpgradeFromOriginChatGPTVersionThreePreservesData(t *testing.T) {
	pool, dsn := testdb.Open(t)
	// These first two baselines match origin/main. Its ChatGPT version 3 is
	// byte-for-byte identical to our version 4, including its final columns.
	for _, file := range []string{"0001_schema.sql", "0002_job_revivals.sql", "0004_chatgpt.sql"} {
		script, err := migrations.ReadFile("migrations/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(string(script)); err != nil {
			t.Fatal(err)
		}
	}
	_, err := pool.Exec(`CREATE TABLE reka_schema_migrations(version BIGINT PRIMARY KEY,applied_at BIGINT NOT NULL);
INSERT INTO reka_schema_migrations VALUES(1,11),(2,22),(3,33);
INSERT INTO users(id,google_id,email,created_at,updated_at) VALUES('owner','google-owner','owner@example.test',1,1);
INSERT INTO vaults(id,name,user_id,created_at) VALUES('vault','Study','owner',1);
INSERT INTO notes(id,vault_id,path,title,lifecycle,last_seen_at,updated_at) VALUES('note','vault','study.md','Study','active',1,1);
INSERT INTO ai_connections(user_id,client_id,subject,email,credentials,expires_at,updated_at) VALUES('owner','oaiapp_saved','subject','owner@example.test',decode('010203','hex'),12345,1)`)
	if err != nil {
		t.Fatal(err)
	}
	database, err := Open(dsn, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	for range 2 {
		if err = database.Migrate(); err != nil {
			t.Fatal(err)
		}
	}
	if err = CheckSchema(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	var credentials []byte
	var client, path string
	var originalApplied int64
	if err = pool.QueryRow(`SELECT credentials,client_id FROM ai_connections WHERE user_id='owner'`).Scan(&credentials, &client); err != nil || client != "oaiapp_saved" || !bytes.Equal(credentials, []byte{1, 2, 3}) {
		t.Fatalf("connection changed: %q %x %v", client, credentials, err)
	}
	if err = pool.QueryRow(`SELECT path FROM notes WHERE id='note'`).Scan(&path); err != nil || path != "study.md" {
		t.Fatal("note lost", err)
	}
	if err = pool.QueryRow(`SELECT applied_at FROM reka_schema_migrations WHERE version=3`).Scan(&originalApplied); err != nil || originalApplied != 33 {
		t.Fatal("origin ledger rewritten", err)
	}
	if _, err = pool.Exec(`SELECT resolved_at,upload_digest,upload_owner,upload_until FROM attempts`); err != nil {
		t.Fatal("pending-practice columns missing", err)
	}
}

func TestNewJobsUseCurrentTaskVersion(t *testing.T) {
	pool, dsn := testdb.Open(t)
	database, err := Open(dsn, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err = database.Migrate(); err != nil {
		t.Fatal(err)
	}
	var version string
	if err = pool.QueryRowContext(context.Background(), "SELECT column_default FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='jobs' AND column_name='task_version'").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(version, learning.TaskVersion) {
		t.Fatalf("jobs.task_version default %s, want %s", version, learning.TaskVersion)
	}
}
