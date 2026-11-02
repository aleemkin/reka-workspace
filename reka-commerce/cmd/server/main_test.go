package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-commerce/migrations"
	"github.com/aleemkin/reka-commerce/pricing"
	"github.com/aleemkin/reka-commerce/quota"
	"github.com/aleemkin/reka-commerce/rpcserver"
	api "github.com/aleemkin/reka-contracts/commerce"
	"github.com/aleemkin/reka-contracts/invocation"
	v1 "github.com/aleemkin/reka-contracts/rpc/v1"
	"github.com/aleemkin/reka-platform/testdb"
	"github.com/aleemkin/reka-platform/transport"
	"github.com/aleemkin/reka-platform/transport/testkit"
)

func TestQuotaAndMoneyStayAtomicAcrossRPC(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, dsn := testdb.Open(t)
	if err := migrations.Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := quota.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	l, err := quota.OpenLedger(ctx, dsn, quota.Limits{RPM: 60000})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	rate := commerce.RateCard{Version: "v1", Model: "model", InputPaisePerMillion: 100, CachedPaisePerMillion: 25, OutputPaisePerMillion: 400}
	if err = l.ConfigureCommerce(ctx, commerce.Config{Mode: commerce.ModeEnforced, RequireRecoveryGate: true, MerchantName: "test", MerchantStatus: "non_gst_registered", Environment: "test", Rates: []commerce.RateCard{rate}, Models: []string{"model"}, CheckpointKey: make([]byte, 32)}); err != nil {
		t.Fatal(err)
	}
	if err = l.Commerce().SetRecoveryGate(ctx, true, true); err != nil {
		t.Fatal(err)
	}
	pki := testkit.New(t)
	pki.Role("commerce")
	server, _, err := transport.NewServer("core", "operator", "llm", "commerce")
	if err != nil {
		t.Fatal(err)
	}
	v1.RegisterCommerceServer(server, &rpcserver.Server{Engine: l.Commerce(), Ledger: l, Project: "project", Models: map[string]bool{"model": true}})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(listener)
	defer server.Stop()
	defer listener.Close()
	pki.Role("llm")
	conn, err := transport.Dial(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	client, err := api.NewClient(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	req := invocation.GenerateRequest{Identity: invocation.Identity{Model: "model", TenantID: "owner", LogicalCallID: "logical", TariffVersion: "v1"}, InputFingerprint: "fingerprint", MaxTokens: 20, ExactInputKnown: true, ExactInputTokens: 10}
	var wait time.Duration
	wait, err = client.QuotaReserve(ctx, "id", "project", req, 0)
	if !errors.Is(err, commerce.ErrBillingRequired) {
		t.Fatalf("unfunded admitted: %v", err)
	}
	var count int
	if err = l.DB().QueryRow("SELECT count(*) FROM llm_upstream_invocations").Scan(&count); err != nil || count != 0 {
		t.Fatalf("unfunded quota committed: %d %v", count, err)
	}
	if err = l.Commerce().Adjust(ctx, "owner", "fund", 1000000, "test"); err != nil {
		t.Fatal(err)
	}
	if wait, err = client.QuotaReserve(ctx, "id", "project", req, 0); err != nil || wait != 0 {
		t.Fatalf("funded call blocked: %s %v", wait, err)
	}
	resp := &invocation.GenerateResponse{UsageKnown: true, PromptTokens: 10, CandidateTokens: 3, TotalTokens: 13, ModelName: "model-version", Content: `{"valid":true}`}
	if err = client.QuotaSettle(ctx, "id", "success", resp); err != nil {
		t.Fatal(err)
	}
	if err = client.QuotaSettle(ctx, "id", "success", resp); err != nil {
		t.Fatal(err)
	}
	price, _ := pricing.Price(rate, commerce.UsageReport{Known: true, InputTokens: 10, OutputTokens: 3, TotalTokens: 13})
	balance, err := l.Commerce().Balance(ctx, "owner")
	if err != nil || balance.BalanceUnits != 1000000-price || balance.ReservedUnits != 0 {
		t.Fatalf("incorrect/repeated settlement: %+v %v", balance, err)
	}
	checkpoint, err := client.LookupCall(ctx, "owner", "logical", "fingerprint")
	if err != nil || checkpoint == nil {
		t.Fatalf("checkpoint lost: %v", err)
	}
	var replay invocation.GenerateResponse
	if json.Unmarshal(checkpoint.Response, &replay) != nil || replay.Content != resp.Content {
		t.Fatal("checkpoint mismatch")
	}
	if err = l.Commerce().CheckInvariants(ctx); err != nil {
		t.Fatal(err)
	}
}
