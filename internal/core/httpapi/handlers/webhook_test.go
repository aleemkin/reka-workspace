package handlers_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	"github.com/aleemkin/reka/internal/core/httpapi/handlers"
	"github.com/aleemkin/reka/internal/core/service/billing"
	"github.com/aleemkin/reka/internal/platform/transport"
	"github.com/aleemkin/reka/internal/platform/transport/testkit"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type webhookReceiver struct {
	pb.UnimplementedCommerceServer
	calls atomic.Int64
}

func (s *webhookReceiver) PublicConfig(context.Context, *pb.PublicConfigRequest) (*pb.PublicConfigResponse, error) {
	return &pb.PublicConfigResponse{Config: &pb.Config{Mode: "off"}}, nil
}
func (s *webhookReceiver) ReceiveWebhook(_ context.Context, r *pb.ReceiveWebhookRequest) (*pb.ReceiveWebhookResponse, error) {
	s.calls.Add(1)
	mac := hmac.New(sha256.New, []byte("test-webhook-secret"))
	mac.Write(r.Body)
	if r.Id != "event-exact" || !hmac.Equal([]byte(r.Signature), []byte(hex.EncodeToString(mac.Sum(nil)))) {
		return nil, status.Error(codes.InvalidArgument, "signature changed")
	}
	return &pb.ReceiveWebhookResponse{}, nil
}
func TestWebhookPreservesSignedBytesAcrossHTTPAndRPC(t *testing.T) {
	pki := testkit.New(t)
	pki.Role("commerce")
	server, _, err := transport.NewServer("core")
	if err != nil {
		t.Fatal(err)
	}
	receiver := &webhookReceiver{}
	pb.RegisterCommerceServer(server, receiver)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(listener)
	defer server.Stop()
	defer listener.Close()
	pki.Role("core")
	conn, err := transport.Dial(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client, err := api.NewClient(context.Background(), conn)
	if err != nil {
		t.Fatal(err)
	}
	handler := handlers.RazorpayWebhook(&billing.Service{Engine: client})
	// The malformed payload proves Core does not require JSON parsing before forwarding.
	for _, body := range [][]byte{[]byte("{\n  \"event\" : \"payment.captured\", \"unicode\" : \"\\u0041\"\n}\n"), {0xff, '{', 'x', '\n'}} {
		mac := hmac.New(sha256.New, []byte("test-webhook-secret"))
		mac.Write(body)
		req := httptest.NewRequest("POST", "/webhooks/razorpay", bytes.NewReader(body))
		req.Header.Set("X-Razorpay-Event-Id", "event-exact")
		req.Header.Set("X-Razorpay-Signature", hex.EncodeToString(mac.Sum(nil)))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != 204 {
			t.Fatalf("signed bytes changed: HTTP %d", response.Code)
		}
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("POST", "/webhooks/razorpay", bytes.NewReader(make([]byte, 513<<10))))
	if response.Code != 413 || receiver.calls.Load() != 2 {
		t.Fatal("oversized webhook reached Commerce", response.Code, receiver.calls.Load())
	}
}
