package rpcserver

import (
	"context"
	"time"

	api "github.com/aleemkin/reka-contracts/commerce"
	pb "github.com/aleemkin/reka-contracts/rpc/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (server *Server) QuotaReserve(ctx context.Context, request *pb.QuotaReserveRequest) (*pb.QuotaReserveResponse, error) {
	if err := authorize(ctx, "llm", "operator"); err != nil {
		return nil, err
	}
	if server.Ledger == nil || !server.permitsProject(request.Project) || !server.Models[request.GetRequest().GetIdentity().GetModel()] || request.Attempt < 0 || request.GetRequest().GetExactInputTokens() < 0 || request.GetRequest().GetExactInputTokens() > 1048576 || len(request.GetRequest().GetPrompt()) > 1<<20 || len(request.GetRequest().GetSystemInstruction()) > 1<<20 || len(request.GetRequest().GetJsonSchema()) > 1<<20 {
		return nil, status.Error(codes.InvalidArgument, "invalid quota reservation")
	}
	waitDuration, err := server.Ledger.Reserve(ctx, request.GetId(), request.GetProject(), api.FromProtoGenerateRequest(request.GetRequest()), int(request.GetAttempt()), time.Now())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.QuotaReserveResponse{Wait: int64(waitDuration)}, nil
}

func (server *Server) QuotaSettle(ctx context.Context, request *pb.QuotaSettleRequest) (*pb.QuotaSettleResponse, error) {
	if err := authorize(ctx, "llm", "operator"); err != nil {
		return nil, err
	}
	err := server.Ledger.Settle(ctx, request.GetId(), request.GetOutcome(), api.FromProtoGenerateResponsePtr(request.GetResponse()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.QuotaSettleResponse{}, nil
}

func (server *Server) QuotaCooldown(ctx context.Context, request *pb.QuotaCooldownRequest) (*pb.QuotaCooldownResponse, error) {
	if err := authorize(ctx, "llm", "operator"); err != nil {
		return nil, err
	}
	if !server.permitsProject(request.Project) || !server.Models[request.Model] || time.UnixMilli(request.Until).After(time.Now().Add(24*time.Hour)) {
		return nil, status.Error(codes.InvalidArgument, "invalid cooldown")
	}
	err := server.Ledger.Cooldown(ctx, request.GetProject(), request.GetModel(), time.UnixMilli(request.GetUntil()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.QuotaCooldownResponse{}, nil
}

func (server *Server) QuotaForgetWaiter(ctx context.Context, request *pb.QuotaForgetWaiterRequest) (*pb.QuotaForgetWaiterResponse, error) {
	if err := authorize(ctx, "llm", "operator"); err != nil {
		return nil, err
	}
	if !server.permitsProject(request.Project) {
		return nil, status.Error(codes.InvalidArgument, "invalid project")
	}
	server.Ledger.ForgetWaiter(ctx, request.GetProject(), api.FromProtoGenerateRequest(request.GetRequest()))
	var err error
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.QuotaForgetWaiterResponse{}, nil
}

func (server *Server) SpeechReserve(ctx context.Context, request *pb.SpeechReserveRequest) (*pb.SpeechReserveResponse, error) {
	if err := authorize(ctx, "whisper", "operator"); err != nil {
		return nil, err
	}
	if server.Speech == nil || request.Account != server.Speech.Account() {
		return nil, status.Error(codes.InvalidArgument, "invalid account")
	}
	err := server.Speech.Reserve(ctx, request.GetId(), request.GetTenant(), request.GetOperation(), request.GetAudioMs())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.SpeechReserveResponse{}, nil
}

func (server *Server) SpeechSettle(ctx context.Context, request *pb.SpeechSettleRequest) (*pb.SpeechSettleResponse, error) {
	if err := authorize(ctx, "whisper", "operator"); err != nil {
		return nil, err
	}
	err := server.Speech.Settle(ctx, request.GetId(), request.GetOutcome())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.SpeechSettleResponse{}, nil
}
