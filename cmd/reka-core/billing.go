package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	localbilling "github.com/aleemkin/reka/internal/core/billing"
	commerce "github.com/aleemkin/reka/internal/core/billing/accounting"
	"github.com/aleemkin/reka/internal/core/billing/bootstrap"
	payments "github.com/aleemkin/reka/internal/core/billing/payments"
)

func runBillingCommand(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: billing <balance|adjust|suspend|resume|refund|reconcile|recovery-pause|recovery-verify|check> [flags]")
	}

	fs := flag.NewFlagSet("billing "+args[0], flag.ContinueOnError)
	user := fs.String("user-id", "", "Authoritative existing user ID")
	key := fs.String("idempotency-key", "", "Stable operation key")
	units := fs.Int64("amount-units", 0, "Signed adjustment in 10^-8 INR units")
	paise := fs.Int64("amount-paise", 0, "Refund amount in whole paise")
	reason := fs.String("reason", "", "Audited operator reason")
	payment := fs.String("payment-id", "", "Original captured gateway payment ID")
	recoveryOK := fs.Bool("recovery-verified", false, "Confirm isolated recovery exercise passed")
	reconciliationOK := fs.Bool("reconciliation-verified", false, "Confirm gateway reconciliation passed")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	database, err := sql.Open("pgx", os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer database.Close()
	if err = bootstrap.RequireReady(ctx, database); err != nil {
		return err
	}
	cfg, err := commerce.LoadConfig(os.Getenv)
	if err != nil {
		return err
	}
	engine, err := commerce.New(ctx, database, cfg)
	if err != nil {
		return err
	}
	gateway, err := localbilling.PaymentGateway(engine.Config())
	if err != nil {
		return err
	}
	svc := &payments.Service{Engine: engine, Gateway: gateway}
	switch args[0] {
	case "recovery-pause":
		return engine.PauseBilling(ctx)
	case "recovery-verify":
		if !*recoveryOK || !*reconciliationOK {
			return errors.New("both --recovery-verified and --reconciliation-verified are required")
		}
		if err := svc.ReconciliationHealthy(ctx); err != nil {
			return err
		}
		return engine.SetRecoveryGate(ctx, true, true)
	case "reconcile":
		return svc.Reconcile(ctx)
	case "check":
		return engine.CheckInvariants(ctx)
	}
	if *user == "" {
		return errors.New("--user-id is required")
	}
	var exists bool
	if err = database.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id=$1)", *user).Scan(&exists); err != nil {
		return fmt.Errorf("selecting account: %w", err)
	}
	if !exists {
		return errors.New("user not found")
	}
	switch args[0] {
	case "balance":
		v, e := engine.Balance(ctx, *user)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(v)
	case "adjust":
		if *reason == "" || !validString(*key) {
			return errors.New("--reason and --idempotency-key are required")
		}
		return engine.Adjust(ctx, *user, *key, *units, *reason)
	case "suspend", "resume":
		if *reason == "" {
			return errors.New("--reason is required")
		}
		return engine.Suspend(ctx, *user, args[0] == "suspend", *reason)
	case "refund":
		if *reason == "" || *payment == "" || !validString(*key) || *paise <= 0 {
			return errors.New("--reason, --payment-id, --idempotency-key and positive --amount-paise are required")
		}
		if gateway == nil {
			return errors.New("razorpay is not configured")
		}
		if err := engine.AuditOperator(ctx, *user, "refund_request", *key+":"+*reason); err != nil {
			return err
		}
		r, e := engine.PrepareRefund(ctx, *user, *key, *payment, *paise)
		if e != nil {
			return e
		}
		if r.State == "processed" || r.State == "failed" {
			return json.NewEncoder(os.Stdout).Encode(r)
		}
		upstream, e := gateway.Refund(ctx, r.PaymentID, r.AmountPaise, r.ID)
		if e != nil {
			return e
		}
		if upstream.ID == "" || upstream.PaymentID != r.PaymentID || upstream.Amount != r.AmountPaise || upstream.Currency != "INR" {
			return errors.New("refund outcome requires reconciliation")
		}
		r, e = engine.CompleteRefund(ctx, r.ID, upstream.ID, upstream.Status)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(r)
	default:
		return fmt.Errorf("unknown billing command %q", args[0])
	}
}
func validString(s string) bool { return len(s) >= 8 && len(s) <= 128 }
