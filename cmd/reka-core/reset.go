package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/aleemkin/reka/internal/core/store/postgres"
)

// runResetPersonal deliberately cannot reset infrastructure, credentials or Cloudflare quotas.
// The operator must stop API/worker processing and attest the physical-phone milestone first.
func runResetPersonal(args []string) error {
	flags := flag.NewFlagSet("reset-personal", flag.ContinueOnError)
	execute := flags.Bool("execute", false, "delete all Core-owned personal data")
	verified := flags.Bool("phone-verified", false, "physical phone OAuth and inference milestone passed")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected arguments")
	}
	database, err := postgres.Open(os.Getenv("DATABASE_URL"), nil)
	if err != nil {
		return err
	}
	defer database.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var users, vaults, notes int
	if err = database.Reader().QueryRowContext(ctx, `SELECT (SELECT count(*) FROM users),(SELECT count(*) FROM vaults),(SELECT count(*) FROM notes)`).Scan(&users, &vaults, &notes); err != nil {
		return err
	}
	fmt.Printf("Personal reset: %d users, %d vaults, %d notes and all dependent learning/chat data. Infrastructure and Cloudflare bookkeeping retained.\n", users, vaults, notes)
	if !*execute {
		return nil
	}
	if !*verified {
		return errors.New("reset requires --phone-verified after the physical-phone OAuth milestone; no data deleted")
	}
	return database.WriteTx(ctx, func(tx *sql.Tx) error {
		var active int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM jobs WHERE status='running' AND lease_until>$1`, time.Now().UnixMilli()).Scan(&active); err != nil {
			return err
		}
		if active != 0 {
			return errors.New("stop application workers before resetting personal data")
		}
		_, err := tx.ExecContext(ctx, `TRUNCATE TABLE users,vaults,jobs,job_tenant_turns,job_dispatch_state,audio_admission_leases,oauth_states CASCADE`)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO job_dispatch_state(id,sequence) VALUES(1,0) ON CONFLICT DO NOTHING`)
		return err
	})
}
