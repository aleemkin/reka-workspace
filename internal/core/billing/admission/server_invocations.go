package admission

import (
	"context"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
)

func (server *Server) LookupCall(ctx context.Context, request *pb.LookupCallRequest) (*pb.LookupCallResponse, error) {
	if err := authorize(ctx, "core", "operator", "inference"); err != nil {
		return nil, err
	}
	checkpoint, err := server.Engine.LookupCall(ctx, request.GetTenant(), request.GetLogicalId(), request.GetFingerprint())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.LookupCallResponse{Value: api.ToProtoCallPtr(checkpoint)}, nil
}

func (server *Server) LatestCall(ctx context.Context, request *pb.LatestCallRequest) (*pb.LatestCallResponse, error) {
	if err := authorize(ctx, "core", "operator", "inference"); err != nil {
		return nil, err
	}
	checkpoint, err := server.Engine.LatestCall(ctx, request.GetTenant(), request.GetGroup(), request.GetFingerprint())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.LatestCallResponse{Value: api.ToProtoCallPtr(checkpoint)}, nil
}
