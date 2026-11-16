// Package pricing converts Workers AI neurons into integer ledger units.
package pricing

import (
	api "github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/core/billing/money"
)

// Price returns the charge for a neuron count. One paise per million neurons
// is exactly one ledger unit per neuron, so the result is exact.
func Price(rate api.RateCard, neurons int64) (int64, error) {
	if neurons < 0 {
		return 0, api.ErrInvalidUsage
	}
	return money.Multiply(neurons, rate.PaisePerMillionNeurons)
}

// Charge prices measured usage. Unknown usage cannot be priced.
func Charge(rate api.RateCard, usage api.UsageReport) (int64, error) {
	if !usage.Known || usage.InputTokens < 0 || usage.OutputTokens < 0 {
		return 0, api.ErrInvalidUsage
	}
	return Price(rate, usage.Neurons)
}
