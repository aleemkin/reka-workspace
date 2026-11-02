package httpapi_test

import (
	"context"
	"net"
	"testing"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-commerce/rpcserver"
	api "github.com/aleemkin/reka-contracts/commerce"
	pb "github.com/aleemkin/reka-contracts/rpc/v1"
	"github.com/aleemkin/reka-platform/transport"
	"github.com/aleemkin/reka-platform/transport/testkit"
)

func remoteCommerce(t *testing.T, e *commerce.Engine) *api.Client {
	t.Helper()
	pki := testkit.New(t)
	pki.Role("commerce")
	server, _, err := transport.NewServer("core")
	if err != nil {
		t.Fatal(err)
	}
	pb.RegisterCommerceServer(server, &rpcserver.Server{Engine: e})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(listener)
	t.Cleanup(func() { server.Stop(); listener.Close() })
	pki.Role("core")
	conn, err := transport.Dial(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	client, err := api.NewClient(context.Background(), conn)
	if err != nil {
		t.Fatal(err)
	}
	return client
}
