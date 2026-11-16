package commerce

import (
	"context"
	"net"
	"testing"
	"time"

	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type configServer struct {
	pb.UnimplementedAdmissionServer
}

func (configServer) PublicConfig(context.Context, *pb.PublicConfigRequest) (*pb.PublicConfigResponse, error) {
	return &pb.PublicConfigResponse{Config: &pb.Config{Mode: "shadow"}}, nil
}

// Services start in any order on Kubernetes; a client created before Core admission
// listens must wait for it rather than fail.
func TestNewClientWaitsForAdmission(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()

	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	server := grpc.NewServer()
	pb.RegisterAdmissionServer(server, configServer{})
	defer server.Stop()
	go func() {
		time.Sleep(300 * time.Millisecond)
		late, err := net.Listen("tcp", address)
		if err != nil {
			t.Error(err)
			return
		}
		_ = server.Serve(late)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := NewClient(ctx, conn)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if client.Mode() != "shadow" {
		t.Fatalf("mode = %q", client.Mode())
	}
}
