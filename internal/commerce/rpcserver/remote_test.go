package rpcserver_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	. "github.com/aleemkin/reka/internal/commerce/accounting"
	"github.com/aleemkin/reka/internal/commerce/migrations"
	"github.com/aleemkin/reka/internal/commerce/rpcserver"
	api "github.com/aleemkin/reka/internal/contracts/commerce"
	v1 "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	"github.com/aleemkin/reka/internal/platform/testdb"
	"github.com/aleemkin/reka/internal/platform/transport"
	"github.com/aleemkin/reka/internal/platform/transport/testkit"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func dialClient(ctx context.Context, target string) (*api.Client, error) {
	conn, err := transport.Dial(target)
	if err != nil {
		return nil, err
	}
	c, err := api.NewClient(ctx, conn)
	if err != nil {
		conn.Close()
	}
	return c, err
}
func TestRemoteCommercePrecisionIdentityAndPermissions(t *testing.T) {
	db, _ := testdb.Open(t)
	if err := migrations.Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	e, err := New(context.Background(), db, Config{Mode: ModeShadow, MerchantStatus: "non_gst_registered", Environment: "test"})
	if err != nil {
		t.Fatal(err)
	}
	const units = int64(9007199254740993)
	if err = e.Adjust(context.Background(), "owner", "seed", units, "test"); err != nil {
		t.Fatal(err)
	}
	checkout, err := e.CreateCheckout(context.Background(), "owner", "checkout", 10000)
	if err != nil {
		t.Fatal(err)
	}
	pki := testkit.New(t)
	pki.Role("commerce")
	server, _, err := transport.NewServer("core", "operator", "inference", "commerce")
	if err != nil {
		t.Fatal(err)
	}
	v1.RegisterCommerceServer(server, &rpcserver.Server{Engine: e})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(listener)
	defer server.Stop()
	defer listener.Close()
	pki.Role("core")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	remote, err := dialClient(ctx, listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	b, err := remote.Balance(ctx, "owner")
	if err != nil || b.BalanceUnits != units {
		t.Fatalf("money precision lost: %+v %v", b, err)
	}
	c, err := remote.GetCheckout(ctx, "owner", checkout.ID)
	if err != nil || c.TenantID != "owner" {
		t.Fatalf("tenant lost: %+v %v", c, err)
	}
	if _, err = remote.GetCheckout(ctx, "foreign", checkout.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign access: %v", err)
	}
	if err = remote.Adjust(ctx, "owner", "bad", 1, "test"); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("Core gained operator privilege: %v", err)
	}
	pki.Role("inference")
	other, err := dialClient(ctx, listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err = other.Balance(ctx, "owner"); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("Inference gained balance access: %v", err)
	}
	pki.Role("stranger")
	if bad, err := dialClient(ctx, listener.Addr().String()); err == nil {
		bad.Close()
		t.Fatal("unknown workload authenticated")
	}
}
