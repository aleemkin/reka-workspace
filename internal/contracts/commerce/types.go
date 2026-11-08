// Package commerce owns exact, durable INR accounting. It has no HTTP or provider dependencies.
package commerce

import (
	"errors"
	"time"
)

const (
	ModeOff             = "off"
	ModeShadow          = "shadow"
	ModeEnforced        = "enforced"
	UnitsPerINR   int64 = 100000000
	UnitsPerPaise int64 = 1000000
)

var (
	ErrInvalidRequest      = errors.New("invalid billing request")
	ErrPaymentsUnavailable = errors.New("payments unavailable")
	ErrBillingRequired     = errors.New("billing_required")
	ErrConflict            = errors.New("billing conflict")
	ErrNotFound            = errors.New("billing record not found")
	ErrSuspended           = errors.New("billing account suspended")
	ErrRecoveryPaused      = errors.New("billing reconciliation required")
	ErrUnknownCall         = errors.New("upstream outcome unresolved")
	ErrClaimLost           = errors.New("job claim lost")
	ErrInvalidUsage        = errors.New("inconsistent upstream usage metadata")
	ErrInputLimit          = errors.New("paid request neuron limit exceeded")
)

// TaskNeuronCeilings sizes holds and bounds paid calls by learning task.
type TaskNeuronCeilings struct {
	Extract  int64 `json:"extract"`
	Question int64 `json:"question"`
	Judge    int64 `json:"judge"`
}

func (c TaskNeuronCeilings) For(task string) int64 {
	var n int64
	switch task {
	case "extract_note":
		n = c.Extract
	case "generate_questions":
		n = c.Question
	case "evaluate_attempt":
		n = c.Judge
	}
	if n == 0 {
		return 20000
	}
	return n
}

type Config struct {
	TaskNeuronCeilings  TaskNeuronCeilings `json:"task_neuron_ceilings"`
	GatewayKeyID        string             `json:"gateway_key_id"`
	PaymentsEnabled     bool               `json:"payments_enabled"`
	Mode                string             `json:"mode"`
	MerchantStatus      string             `json:"merchant_status"`
	MerchantName        string             `json:"merchant_name"`
	Environment         string             `json:"environment"`
	Rates               []RateCard         `json:"rates"`
	MaxCallNeurons      int64              `json:"max_call_neurons"`
	MinTopupPaise       int64              `json:"min_topup_paise"`
	MaxTopupPaise       int64              `json:"max_topup_paise"`
	RequireRecoveryGate bool               `json:"require_recovery_gate"`
}

// RateCard prices Workers AI neurons. One rate applies to every model because
// neurons already normalize model cost.
type RateCard struct {
	Version                string `json:"version"`
	PaisePerMillionNeurons int64  `json:"paise_per_million_neurons"`
	CreatedAt              int64  `json:"created_at"`
}
type Balance struct {
	TenantID       string `json:"tenant_id"`
	BalanceUnits   int64  `json:"balance_units"`
	ReservedUnits  int64  `json:"reserved_units"`
	AvailableUnits int64  `json:"available_units"`
	Suspended      bool   `json:"suspended"`
	Mode           string `json:"mode"`
	Currency       string `json:"currency"`
}
type Page struct {
	Limit  int
	Before string
}
type Usage struct {
	ID            string `json:"id"`
	TenantID      string `json:"tenant_id"`
	LogicalCallID string `json:"logical_call_id"`
	JobID         string `json:"job_id,omitempty"`
	OperationID   string `json:"operation_id,omitempty"`
	Model         string `json:"model"`
	TariffVersion string `json:"tariff_version"`
	Outcome       string `json:"outcome"`
	UsageKnown    bool   `json:"usage_known"`
	Disposition   string `json:"billing_disposition"`
	InputTokens   int64  `json:"input_tokens"`
	OutputTokens  int64  `json:"output_tokens"`
	Neurons       int64  `json:"neurons"`
	ChargeUnits   int64  `json:"charge_units"`
	CreatedAt     int64  `json:"created_at"`
}
type Checkout struct {
	ID          string `json:"id"`
	TenantID    string `json:"tenant_id"`
	AmountPaise int64  `json:"amount_paise"`
	Currency    string `json:"currency"`
	Environment string `json:"environment"`
	OrderID     string `json:"order_id,omitempty"`
	PaymentID   string `json:"payment_id,omitempty"`
	State       string `json:"state"`
	CreatedAt   int64  `json:"created_at"`
}
type Capture struct {
	CheckoutID, OrderID, PaymentID, Environment string
	AmountPaise                                 int64
	Currency                                    string
}
type Receipt struct {
	ID             string `json:"id"`
	PaymentID      string `json:"payment_id"`
	AmountPaise    int64  `json:"amount_paise"`
	Currency       string `json:"currency"`
	MerchantName   string `json:"merchant_name"`
	MerchantStatus string `json:"merchant_status"`
	CreatedAt      int64  `json:"created_at"`
}
type Refund struct {
	ID              string `json:"id"`
	TenantID        string `json:"tenant_id"`
	PaymentID       string `json:"payment_id"`
	AmountPaise     int64  `json:"amount_paise"`
	GatewayRefundID string `json:"gateway_refund_id,omitempty"`
	State           string `json:"state"`
	CreatedAt       int64  `json:"created_at"`
}
type Hold struct {
	ID          string `json:"id"`
	TenantID    string `json:"tenant_id"`
	AmountUnits int64  `json:"amount_units"`
	State       string `json:"state"`
	JobID       string `json:"job_id,omitempty"`
	ExpiresAt   int64  `json:"expires_at"`
}
type Invocation struct {
	ID, TenantID, LogicalCallID, Fingerprint, OperationID, JobID, ClaimToken, Model, TariffVersion, HoldID, Pool string
	Task, CallGroup                                                                                              string
	CallAttempt                                                                                                  int64
	EstimatedNeurons                                                                                             int64
	Now                                                                                                          time.Time
}

// UsageReport is the provider-measured outcome of one upstream call.
type UsageReport struct {
	Known                              bool
	InputTokens, OutputTokens, Neurons int64
	ActualModel                        string
	Response                           []byte
}
type Call struct {
	ID, Fingerprint, State, InvocationID string
	Response                             []byte
	Attempt                              int64
}
type Webhook struct {
	ID, Kind  string
	Body      []byte
	CreatedAt int64
}
