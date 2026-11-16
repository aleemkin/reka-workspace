package admission

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	commerce "github.com/aleemkin/reka/internal/core/billing/accounting"
	"github.com/aleemkin/reka/internal/core/billing/workersai"
	"github.com/aleemkin/reka/internal/platform/transport"
)

type Server struct {
	pb.UnimplementedAdmissionServer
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
	return &pb.PublicConfigResponse{Config: api.ToProtoConfig(v0), Checkpoints: v1}, nil
}
