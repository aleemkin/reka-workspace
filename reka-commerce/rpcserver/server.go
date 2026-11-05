package rpcserver

import (
	"context"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-commerce/internal/billing"
	"github.com/aleemkin/reka-commerce/quota"
	"github.com/aleemkin/reka-commerce/speechquota"
	api "github.com/aleemkin/reka-contracts/commerce"
	pb "github.com/aleemkin/reka-contracts/rpc/v1"
	"github.com/aleemkin/reka-platform/transport"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	Payments *billing.Service
	pb.UnimplementedCommerceServer
	Engine   *commerce.Engine
	Ledger   *quota.Ledger
	Speech   *speechquota.Budget
	Project  string
	Projects map[string]bool
	Models   map[string]bool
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
	if err := authorize(ctx, "core", "operator", "llm"); err != nil {
		return nil, err
	}
	v0, v1 := server.Engine.PublicConfig(), server.Engine.HasCheckpoints()
	v0.PaymentsEnabled = server.Payments.PaymentsEnabled()
	if v0.PaymentsEnabled {
		v0.GatewayKeyID = server.Payments.Gateway.KeyID()
	}
	return &pb.PublicConfigResponse{Config: api.ToProtoConfig(v0), Checkpoints: v1}, nil
}

func (server *Server) permitsProject(project string) bool {
	if len(server.Projects) > 0 {
		return server.Projects[project]
	}
	return project != "" && project == server.Project
}
