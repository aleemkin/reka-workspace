package rpcserver_test

import (
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/contracts/learning"
	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	"github.com/aleemkin/reka/internal/inference/provider"
	"github.com/aleemkin/reka/internal/inference/rpcserver"
	"github.com/aleemkin/reka/internal/platform/transport"
	"github.com/aleemkin/reka/internal/platform/transport/testkit"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type repairProvider struct {
	mu        sync.Mutex
	requests  []provider.GenerateRequest
	deadlines []time.Duration
}

func (p *repairProvider) GenerateContent(ctx context.Context, r provider.GenerateRequest) (*provider.GenerateResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, r)
	deadline, _ := ctx.Deadline()
	p.deadlines = append(p.deadlines, time.Until(deadline))
	if len(p.requests)%2 == 1 {
		return &provider.GenerateResponse{Content: "not JSON"}, nil
	}
	return &provider.GenerateResponse{ModelName: "actual-model", Content: `{"concepts":[{"key":"energy","title":"Energy production","statement":"Mitochondria generate ATP through cellular respiration.","kind":"mechanism","importance":"core","key_terms":[{"term":"ATP"}],"anchors":[{"quote":"cellular respiration"}]}]}`}, nil
}
func TestTypedLearningRepairsKeepStableIdentityAndRejectUnknownVersions(t *testing.T) {
	pki := testkit.New(t)
	pki.Role("inference")
	server, _, err := transport.NewServerTimeout(transport.TaskTimeout, "core", "commerce")
	if err != nil {
		t.Fatal(err)
	}
	upstream := &repairProvider{}
	pb.RegisterLanguageModelServer(server, &rpcserver.Learning{Provider: upstream, Models: rpcserver.Models{Extract: "configured-model", Question: "question-model", Judge: "judge-model"}})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(listener)
	defer server.Stop()
	defer listener.Close()
	pki.Role("core")
	conn, err := transport.DialTimeout(listener.Addr().String(), transport.TaskTimeout)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client := pb.NewLanguageModelClient(conn)
	request := &pb.ExtractConceptsRequest{TaskVersion: learning.TaskVersion, Identity: &pb.Identity{TenantId: "owner", JobId: "job", OperationId: "operation", ClaimToken: "claim", TariffVersion: "rate", HoldId: "audio-hold", Pool: "background", Purpose: "extract_note"}, NoteTitle: "Biology", Content: "Mitochondria generate ATP through cellular respiration."}
	for range 2 {
		out, err := client.ExtractConcepts(context.Background(), request)
		if err != nil {
			t.Fatal(err)
		}
		if out.Model != "actual-model" || len(out.Concepts) != 1 || out.Concepts[0].Key != "energy" {
			t.Fatal("typed extraction changed", out)
		}
	}
	upstream.mu.Lock()
	for i, r := range upstream.requests {
		step := i%2 + 1
		expected := []string{"job:extract_note:1", "job:extract_note:2"}[step-1]
		if r.LogicalCallID != expected || r.TenantID != "owner" || r.Model != "configured-model" || r.ClaimToken != "claim" || r.TariffVersion != "rate" || r.JobID != "job" || r.OperationID != "operation" {
			t.Errorf("repair identity changed: %+v", r.Identity)
		}
		if (r.HoldID != "") != (step == 1) {
			t.Error("audio hold reused by repair")
		}
		if step == 2 && !strings.Contains(r.Prompt, "JSON syntax error") {
			t.Error("repair feedback missing")
		}
		if upstream.deadlines[i] > 300*time.Second || upstream.deadlines[i] < 290*time.Second {
			t.Error("generation deadline changed", upstream.deadlines[i])
		}
	}
	upstream.mu.Unlock()
	request.Content = strings.Repeat("x", learning.MaxContentBytes+1)
	if _, err = client.ExtractConcepts(context.Background(), request); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("oversized RPC accepted: %v", err)
	}
	request.Content = "Mitochondria generate ATP through cellular respiration."
	for _, unsupported := range []string{"learning-v1", "learning-v2", "learning-v3", "unknown-future-version"} {
		request.TaskVersion = unsupported
		if _, err = client.ExtractConcepts(context.Background(), request); status.Code(err) != codes.FailedPrecondition {
			t.Fatalf("unsupported task version %s accepted: %v", unsupported, err)
		}
	}
	pki.Role("commerce")
	other, err := transport.Dial(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err = pb.NewLanguageModelClient(other).ExtractConcepts(context.Background(), request); status.Code(err) != codes.PermissionDenied {
		t.Fatal("Commerce gained learning access", err)
	}
	upstream.mu.Lock()
	defer upstream.mu.Unlock()
	if len(upstream.requests) != 4 {
		t.Fatal("invalid requests reached provider", len(upstream.requests))
	}
}
