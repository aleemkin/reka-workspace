package gemini

import (
	"context"
	"database/sql"
	"net"
	"testing"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-commerce/migrations"
	"github.com/aleemkin/reka-commerce/quota"
	"github.com/aleemkin/reka-commerce/rpcserver"
	v1 "github.com/aleemkin/reka-contracts/rpc/v1"
	"github.com/aleemkin/reka-platform/testdb"
	"github.com/aleemkin/reka-platform/transport"
	"github.com/aleemkin/reka-platform/transport/testkit"
)

type Limits = quota.Limits
type testLedger struct {
	*Ledger
	db *sql.DB
}

func testDSN(t *testing.T) string {
	t.Helper()
	pool, dsn := testdb.Open(t)
	if err := quota.Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	return dsn
}
func openTestLedger(t *testing.T, ctx context.Context, dsn string, limits Limits, cfg commerce.Config) (*testLedger, error) {
	t.Helper()
	real, err := quota.OpenLedger(ctx, dsn, limits)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { real.Close() })
	if err = real.ConfigureCommerce(ctx, cfg); err != nil {
		return nil, err
	}
	pki := testkit.New(t)
	pki.Role("commerce")
	server, _, err := transport.NewServer("operator")
	if err != nil {
		return nil, err
	}
	v1.RegisterCommerceServer(server, &rpcserver.Server{Engine: real.Commerce(), Ledger: real, Project: "project", Models: map[string]bool{"model": true, "balanced": true, "flagship": true}})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	go server.Serve(listener)
	t.Cleanup(func() { server.Stop(); listener.Close() })
	pki.Role("operator")
	remote, err := OpenRemoteLedger(ctx, listener.Addr().String())
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { remote.Close() })
	return &testLedger{Ledger: remote, db: real.DB()}, nil
}
