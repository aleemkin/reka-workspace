package workersai

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/core/billing/accounting"
	"github.com/aleemkin/reka/internal/core/billing/migrations"
	"github.com/aleemkin/reka/internal/platform/testdb"
	pool "github.com/aleemkin/reka/internal/platform/workersai"
)

var now = time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)

func TestChooseLowestWeightedUsage(t *testing.T) {
	candidates := []candidate{
		{name: "a", weight: 1, used: 300},
		{name: "b", weight: 2, used: 500}, // 250 per weight unit
		{name: "c", weight: 1, used: 260},
	}
	if got, _ := choose(candidates, nil, 10, now); got != "b" {
		t.Fatalf("chose %q", got)
	}
}

func TestChooseBreaksTiesByOrder(t *testing.T) {
	candidates := []candidate{{name: "a", weight: 1}, {name: "b", weight: 1}}
	if got, _ := choose(candidates, nil, 1, now); got != "a" {
		t.Fatalf("chose %q", got)
	}
}

func TestChooseSkipsExcludedCoolingAndExhausted(t *testing.T) {
	candidates := []candidate{
		{name: "excluded", weight: 1},
		{name: "cooling", weight: 1, cooldownUntil: now.Add(time.Minute).UnixMilli()},
		{name: "full", weight: 1, limit: 100, used: 95},
		{name: "busy", weight: 1, used: 1000},
	}
	if got, _ := choose(candidates, []string{"excluded"}, 10, now); got != "busy" {
		t.Fatalf("chose %q", got)
	}
	got, retry := choose(candidates[:3], []string{"excluded"}, 10, now)
	if got != "" || !retry.Equal(now.Add(time.Minute)) {
		t.Fatalf("got %q retry %v", got, retry)
	}
}

func TestChooseRetriesAtNextUTCDayWhenAllLimitsReached(t *testing.T) {
	got, retry := choose([]candidate{{name: "a", weight: 1, limit: 10, used: 10}}, nil, 1, now)
	if got != "" || !retry.Equal(time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("got %q retry %v", got, retry)
	}
}

