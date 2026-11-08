package rpcserver

import (
	"context"

	commerce "github.com/aleemkin/reka/internal/commerce/accounting"
	"github.com/aleemkin/reka/internal/commerce/billing"
	"github.com/aleemkin/reka/internal/commerce/workersai"
	api "github.com/aleemkin/reka/internal/contracts/commerce"
	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	"github.com/aleemkin/reka/internal/platform/transport"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	pb.UnimplementedCommerceServer
	Payments  *billing.Service
	Engine    *commerce.Engine
	WorkersAI *workersai.Ledger
}

func authorize(ctx context.Context, roles ...string) error {
	role := transport.Role(ctx)
	for _, allowed := range roles {
		if role == allowed {
			return nil
		}
	}
	return status.Error(codes.PermissionDenied, "service identity denied")
}

func (server *Server) PublicConfig(ctx context.Context, request *pb.PublicConfigRequest) (*pb.PublicConfigResponse, error) {
	if err := authorize(ctx, "core", "operator", "inference"); err != nil {
		return nil, err
	}
	v0, v1 := server.Engine.PublicConfig(), server.Engine.HasCheckpoints()
	v0.PaymentsEnabled = server.Payments.PaymentsEnabled()
	if v0.PaymentsEnabled {
		v0.GatewayKeyID = server.Payments.Gateway.KeyID()
	}
	return &pb.PublicConfigResponse{Config: api.ToProtoConfig(v0), Checkpoints: v1}, nil
}
