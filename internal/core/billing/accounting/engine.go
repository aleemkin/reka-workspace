package accounting

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/core/billing/migrations"
	"github.com/aleemkin/reka/internal/platform/schema"
)

// DefaultMaxCallNeurons bounds one paid upstream call and sizes queued-work holds.
const DefaultMaxCallNeurons = 20000

type Engine struct {
	db   *sql.DB
	cfg  Config
	aead cipher.AEAD
}

// New initializes the shared ledger on the caller's pool. The caller retains pool ownership.
func New(ctx context.Context, db *sql.DB, cfg Config) (*Engine, error) {
	if db == nil {
		return nil, errors.New("commerce database is required")
	}
	if cfg.Mode == "" {
		cfg.Mode = ModeShadow
	}
	if cfg.Mode != ModeOff && cfg.Mode != ModeShadow && cfg.Mode != ModeEnforced {
		return nil, errors.New("invalid billing mode")
	}
	if cfg.MerchantStatus == "" {
		cfg.MerchantStatus = "non_gst_registered"
	}
	if cfg.MerchantStatus != "non_gst_registered" {
		return nil, errors.New("only non-GST-registered merchant receipts are supported")
	}
	if cfg.Environment == "" {
		cfg.Environment = "test"
	}
	if cfg.Environment != "test" && cfg.Environment != "live" {
		return nil, errors.New("invalid payment environment")
	}
	if cfg.MaxCallNeurons == 0 {
		cfg.MaxCallNeurons = DefaultMaxCallNeurons
	}
	if cfg.MaxCallNeurons < 1 || cfg.MaxCallNeurons > 10000000 {
		return nil, errors.New("invalid per-call neuron limit")
	}
	if cfg.TaskNeuronCeilings.Extract == 0 {
		cfg.TaskNeuronCeilings.Extract = cfg.MaxCallNeurons
	}
	if cfg.TaskNeuronCeilings.Question == 0 {
		cfg.TaskNeuronCeilings.Question = cfg.MaxCallNeurons
	}
	if cfg.TaskNeuronCeilings.Judge == 0 {
		cfg.TaskNeuronCeilings.Judge = cfg.MaxCallNeurons
	}
	for _, task := range []string{"extract_note", "generate_questions", "evaluate_attempt"} {
		if n := cfg.TaskNeuronCeilings.For(task); n < 1 || n > cfg.MaxCallNeurons {
			return nil, errors.New("task neuron ceiling must be positive and no greater than per-call limit")
		}
	}
	if cfg.MinTopupPaise == 0 {
		cfg.MinTopupPaise = 10000
	}
	if cfg.MaxTopupPaise == 0 {
		cfg.MaxTopupPaise = 500000
	}
	if cfg.MinTopupPaise < 1 || cfg.MaxTopupPaise < cfg.MinTopupPaise || cfg.MaxTopupPaise > math.MaxInt64/UnitsPerPaise {
		return nil, errors.New("invalid top-up bounds")
	}
	engine := &Engine{db: db, cfg: cfg}
	if len(cfg.CheckpointKey) > 0 {
		if len(cfg.CheckpointKey) != 32 {
			return nil, errors.New("checkpoint encryption key must be 32 bytes")
		}
		block, err := aes.NewCipher(cfg.CheckpointKey)
		if err != nil {
			return nil, err
		}
		engine.aead, err = cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
	}
	if cfg.Mode == ModeEnforced && !cfg.RequireRecoveryGate {
		return nil, errors.New("enforced billing requires durable recovery and reconciliation gates")
	}
	if cfg.Mode == ModeEnforced && engine.aead == nil {
		return nil, errors.New("enforced billing requires checkpoint encryption")
	}
	if err := schema.Require(ctx, db, "commerce_schema_migrations", migrations.Version); err != nil {
		return nil, err
	}
	for _, r := range cfg.Rates {
		if err := engine.PublishRate(ctx, r); err != nil {
			return nil, err
		}
	}
	if cfg.Mode == ModeEnforced {
		if _, err := engine.ResolveRate(ctx); err != nil {
			return nil, fmt.Errorf("enforced billing needs a published rate card: %w", err)
		}
	}
	return engine, nil
}
func (engine *Engine) Mode() string   { return engine.cfg.Mode }
func (engine *Engine) Config() Config { c := engine.cfg; c.CheckpointKey = nil; return c }
func (engine *Engine) Bind(q string) string {

	var b strings.Builder
	n := 0
	for _, r := range q {
		if r == '?' {
			n++
			fmt.Fprintf(&b, "$%d", n)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
func (engine *Engine) withTx(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := engine.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = f(tx); err != nil {
		return err
	}
	return tx.Commit()
}
func uid() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand unavailable")
	}
	return hex.EncodeToString(b)
}
func page(p Page) (int, string) {
	if p.Limit <= 0 {
		p.Limit = 50
	}
	if p.Limit > 200 {
		p.Limit = 200
	}
	return p.Limit, p.Before
}

// LoadConfig reads only explicit billing configuration. Rates are JSON RateCards.
func LoadConfig(getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	c := Config{Mode: strings.TrimSpace(getenv("BILLING_MODE")), MerchantStatus: strings.TrimSpace(getenv("BILLING_MERCHANT_STATUS")), MerchantName: strings.TrimSpace(getenv("BILLING_MERCHANT_NAME")), Environment: strings.TrimSpace(getenv("RAZORPAY_ENVIRONMENT"))}
	if raw := getenv("BILLING_RATES_JSON"); strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &c.Rates); err != nil {
			return c, errors.New("invalid BILLING_RATES_JSON")
		}
	}
	if raw := strings.TrimSpace(getenv("BILLING_CHECKPOINT_KEY")); raw != "" {
		b, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return c, errors.New("BILLING_CHECKPOINT_KEY must be base64")
		}
		c.CheckpointKey = b
	}
	for _, x := range []struct {
		name string
		dst  *int64
	}{{"BILLING_TOPUP_MIN_PAISE", &c.MinTopupPaise}, {"BILLING_TOPUP_MAX_PAISE", &c.MaxTopupPaise}} {
		if raw := strings.TrimSpace(getenv(x.name)); raw != "" {
			if err := json.Unmarshal([]byte(raw), x.dst); err != nil {
				return c, fmt.Errorf("%s must be an integer", x.name)
			}
		}
	}
	if raw := strings.TrimSpace(getenv("BILLING_MAX_CALL_NEURONS")); raw != "" {
		if err := json.Unmarshal([]byte(raw), &c.MaxCallNeurons); err != nil {
			return c, errors.New("invalid BILLING_MAX_CALL_NEURONS")
		}
	}
	if raw := strings.TrimSpace(getenv("BILLING_TASK_NEURON_CEILINGS")); raw != "" {
		if err := json.Unmarshal([]byte(raw), &c.TaskNeuronCeilings); err != nil {
			return c, errors.New("invalid BILLING_TASK_NEURON_CEILINGS")
		}
	}
	c.RequireRecoveryGate = getenv("BILLING_REQUIRE_RECOVERY_GATE") != "false"
	return c, nil
}

