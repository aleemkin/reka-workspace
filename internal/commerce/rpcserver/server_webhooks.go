package rpcserver

import (
	"context"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
)

func (server *Server) IngestWebhook(ctx context.Context, request *pb.IngestWebhookRequest) (*pb.IngestWebhookResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	inserted, err := server.Engine.IngestWebhook(ctx, request.GetId(), request.GetKind(), request.GetBody())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.IngestWebhookResponse{Value: inserted}, nil
}

func (server *Server) PendingWebhooks(ctx context.Context, request *pb.PendingWebhooksRequest) (*pb.PendingWebhooksResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	webhooks, err := server.Engine.PendingWebhooks(ctx, int(request.GetLimit()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.PendingWebhooksResponse{Value: api.ToProtoWebhookList(webhooks)}, nil
}

func (server *Server) ReconciliationOutstanding(ctx context.Context, request *pb.ReconciliationOutstandingRequest) (*pb.ReconciliationOutstandingResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	v0, v1, v2, err := server.Engine.ReconciliationOutstanding(ctx)
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ReconciliationOutstandingResponse{UnresolvedOrders: v0, UnknownRefunds: v1, PendingEvents: v2}, nil
}

func (server *Server) CompleteWebhook(ctx context.Context, request *pb.CompleteWebhookRequest) (*pb.CompleteWebhookResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := server.Engine.CompleteWebhook(ctx, request.GetId())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.CompleteWebhookResponse{}, nil
}
