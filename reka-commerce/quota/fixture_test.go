package quota

import (
	"context"
	"testing"

	"github.com/aleemkin/reka-platform/testdb"
)

func testDSN(t *testing.T) string {
	t.Helper()
	pool, dsn := testdb.Open(t)
	if err := Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	return dsn
}

func openLedger(t *testing.T, dsn string, limits Limits) *Ledger {
	t.Helper()
	ledger, err := OpenLedger(context.Background(), dsn, limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ledger.Close() })
	return ledger
}
