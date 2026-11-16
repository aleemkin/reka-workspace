package pricing

import (
	"errors"
	"math"
	"testing"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
)

func TestChargeIsExactPerNeuron(t *testing.T) {
	rate := api.RateCard{Version: "v1", PaisePerMillionNeurons: 1100}
	charge, err := Charge(rate, api.UsageReport{Known: true, InputTokens: 1310, OutputTokens: 1403, Neurons: 462})
	if err != nil || charge != 462*1100 {
		t.Fatal(charge, err)
	}
}

func TestChargeRejectsUnknownOrInconsistentUsage(t *testing.T) {
	rate := api.RateCard{Version: "v1", PaisePerMillionNeurons: 1}
	for name, usage := range map[string]api.UsageReport{
		"unknown":         {Neurons: 10},
		"negative input":  {Known: true, InputTokens: -1, Neurons: 10},
		"negative neuron": {Known: true, Neurons: -1},
	} {
		if _, err := Charge(rate, usage); !errors.Is(err, api.ErrInvalidUsage) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPriceRejectsOverflow(t *testing.T) {
	if _, err := Price(api.RateCard{PaisePerMillionNeurons: math.MaxInt64}, 2); err == nil {
		t.Fatal("overflow accepted")
	}
}