func (engine *Engine) lockAccount(ctx context.Context, tx *sql.Tx, tenant string) (Balance, error) {
	if strings.TrimSpace(tenant) == "" {
		return Balance{}, errors.New("tenant required")
	}
	if _, err := tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_accounts(tenant_id,balance_units,reserved_units,suspended) VALUES(?,0,0,0) ON CONFLICT(tenant_id) DO NOTHING"), tenant); err != nil {
		return Balance{}, err
	}
	q := "SELECT balance_units,reserved_units,suspended FROM commerce_accounts WHERE tenant_id=? FOR UPDATE"
	b := Balance{TenantID: tenant, Mode: engine.cfg.Mode, Currency: "INR"}
	var suspended int
	if err := tx.QueryRowContext(ctx, engine.Bind(q), tenant).Scan(&b.BalanceUnits, &b.ReservedUnits, &suspended); err != nil {
		return b, err
	}
	b.AvailableUnits = b.BalanceUnits - b.ReservedUnits
	b.Suspended = suspended != 0
	return b, nil
}
func (engine *Engine) Balance(ctx context.Context, tenant string) (Balance, error) {

	var b Balance
	err := engine.withTx(ctx, func(tx *sql.Tx) error { var err error; b, err = engine.lockAccount(ctx, tx, tenant); return err })
	return b, err
}
func (engine *Engine) Suspend(ctx context.Context, tenant string, suspended bool, reason string) error {

	if strings.TrimSpace(reason) == "" {
		return errors.New("suspension reason required")
	}
	return engine.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := engine.lockAccount(ctx, tx, tenant); err != nil {
			return err
		}
		flag := 0
		if suspended {
			flag = 1
		}
		_, err := tx.ExecContext(ctx, engine.Bind("UPDATE commerce_accounts SET suspended=? WHERE tenant_id=?"), flag, tenant)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_audit(id,tenant_id,action,reason,created_at) VALUES(?,?,?,?,?)"), uid(), tenant, "suspension", reason, time.Now().UnixMilli())
		return err
	})
}

