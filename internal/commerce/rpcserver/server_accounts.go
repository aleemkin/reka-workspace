package rpcserver

import (
	"context"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
)

func (server *Server) Balance(ctx context.Context, request *pb.BalanceRequest) (*pb.BalanceResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	balance, err := server.Engine.Balance(ctx, request.GetTenant())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.BalanceResponse{Value: api.ToProtoBalance(balance)}, nil
}

func (server *Server) Suspend(ctx context.Context, request *pb.SuspendRequest) (*pb.SuspendResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := server.Engine.Suspend(ctx, request.GetTenant(), request.GetSuspended(), request.GetReason())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.SuspendResponse{}, nil
}

func (server *Server) SetRecoveryGate(ctx context.Context, request *pb.SetRecoveryGateRequest) (*pb.SetRecoveryGateResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := server.Engine.SetRecoveryGate(ctx, request.GetRecoveryOk(), request.GetReconciliationOk())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.SetRecoveryGateResponse{}, nil
}

func (server *Server) PauseBilling(ctx context.Context, request *pb.PauseBillingRequest) (*pb.PauseBillingResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := server.Engine.PauseBilling(ctx)
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.PauseBillingResponse{}, nil
}

func (server *Server) AuditOperator(ctx context.Context, request *pb.AuditOperatorRequest) (*pb.AuditOperatorResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := server.Engine.AuditOperator(ctx, request.GetTenant(), request.GetAction(), request.GetReason())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.AuditOperatorResponse{}, nil
}

func (server *Server) Adjust(ctx context.Context, request *pb.AdjustRequest) (*pb.AdjustResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := server.Engine.Adjust(ctx, request.GetTenant(), request.GetIdempotencyKey(), request.GetAmountUnits(), request.GetReason())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.AdjustResponse{}, nil
}

func (server *Server) ReserveHold(ctx context.Context, request *pb.ReserveHoldRequest) (*pb.ReserveHoldResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	hold, err := server.Engine.ReserveTaskHold(ctx, request.GetTenant(), request.GetLogicalId(), request.GetTariff(), request.GetNeuronCeiling())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ReserveHoldResponse{Value: api.ToProtoHold(hold)}, nil
}

func (server *Server) ReleaseHold(ctx context.Context, request *pb.ReleaseHoldRequest) (*pb.ReleaseHoldResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	err := server.Engine.ReleaseHold(ctx, request.GetTenant(), request.GetId())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ReleaseHoldResponse{}, nil
}
