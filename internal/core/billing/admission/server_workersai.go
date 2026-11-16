package admission

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	"github.com/aleemkin/reka/internal/core/billing/workersai"
)

func (server *Server) WorkersAIReserve(ctx context.Context, request *pb.WorkersAIReserveRequest) (*pb.WorkersAIReserveResponse, error) {
	if err := authorize(ctx, "inference", "operator"); err != nil {
		return nil, err
	}
	if len(request.GetExcludeAccounts()) > 64 || request.GetCallAttempt() < 0 {
		return nil, status.Error(codes.InvalidArgument, "invalid Workers AI reservation")
	}
	identity := api.FromProtoIdentity(request.GetIdentity())
	account, err := server.WorkersAI.Reserve(ctx, workersai.Reservation{
		ID: request.GetId(), Task: request.GetTask(), Model: request.GetModel(), EstimatedNeurons: request.GetEstimatedNeurons(), Exclude: request.GetExcludeAccounts(),
		Identity: api.Invocation{
			TenantID: identity.TenantID, LogicalCallID: identity.LogicalCallID, Fingerprint: request.GetFingerprint(), OperationID: identity.OperationID,
			JobID: identity.JobID, ClaimToken: identity.ClaimToken, TariffVersion: identity.TariffVersion, HoldID: identity.HoldID, Pool: identity.Pool,
			CallGroup: request.GetCallGroup(), CallAttempt: request.GetCallAttempt(),
		},
	})
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.WorkersAIReserveResponse{Account: account}, nil
}

func (server *Server) WorkersAISettle(ctx context.Context, request *pb.WorkersAISettleRequest) (*pb.WorkersAISettleResponse, error) {
	if err := authorize(ctx, "inference", "operator"); err != nil {
		return nil, err
	}
	if err := server.WorkersAI.Settle(ctx, request.GetId(), request.GetOutcome(), api.FromProtoUsageReport(request.GetUsage())); err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.WorkersAISettleResponse{}, nil
}

func (server *Server) WorkersAIReportFailure(ctx context.Context, request *pb.WorkersAIReportFailureRequest) (*pb.WorkersAIReportFailureResponse, error) {
	if err := authorize(ctx, "inference", "operator"); err != nil {
		return nil, err
	}
	if err := server.WorkersAI.ReportFailure(ctx, request.GetAccount(), request.GetReason(), time.UnixMilli(request.GetUntil())); err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.WorkersAIReportFailureResponse{}, nil
}