// RecoveryGate stores durable reconciliation/recovery evidence. Enforced calls fail closed until both gates pass.
func (engine *Engine) SetRecoveryGate(ctx context.Context, recoveryOK, reconciliationOK bool) error {

	a, b := 0, 0
	if recoveryOK {
		a = 1
	}
	if reconciliationOK {
		b = 1
	}
	_, err := engine.db.ExecContext(ctx, engine.Bind("UPDATE commerce_control SET recovery_ok=?,reconciliation_ok=?,updated_at=? WHERE id=1"), a, b, time.Now().UnixMilli())
	return err
}
func (engine *Engine) PauseBilling(ctx context.Context) error {

	return engine.SetRecoveryGate(ctx, false, false)
}
func (engine *Engine) admission(ctx context.Context, tx *sql.Tx, b Balance) error {
	if b.Suspended {
		return ErrSuspended
	}
	if engine.cfg.Mode != ModeEnforced {
		return nil
	}
	if engine.cfg.RequireRecoveryGate {
		var a, c int
		if err := tx.QueryRowContext(ctx, "SELECT recovery_ok,reconciliation_ok FROM commerce_control WHERE id=1").Scan(&a, &c); err != nil {
			return err
		}
		if a != 1 || c != 1 {
			return ErrRecoveryPaused
		}
	}
	return nil
}

func (engine *Engine) AuditOperator(ctx context.Context, tenant, action, reason string) error {

	if tenant == "" || action == "" || strings.TrimSpace(reason) == "" {
		return errors.New("operator tenant, action and reason required")
	}
	_, err := engine.db.ExecContext(ctx, engine.Bind("INSERT INTO commerce_audit(id,tenant_id,action,reason,created_at) VALUES(?,?,?,?,?)"), uid(), tenant, action, reason, time.Now().UnixMilli())
	return err
}

// PublicConfig returns only settings safe for consumers and browser checkout.
func (engine *Engine) PublicConfig() api.Config {
	c := engine.cfg
	return api.Config{TaskNeuronCeilings: c.TaskNeuronCeilings, Mode: c.Mode, MerchantStatus: c.MerchantStatus, MerchantName: c.MerchantName, Environment: c.Environment, Rates: append([]RateCard(nil), c.Rates...), MaxCallNeurons: c.MaxCallNeurons, MinTopupPaise: c.MinTopupPaise, MaxTopupPaise: c.MaxTopupPaise, RequireRecoveryGate: c.RequireRecoveryGate}
}
