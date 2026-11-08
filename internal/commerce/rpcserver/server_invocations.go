package rpcserver

import (
	"context"
	"time"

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

func (server *Server) ListUsage(ctx context.Context, request *pb.ListUsageRequest) (*pb.ListUsageResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	usage, err := server.Engine.ListUsage(ctx, request.GetTenant(), api.FromProtoPage(request.GetP()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ListUsageResponse{Value: api.ToProtoUsageList(usage)}, nil
}

func (server *Server) Maintain(ctx context.Context, request *pb.MaintainRequest) (*pb.MaintainResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := server.Engine.Maintain(ctx, time.UnixMilli(request.GetNow()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.MaintainResponse{}, nil
}

func (server *Server) CheckInvariants(ctx context.Context, request *pb.CheckInvariantsRequest) (*pb.CheckInvariantsResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := server.Engine.CheckInvariants(ctx)
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.CheckInvariantsResponse{}, nil
}
