package quota

import (
	"context"
	"github.com/aleemkin/reka-platform/testdb"
	"testing"
)

func testDSN(t *testing.T) string {
	t.Helper()
	pool, dsn := testdb.Open(t)
	if err := Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	return dsn
}
