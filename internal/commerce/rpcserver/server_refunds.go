package rpcserver

import (
	"context"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
)

func (server *Server) PrepareRefund(ctx context.Context, request *pb.PrepareRefundRequest) (*pb.PrepareRefundResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	refund, err := server.Engine.PrepareRefund(ctx, request.GetTenant(), request.GetKey(), request.GetPayment(), request.GetPaise())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.PrepareRefundResponse{Value: api.ToProtoRefund(refund)}, nil
}

func (server *Server) GetRefund(ctx context.Context, request *pb.GetRefundRequest) (*pb.GetRefundResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	refund, err := server.Engine.GetRefund(ctx, request.GetId())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.GetRefundResponse{Value: api.ToProtoRefund(refund)}, nil
}

func (server *Server) CompleteRefund(ctx context.Context, request *pb.CompleteRefundRequest) (*pb.CompleteRefundResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	refund, err := server.Engine.CompleteRefund(ctx, request.GetId(), request.GetGatewayId(), request.GetState())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.CompleteRefundResponse{Value: api.ToProtoRefund(refund)}, nil
}

func (server *Server) PendingRefunds(ctx context.Context, request *pb.PendingRefundsRequest) (*pb.PendingRefundsResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	refunds, err := server.Engine.PendingRefunds(ctx, int(request.GetLimit()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.PendingRefundsResponse{Value: api.ToProtoRefundList(refunds)}, nil
}

func (server *Server) ApplyGatewayRefund(ctx context.Context, request *pb.ApplyGatewayRefundRequest) (*pb.ApplyGatewayRefundResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := server.Engine.ApplyGatewayRefund(ctx, request.GetGatewayId(), request.GetPaymentId(), request.GetAmountPaise(), request.GetState())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ApplyGatewayRefundResponse{}, nil
}

func (server *Server) ApplyDispute(ctx context.Context, request *pb.ApplyDisputeRequest) (*pb.ApplyDisputeResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := server.Engine.ApplyDispute(ctx, request.GetDisputeId(), request.GetPaymentId(), request.GetAmountPaise(), request.GetState())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ApplyDisputeResponse{}, nil
}
