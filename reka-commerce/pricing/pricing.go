// Package pricing computes exact token costs in integer ledger units.
package pricing

import (
	"github.com/aleemkin/reka-commerce/internal/money"
	api "github.com/aleemkin/reka-contracts/commerce"
)

// One paise/million tokens is exactly one ledger unit/token.
func Estimate(rate api.RateCard, input, maxOutput int64) (int64, error) {
	a, err := money.Multiply(input, rate.InputPaisePerMillion)
	if err != nil {
		return 0, err
	}
	b, err := money.Multiply(maxOutput, rate.OutputPaisePerMillion)
	if err != nil {
		return 0, err
	}
	return money.Add(a, b)
}
func Price(rate api.RateCard, usage api.UsageReport) (int64, error) {
	if !usage.Known {
		return 0, api.ErrInvalidUsage
	}
	if usage.InputTokens < 0 || usage.CachedTokens < 0 || usage.CachedTokens > usage.InputTokens || usage.OutputTokens < 0 || usage.ThinkingTokens < 0 || usage.TotalTokens < 0 {
		return 0, api.ErrInvalidUsage
	}
	output, err := money.Add(usage.OutputTokens, usage.ThinkingTokens)
	if err != nil {
		return 0, api.ErrInvalidUsage
	}
	expected, err := money.Add(usage.InputTokens, output)
	if err != nil || usage.TotalTokens != expected {
		return 0, api.ErrInvalidUsage
	}
	a, err := money.Multiply(usage.InputTokens-usage.CachedTokens, rate.InputPaisePerMillion)
	if err != nil {
		return 0, err
	}
	b, err := money.Multiply(usage.CachedTokens, rate.CachedPaisePerMillion)
	if err != nil {
		return 0, err
	}
	c, err := money.Multiply(output, rate.OutputPaisePerMillion)
	if err != nil {
		return 0, err
	}
	a, err = money.Add(a, b)
	if err != nil {
		return 0, err
	}
	return money.Add(a, c)
}
