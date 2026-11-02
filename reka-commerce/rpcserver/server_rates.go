package rpcserver

import (
	"context"

	api "github.com/aleemkin/reka-contracts/commerce"
	pb "github.com/aleemkin/reka-contracts/rpc/v1"
)

func (server *Server) PublishRate(ctx context.Context, request *pb.PublishRateRequest) (*pb.PublishRateResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := server.Engine.PublishRate(ctx, api.FromProtoRateCard(request.GetR()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.PublishRateResponse{}, nil
}

func (server *Server) ResolveRate(ctx context.Context, request *pb.ResolveRateRequest) (*pb.ResolveRateResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	rate, err := server.Engine.ResolveRate(ctx, request.GetModel())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ResolveRateResponse{Value: api.ToProtoRateCard(rate)}, nil
}

func (server *Server) GetRate(ctx context.Context, request *pb.GetRateRequest) (*pb.GetRateResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	rate, err := server.Engine.GetRate(ctx, request.GetVersion())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.GetRateResponse{Value: api.ToProtoRateCard(rate)}, nil
}

func (server *Server) ListRates(ctx context.Context, request *pb.ListRatesRequest) (*pb.ListRatesResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	rates, err := server.Engine.ListRates(ctx)
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ListRatesResponse{Value: api.ToProtoRateCardList(rates)}, nil
}
