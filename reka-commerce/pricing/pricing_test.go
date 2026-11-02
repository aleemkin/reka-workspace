package pricing

import (
	"errors"
	"math"
	"testing"

	api "github.com/aleemkin/reka-contracts/commerce"
)

func TestPriceExactAndRejectsMetadataAndOverflow(t *testing.T) {
	p, err := Price(testRate(), measured())
	if err != nil || p != 8125 {
		t.Fatal(p, err)
	}
	for _, kind := range []string{"cache", "total", "unknown"} {
		u := measured()
		switch kind {
		case "cache":
			u.CachedTokens = 21
		case "total":
			u.TotalTokens++
		case "unknown":
			u.Known = false
		}
		if _, err = Price(testRate(), u); !errors.Is(err, api.ErrInvalidUsage) {
			t.Fatal(kind, err)
		}
	}
	r := testRate()
	r.OutputPaisePerMillion = math.MaxInt64
	if _, err = Estimate(r, 1, 2); err == nil {
		t.Fatal("overflow accepted")
	}
}

func testRate() api.RateCard {
	return api.RateCard{Version: "v1", Model: "model", InputPaisePerMillion: 100, CachedPaisePerMillion: 25, OutputPaisePerMillion: 500}
}
func measured() api.UsageReport {
	return api.UsageReport{Known: true, InputTokens: 20, CachedTokens: 5, OutputTokens: 10, ThinkingTokens: 3, TotalTokens: 33}
}
