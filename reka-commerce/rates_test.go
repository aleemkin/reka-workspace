package commerce

import (
	"errors"
	"math"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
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
		if _, err = Price(testRate(), u); !errors.Is(err, ErrInvalidUsage) {
			t.Fatal(kind, err)
		}
	}
	r := testRate()
	r.OutputPaisePerMillion = math.MaxInt64
	if _, err = Estimate(r, 1, 2); err == nil {
		t.Fatal("overflow accepted")
	}
}