func newLedger(t *testing.T, mode string, accounts ...pool.Account) (*Ledger, *accounting.Engine) {
	t.Helper()
	ctx := context.Background()
	db, _ := testdb.Open(t)
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	engine, err := accounting.New(ctx, db, accounting.Config{Mode: mode, RequireRecoveryGate: true, CheckpointKey: make([]byte, 32), Rates: []accounting.RateCard{{Version: "v1", PaisePerMillionNeurons: 100}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = engine.SetRecoveryGate(ctx, true, true); err != nil {
		t.Fatal(err)
	}
	ledger, err := New(ctx, db, engine, accounts)
	if err != nil {
		t.Fatal(err)
	}
	ledger.now = func() time.Time { return now }
	return ledger, engine
}

func callID(n int) string { return fmt.Sprintf("%032x", n) }

func speech(n int, estimate int64, exclude ...string) Reservation {
	return Reservation{ID: callID(n), Task: TaskSpeech, Model: "@cf/openai/whisper-large-v3-turbo", EstimatedNeurons: estimate, Exclude: exclude, Identity: api.Invocation{TenantID: "owner"}}
}

func TestReserveBalancesSpeechAndLanguageModelTogether(t *testing.T) {
	ctx := context.Background()
	ledger, engine := newLedger(t, accounting.ModeEnforced, pool.Account{Name: "a", Weight: 1}, pool.Account{Name: "b", Weight: 1})
	if err := engine.Adjust(ctx, "owner", "fund", 100_000_000, "test funds"); err != nil {
		t.Fatal(err)
	}
	first, err := ledger.Reserve(ctx, speech(1, 500))
	if err != nil || first != "a" {
		t.Fatalf("first=%q err=%v", first, err)
	}
	llm := Reservation{ID: callID(2), Task: "extract", Model: "@cf/qwen/qwen3.8-27b", EstimatedNeurons: 400,
		Identity: api.Invocation{TenantID: "owner", LogicalCallID: "job/extract/1", Fingerprint: "digest", TariffVersion: "v1"}}
	second, err := ledger.Reserve(ctx, llm)
	if err != nil || second != "b" {
		t.Fatalf("second=%q err=%v", second, err)
	}
	// Settlement replaces the 400 reserved neurons with 120 measured ones.
	if err = ledger.Settle(ctx, llm.ID, "success", api.UsageReport{Known: true, InputTokens: 10, OutputTokens: 20, Neurons: 120, ActualModel: llm.Model}); err != nil {
		t.Fatal(err)
	}
	third, err := ledger.Reserve(ctx, speech(3, 100))
	if err != nil || third != "b" {
		t.Fatalf("third=%q err=%v", third, err)
	}
	balance, err := engine.Balance(ctx, "owner")
	if err != nil || balance.BalanceUnits != 100_000_000-120*100 || balance.ReservedUnits != 0 {
		t.Fatalf("balance=%+v err=%v", balance, err)
	}
	var speechCharges int
	if err = ledger.db.QueryRow("SELECT count(*) FROM commerce_invocations WHERE id IN ($1,$2)", callID(1), callID(3)).Scan(&speechCharges); err != nil || speechCharges != 0 {
		t.Fatalf("speech must not be billed: %d %v", speechCharges, err)
	}
}

func TestReserveIsIdempotentAndBillableRepeatIsUnknown(t *testing.T) {
	ctx := context.Background()
	ledger, engine := newLedger(t, accounting.ModeEnforced, pool.Account{Name: "a"}, pool.Account{Name: "b"})
	if err := engine.Adjust(ctx, "owner", "fund", 100_000_000, "test funds"); err != nil {
		t.Fatal(err)
	}
	first, _ := ledger.Reserve(ctx, speech(1, 10))
	again, err := ledger.Reserve(ctx, speech(1, 10))
	if err != nil || again != first {
		t.Fatalf("repeat=%q first=%q err=%v", again, first, err)
	}
	billable := Reservation{ID: callID(2), Task: "judge", Model: "m", EstimatedNeurons: 10, Identity: api.Invocation{TenantID: "owner", LogicalCallID: "job/judge/1", Fingerprint: "d", TariffVersion: "v1"}}
	if _, err = ledger.Reserve(ctx, billable); err != nil {
		t.Fatal(err)
	}
	if _, err = ledger.Reserve(ctx, billable); !errors.Is(err, api.ErrUnknownCall) {
		t.Fatalf("repeat billable reservation: %v", err)
	}
}

func TestUnfundedBillableReservationLeavesNoUsage(t *testing.T) {
	ctx := context.Background()
	ledger, _ := newLedger(t, accounting.ModeEnforced, pool.Account{Name: "a"})
	_, err := ledger.Reserve(ctx, Reservation{ID: callID(1), Task: "extract", Model: "m", EstimatedNeurons: 10, Identity: api.Invocation{TenantID: "owner", LogicalCallID: "l", Fingerprint: "d", TariffVersion: "v1"}})
	if !errors.Is(err, api.ErrBillingRequired) {
		t.Fatalf("unfunded call admitted: %v", err)
	}
	var rows int
	if err = ledger.db.QueryRow("SELECT (SELECT count(*) FROM workers_ai_calls)+(SELECT count(*) FROM workers_ai_usage)").Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("rolled-back reservation left %d rows: %v", rows, err)
	}
}

func TestFailureCooldownAndSettlementOutcomes(t *testing.T) {
	ctx := context.Background()
	ledger, _ := newLedger(t, accounting.ModeOff, pool.Account{Name: "a"}, pool.Account{Name: "b"})
	if err := ledger.ReportFailure(ctx, "a", "authentication", now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got, _ := ledger.Reserve(ctx, speech(1, 50)); got != "b" {
		t.Fatalf("cooling account selected: %q", got)
	}
	if _, err := ledger.Reserve(ctx, speech(2, 50, "b")); err == nil {
		t.Fatal("expected no eligible account")
	} else {
		var retry *api.RetryError
		if !errors.As(err, &retry) || !retry.At.Equal(now.Add(time.Minute)) {
			t.Fatalf("retry error: %v", err)
		}
	}
	// A definite failure releases its reservation.
	if err := ledger.Settle(ctx, callID(1), "failed", api.UsageReport{}); err != nil {
		t.Fatal(err)
	}
	var reserved, used int64
	if err := ledger.db.QueryRow("SELECT reserved_neurons,used_neurons FROM workers_ai_usage WHERE account='b'").Scan(&reserved, &used); err != nil || reserved != 0 || used != 0 {
		t.Fatalf("reserved=%d used=%d err=%v", reserved, used, err)
	}
	if err := ledger.Settle(ctx, callID(1), "success", api.UsageReport{Known: true, Neurons: 1}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("conflicting settlement accepted: %v", err)
	}
	ledger.now = func() time.Time { return now.Add(11 * time.Minute) }
	if got, _ := ledger.Reserve(ctx, speech(3, 50, "b")); got != "a" {
		t.Fatalf("cooldown did not expire: %q", got)
	}
}

func TestDailyLimitAndRemovedAccounts(t *testing.T) {
	ctx := context.Background()
	ledger, engine := newLedger(t, accounting.ModeOff, pool.Account{Name: "a", DailyNeuronLimit: 100}, pool.Account{Name: "old"})
	ledger2, err := New(ctx, ledger.db, engine, []pool.Account{{Name: "a", Weight: 1, DailyNeuronLimit: 100}})
	if err != nil {
		t.Fatal(err)
	}
	ledger2.now = ledger.now
	if got, err := ledger2.Reserve(ctx, speech(1, 80)); err != nil || got != "a" {
		t.Fatalf("got %q err %v", got, err)
	}
	if _, err := ledger2.Reserve(ctx, speech(2, 30)); err == nil || !strings.Contains(err.Error(), "capacity") {
		t.Fatalf("limit not enforced or removed account selected: %v", err)
	}
}

func TestConcurrentReservationsSpreadAcrossAccounts(t *testing.T) {
	ctx := context.Background()
	ledger, _ := newLedger(t, accounting.ModeOff, pool.Account{Name: "a"}, pool.Account{Name: "b"})
	var wg sync.WaitGroup
	for n := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := ledger.Reserve(ctx, speech(n, 10)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	rows, err := ledger.db.Query("SELECT account,reserved_neurons FROM workers_ai_usage ORDER BY account")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var account string
		var reserved int64
		if err := rows.Scan(&account, &reserved); err != nil || reserved != 100 {
			t.Fatalf("%s reserved %d: %v", account, reserved, err)
		}
	}
}

func TestReservationRejectsConflictingIdentity(t *testing.T) {
	ledger, _ := newLedger(t, accounting.ModeOff, pool.Account{Name: "a"})
	ctx := context.Background()
	r := speech(1, 10)
	if _, err := ledger.Reserve(ctx, r); err != nil {
		t.Fatal(err)
	}
	r.Identity.TenantID = "another-owner"
	if _, err := ledger.Reserve(ctx, r); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("foreign id replay accepted: %v", err)
	}
}

func TestBillableLateUsageCanResolveUnknownMeasurement(t *testing.T) {
	ctx := context.Background()
	ledger, engine := newLedger(t, accounting.ModeEnforced, pool.Account{Name: "a"})
	if err := engine.Adjust(ctx, "owner", "fund", 100_000_000, "test funds"); err != nil {
		t.Fatal(err)
	}
	r := Reservation{ID: callID(1), Task: "extract_note", Model: "m", EstimatedNeurons: 100, Identity: api.Invocation{TenantID: "owner", LogicalCallID: "l", Fingerprint: "d", TariffVersion: "v1"}}
	if _, err := ledger.Reserve(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Settle(ctx, r.ID, "success", api.UsageReport{Response: []byte("ok")}); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Settle(ctx, r.ID, "success", api.UsageReport{Known: true, Neurons: 80, ActualModel: "m", Response: []byte("ok")}); err != nil {
		t.Fatal("late measured usage rejected", err)
	}
	if err := engine.CheckInvariants(ctx); err != nil {
		t.Fatal(err)
	}
}
