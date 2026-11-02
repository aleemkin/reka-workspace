package rpcserver

import (
	"context"
	commerce "github.com/aleemkin/reka-commerce"

	"github.com/aleemkin/reka-commerce/internal/billing"
	"github.com/aleemkin/reka-commerce/quota"
	"github.com/aleemkin/reka-commerce/speechquota"
	api "github.com/aleemkin/reka-contracts/commerce"
	pb "github.com/aleemkin/reka-contracts/rpc/v1"
	"github.com/aleemkin/reka-platform/transport"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"time"
)

type Server struct {
	Payments *billing.Service
	pb.UnimplementedCommerceServer
	Engine  *commerce.Engine
	Ledger  *quota.Ledger
	Speech  *speechquota.Budget
	Project string
	Models  map[string]bool
}

func (s *Server) Balance(ctx context.Context, r *pb.BalanceRequest) (*pb.BalanceResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.Balance(ctx, r.GetTenant())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.BalanceResponse{Value: api.ToProtoBalance(v0)}, nil
}
func (s *Server) Suspend(ctx context.Context, r *pb.SuspendRequest) (*pb.SuspendResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := s.Engine.Suspend(ctx, r.GetTenant(), r.GetSuspended(), r.GetReason())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.SuspendResponse{}, nil
}
func (s *Server) SetRecoveryGate(ctx context.Context, r *pb.SetRecoveryGateRequest) (*pb.SetRecoveryGateResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := s.Engine.SetRecoveryGate(ctx, r.GetRecoveryOk(), r.GetReconciliationOk())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.SetRecoveryGateResponse{}, nil
}
func (s *Server) PauseBilling(ctx context.Context, r *pb.PauseBillingRequest) (*pb.PauseBillingResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := s.Engine.PauseBilling(ctx)
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.PauseBillingResponse{}, nil
}
func (s *Server) AuditOperator(ctx context.Context, r *pb.AuditOperatorRequest) (*pb.AuditOperatorResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := s.Engine.AuditOperator(ctx, r.GetTenant(), r.GetAction(), r.GetReason())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.AuditOperatorResponse{}, nil
}
func (s *Server) Adjust(ctx context.Context, r *pb.AdjustRequest) (*pb.AdjustResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := s.Engine.Adjust(ctx, r.GetTenant(), r.GetIdempotencyKey(), r.GetAmountUnits(), r.GetReason())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.AdjustResponse{}, nil
}
func (s *Server) ReserveHold(ctx context.Context, r *pb.ReserveHoldRequest) (*pb.ReserveHoldResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.ReserveHold(ctx, r.GetTenant(), r.GetLogicalId(), r.GetModel(), r.GetTariff())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ReserveHoldResponse{Value: api.ToProtoHold(v0)}, nil
}
func (s *Server) ReleaseHold(ctx context.Context, r *pb.ReleaseHoldRequest) (*pb.ReleaseHoldResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	err := s.Engine.ReleaseHold(ctx, r.GetTenant(), r.GetId())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ReleaseHoldResponse{}, nil
}
func (s *Server) PublishRate(ctx context.Context, r *pb.PublishRateRequest) (*pb.PublishRateResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := s.Engine.PublishRate(ctx, api.FromProtoRateCard(r.GetR()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.PublishRateResponse{}, nil
}
func (s *Server) ResolveRate(ctx context.Context, r *pb.ResolveRateRequest) (*pb.ResolveRateResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.ResolveRate(ctx, r.GetModel())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ResolveRateResponse{Value: api.ToProtoRateCard(v0)}, nil
}
func (s *Server) GetRate(ctx context.Context, r *pb.GetRateRequest) (*pb.GetRateResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.GetRate(ctx, r.GetVersion())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.GetRateResponse{Value: api.ToProtoRateCard(v0)}, nil
}
func (s *Server) ListRates(ctx context.Context, r *pb.ListRatesRequest) (*pb.ListRatesResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.ListRates(ctx)
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ListRatesResponse{Value: api.ToProtoRateCardList(v0)}, nil
}
func (s *Server) LookupCall(ctx context.Context, r *pb.LookupCallRequest) (*pb.LookupCallResponse, error) {
	if err := authorize(ctx, "core", "operator", "llm"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.LookupCall(ctx, r.GetTenant(), r.GetLogicalId(), r.GetFingerprint())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.LookupCallResponse{Value: api.ToProtoCallPtr(v0)}, nil
}
func (s *Server) LatestCall(ctx context.Context, r *pb.LatestCallRequest) (*pb.LatestCallResponse, error) {
	if err := authorize(ctx, "core", "operator", "llm"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.LatestCall(ctx, r.GetTenant(), r.GetGroup(), r.GetFingerprint())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.LatestCallResponse{Value: api.ToProtoCallPtr(v0)}, nil
}
func (s *Server) ListUsage(ctx context.Context, r *pb.ListUsageRequest) (*pb.ListUsageResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.ListUsage(ctx, r.GetTenant(), api.FromProtoPage(r.GetP()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ListUsageResponse{Value: api.ToProtoUsageList(v0)}, nil
}
func (s *Server) Maintain(ctx context.Context, r *pb.MaintainRequest) (*pb.MaintainResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := s.Engine.Maintain(ctx, time.UnixMilli(r.GetNow()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.MaintainResponse{}, nil
}
func (s *Server) CheckInvariants(ctx context.Context, r *pb.CheckInvariantsRequest) (*pb.CheckInvariantsResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := s.Engine.CheckInvariants(ctx)
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.CheckInvariantsResponse{}, nil
}
func (s *Server) CreateCheckout(ctx context.Context, r *pb.CreateCheckoutRequest) (*pb.CreateCheckoutResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.CreateCheckout(ctx, r.GetTenant(), r.GetKey(), r.GetAmount())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.CreateCheckoutResponse{Value: api.ToProtoCheckout(v0)}, nil
}
func (s *Server) GetCheckout(ctx context.Context, r *pb.GetCheckoutRequest) (*pb.GetCheckoutResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.GetCheckout(ctx, r.GetTenant(), r.GetId())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.GetCheckoutResponse{Value: api.ToProtoCheckout(v0)}, nil
}
func (s *Server) BindVerification(ctx context.Context, r *pb.BindVerificationRequest) (*pb.BindVerificationResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := s.Engine.BindVerification(ctx, r.GetTenant(), r.GetKey(), r.GetCheckoutId(), r.GetPaymentId())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.BindVerificationResponse{}, nil
}
func (s *Server) CheckoutByOrder(ctx context.Context, r *pb.CheckoutByOrderRequest) (*pb.CheckoutByOrderResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.CheckoutByOrder(ctx, r.GetId())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.CheckoutByOrderResponse{Value: api.ToProtoCheckout(v0)}, nil
}
func (s *Server) AttachOrder(ctx context.Context, r *pb.AttachOrderRequest) (*pb.AttachOrderResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.AttachOrder(ctx, r.GetTenant(), r.GetId(), r.GetOrder())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.AttachOrderResponse{Value: api.ToProtoCheckout(v0)}, nil
}
func (s *Server) Capture(ctx context.Context, r *pb.CaptureRequest) (*pb.CaptureResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.Capture(ctx, api.FromProtoCapture(r.GetC()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.CaptureResponse{Value: api.ToProtoCheckout(v0)}, nil
}
func (s *Server) PendingCheckouts(ctx context.Context, r *pb.PendingCheckoutsRequest) (*pb.PendingCheckoutsResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.PendingCheckouts(ctx, int(r.GetLimit()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.PendingCheckoutsResponse{Value: api.ToProtoCheckoutList(v0)}, nil
}
func (s *Server) ListPayments(ctx context.Context, r *pb.ListPaymentsRequest) (*pb.ListPaymentsResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.ListPayments(ctx, r.GetTenant(), api.FromProtoPage(r.GetP()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ListPaymentsResponse{Value: api.ToProtoCheckoutList(v0)}, nil
}
func (s *Server) ListReceipts(ctx context.Context, r *pb.ListReceiptsRequest) (*pb.ListReceiptsResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.ListReceipts(ctx, r.GetTenant(), api.FromProtoPage(r.GetP()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ListReceiptsResponse{Value: api.ToProtoReceiptList(v0)}, nil
}
func (s *Server) PrepareRefund(ctx context.Context, r *pb.PrepareRefundRequest) (*pb.PrepareRefundResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.PrepareRefund(ctx, r.GetTenant(), r.GetKey(), r.GetPayment(), r.GetPaise())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.PrepareRefundResponse{Value: api.ToProtoRefund(v0)}, nil
}
func (s *Server) GetRefund(ctx context.Context, r *pb.GetRefundRequest) (*pb.GetRefundResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.GetRefund(ctx, r.GetId())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.GetRefundResponse{Value: api.ToProtoRefund(v0)}, nil
}
func (s *Server) CompleteRefund(ctx context.Context, r *pb.CompleteRefundRequest) (*pb.CompleteRefundResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.CompleteRefund(ctx, r.GetId(), r.GetGatewayId(), r.GetState())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.CompleteRefundResponse{Value: api.ToProtoRefund(v0)}, nil
}
func (s *Server) PendingRefunds(ctx context.Context, r *pb.PendingRefundsRequest) (*pb.PendingRefundsResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.PendingRefunds(ctx, int(r.GetLimit()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.PendingRefundsResponse{Value: api.ToProtoRefundList(v0)}, nil
}
func (s *Server) ApplyGatewayRefund(ctx context.Context, r *pb.ApplyGatewayRefundRequest) (*pb.ApplyGatewayRefundResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := s.Engine.ApplyGatewayRefund(ctx, r.GetGatewayId(), r.GetPaymentId(), r.GetAmountPaise(), r.GetState())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ApplyGatewayRefundResponse{}, nil
}
func (s *Server) ApplyDispute(ctx context.Context, r *pb.ApplyDisputeRequest) (*pb.ApplyDisputeResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := s.Engine.ApplyDispute(ctx, r.GetDisputeId(), r.GetPaymentId(), r.GetAmountPaise(), r.GetState())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ApplyDisputeResponse{}, nil
}
func (s *Server) IngestWebhook(ctx context.Context, r *pb.IngestWebhookRequest) (*pb.IngestWebhookResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.IngestWebhook(ctx, r.GetId(), r.GetKind(), r.GetBody())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.IngestWebhookResponse{Value: v0}, nil
}
func (s *Server) PendingWebhooks(ctx context.Context, r *pb.PendingWebhooksRequest) (*pb.PendingWebhooksResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	v0, err := s.Engine.PendingWebhooks(ctx, int(r.GetLimit()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.PendingWebhooksResponse{Value: api.ToProtoWebhookList(v0)}, nil
}
func (s *Server) ReconciliationOutstanding(ctx context.Context, r *pb.ReconciliationOutstandingRequest) (*pb.ReconciliationOutstandingResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	v0, v1, v2, err := s.Engine.ReconciliationOutstanding(ctx)
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ReconciliationOutstandingResponse{UnresolvedOrders: v0, UnknownRefunds: v1, PendingEvents: v2}, nil
}
func (s *Server) CompleteWebhook(ctx context.Context, r *pb.CompleteWebhookRequest) (*pb.CompleteWebhookResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := s.Engine.CompleteWebhook(ctx, r.GetId())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.CompleteWebhookResponse{}, nil
}
func (s *Server) PublicConfig(ctx context.Context, r *pb.PublicConfigRequest) (*pb.PublicConfigResponse, error) {
	if err := authorize(ctx, "core", "operator", "llm"); err != nil {
		return nil, err
	}
	v0, v1 := s.Engine.PublicConfig(), s.Engine.HasCheckpoints()
	v0.PaymentsEnabled = s.Payments.PaymentsEnabled()
	if v0.PaymentsEnabled {
		v0.GatewayKeyID = s.Payments.Gateway.KeyID()
	}
	return &pb.PublicConfigResponse{Config: api.ToProtoConfig(v0), Checkpoints: v1}, nil
}
func (s *Server) QuotaReserve(ctx context.Context, r *pb.QuotaReserveRequest) (*pb.QuotaReserveResponse, error) {
	if err := authorize(ctx, "llm", "operator"); err != nil {
		return nil, err
	}
	if s.Ledger == nil || r.Project != s.Project || !s.Models[r.GetRequest().GetIdentity().GetModel()] || r.Attempt < 0 || r.GetRequest().GetExactInputTokens() < 0 || r.GetRequest().GetExactInputTokens() > 1048576 || len(r.GetRequest().GetPrompt()) > 1<<20 || len(r.GetRequest().GetSystemInstruction()) > 1<<20 || len(r.GetRequest().GetJsonSchema()) > 1<<20 {
		return nil, status.Error(codes.InvalidArgument, "invalid quota reservation")
	}
	v0, err := s.Ledger.Reserve(ctx, r.GetId(), r.GetProject(), api.FromProtoGenerateRequest(r.GetRequest()), int(r.GetAttempt()), time.Now())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.QuotaReserveResponse{Wait: int64(v0)}, nil
}
func (s *Server) QuotaSettle(ctx context.Context, r *pb.QuotaSettleRequest) (*pb.QuotaSettleResponse, error) {
	if err := authorize(ctx, "llm", "operator"); err != nil {
		return nil, err
	}
	err := s.Ledger.Settle(ctx, r.GetId(), r.GetOutcome(), api.FromProtoGenerateResponsePtr(r.GetResponse()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.QuotaSettleResponse{}, nil
}
func (s *Server) QuotaCooldown(ctx context.Context, r *pb.QuotaCooldownRequest) (*pb.QuotaCooldownResponse, error) {
	if err := authorize(ctx, "llm", "operator"); err != nil {
		return nil, err
	}
	if r.Project != s.Project || !s.Models[r.Model] || time.UnixMilli(r.Until).After(time.Now().Add(24*time.Hour)) {
		return nil, status.Error(codes.InvalidArgument, "invalid cooldown")
	}
	err := s.Ledger.Cooldown(ctx, r.GetProject(), r.GetModel(), time.UnixMilli(r.GetUntil()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.QuotaCooldownResponse{}, nil
}
func (s *Server) QuotaForgetWaiter(ctx context.Context, r *pb.QuotaForgetWaiterRequest) (*pb.QuotaForgetWaiterResponse, error) {
	if err := authorize(ctx, "llm", "operator"); err != nil {
		return nil, err
	}
	if r.Project != s.Project {
		return nil, status.Error(codes.InvalidArgument, "invalid project")
	}
	s.Ledger.ForgetWaiter(ctx, r.GetProject(), api.FromProtoGenerateRequest(r.GetRequest()))
	var err error
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.QuotaForgetWaiterResponse{}, nil
}
func (s *Server) SpeechReserve(ctx context.Context, r *pb.SpeechReserveRequest) (*pb.SpeechReserveResponse, error) {
	if err := authorize(ctx, "whisper", "operator"); err != nil {
		return nil, err
	}
	if s.Speech == nil || r.Account != s.Speech.Account() {
		return nil, status.Error(codes.InvalidArgument, "invalid account")
	}
	err := s.Speech.Reserve(ctx, r.GetId(), r.GetTenant(), r.GetOperation(), r.GetAudioMs())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.SpeechReserveResponse{}, nil
}
func (s *Server) SpeechSettle(ctx context.Context, r *pb.SpeechSettleRequest) (*pb.SpeechSettleResponse, error) {
	if err := authorize(ctx, "whisper", "operator"); err != nil {
		return nil, err
	}
	err := s.Speech.Settle(ctx, r.GetId(), r.GetOutcome())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.SpeechSettleResponse{}, nil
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
