package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	commerce "github.com/aleemkin/reka/internal/commerce/accounting"
	"github.com/aleemkin/reka/internal/commerce/migrations"
	"github.com/aleemkin/reka/internal/commerce/rpcserver"
	"github.com/aleemkin/reka/internal/commerce/workersai"
	api "github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/contracts/invocation"
	v1 "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	"github.com/aleemkin/reka/internal/platform/testdb"
	"github.com/aleemkin/reka/internal/platform/transport"
	"github.com/aleemkin/reka/internal/platform/transport/testkit"
	pool "github.com/aleemkin/reka/internal/platform/workersai"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestWorkersAIAdmissionAndBillingStayAtomicAcrossRPC(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, _ := testdb.Open(t)
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	engine, err := commerce.New(ctx, db, commerce.Config{Mode: commerce.ModeEnforced, RequireRecoveryGate: true, CheckpointKey: make([]byte, 32), Rates: []commerce.RateCard{{Version: "v1", PaisePerMillionNeurons: 1000}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = engine.SetRecoveryGate(ctx, true, true); err != nil {
		t.Fatal(err)
	}
	ledger, err := workersai.New(ctx, db, engine, []pool.Account{{Name: "primary", Weight: 1}})
	if err != nil {
		t.Fatal(err)
	}
	pki := testkit.New(t)
	pki.Role("commerce")
	server, _, err := transport.NewServer("core", "operator", "inference", "commerce")
	if err != nil {
		t.Fatal(err)
	}
	v1.RegisterCommerceServer(server, &rpcserver.Server{Engine: engine, WorkersAI: ledger})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(listener)
	defer server.Stop()
	dial := func(role string) *api.Client {
		pki.Role(role)
		conn, err := transport.Dial(listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		client, err := api.NewClient(ctx, conn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { client.Close() })
		return client
	}
	reservation := api.WorkersAIReservation{
		ID: "0123456789abcdef0123456789abcdef", Task: "extract", Model: "@cf/qwen/qwen3.8-27b", EstimatedNeurons: 500,
		Identity: invocation.Identity{TenantID: "owner", LogicalCallID: "logical", TariffVersion: "v1"}, Fingerprint: "fingerprint",
	}
	core := dial("core")
	if _, err = core.WorkersAIReserve(ctx, reservation); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("core reserved Workers AI capacity: %v", err)
	}
	client := dial("inference")
	if _, err = client.WorkersAIReserve(ctx, reservation); !errors.Is(err, commerce.ErrBillingRequired) {
		t.Fatalf("unfunded call admitted: %v", err)
	}
	if err = engine.Adjust(ctx, "owner", "fund", 1_000_000, "test"); err != nil {
		t.Fatal(err)
	}
	account, err := client.WorkersAIReserve(ctx, reservation)
	if err != nil || account != "primary" {
		t.Fatalf("funded call blocked: %q %v", account, err)
	}
	response, _ := json.Marshal(invocation.GenerateResponse{Content: `{"valid":true}`, Neurons: 120})
	usage := api.UsageReport{Known: true, InputTokens: 10, OutputTokens: 3, Neurons: 120, ActualModel: reservation.Model, Response: response}
	for range 2 {
		if err = client.WorkersAISettle(ctx, reservation.ID, "success", usage); err != nil {
			t.Fatal(err)
		}
	}
	balance, err := engine.Balance(ctx, "owner")
	if err != nil || balance.BalanceUnits != 1_000_000-120*1000 || balance.ReservedUnits != 0 {
		t.Fatalf("incorrect or repeated settlement: %+v %v", balance, err)
	}
	checkpoint, err := client.LookupCall(ctx, "owner", "logical", "fingerprint")
	if err != nil || checkpoint == nil || string(checkpoint.Response) != string(response) {
		t.Fatalf("checkpoint lost: %+v %v", checkpoint, err)
	}
	if err = client.WorkersAIReportFailure(ctx, "primary", "authentication", time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	reservation.ID = "fedcba9876543210fedcba9876543210"
	reservation.Identity.LogicalCallID = "logical-2"
	var retry *api.RetryError
	if _, err = client.WorkersAIReserve(ctx, reservation); !errors.As(err, &retry) {
		t.Fatalf("cooling account admitted: %v", err)
	}
	if err = engine.CheckInvariants(ctx); err != nil {
		t.Fatal(err)
	}
}
