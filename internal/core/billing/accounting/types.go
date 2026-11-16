// Package accounting owns PostgreSQL accounting and monetary invariants.
package accounting

import (
	"context"
	"database/sql"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
)

type Capture = api.Capture
type Receipt = api.Receipt
type Refund = api.Refund
type Invocation = api.Invocation
type Webhook = api.Webhook

// Config contains Core billing settings. Encryption keys never enter public contracts.
type Config struct {
	TaskNeuronCeilings  api.TaskNeuronCeilings
	Mode                string
	MerchantStatus      string
	MerchantName        string
	Environment         string
	Rates               []RateCard
	CheckpointKey       []byte
	MaxCallNeurons      int64
	MinTopupPaise       int64
	MaxTopupPaise       int64
	RequireRecoveryGate bool
}
type Page = api.Page
type Balance = api.Balance
type RateCard = api.RateCard
type Call = api.Call
type Usage = api.Usage
type Checkout = api.Checkout
type UsageReport = api.UsageReport
type Hold = api.Hold

const ModeOff = api.ModeOff
const ModeShadow = api.ModeShadow
const ModeEnforced = api.ModeEnforced
const UnitsPerINR = api.UnitsPerINR
const UnitsPerPaise = api.UnitsPerPaise

var ErrBillingRequired = api.ErrBillingRequired
var ErrConflict = api.ErrConflict
var ErrNotFound = api.ErrNotFound
var ErrSuspended = api.ErrSuspended
var ErrRecoveryPaused = api.ErrRecoveryPaused
var ErrUnknownCall = api.ErrUnknownCall
var ErrClaimLost = api.ErrClaimLost
var ErrInvalidUsage = api.ErrInvalidUsage
var ErrInputLimit = api.ErrInputLimit

// DBTX is satisfied by database/sql pools and transactions.
type DBTX interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type RetryError = api.RetryError

var ErrInvalidRequest = api.ErrInvalidRequest
var ErrPaymentsUnavailable = api.ErrPaymentsUnavailable
