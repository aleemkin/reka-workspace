package rpcserver

import (
	"context"
	api "github.com/aleemkin/reka-contracts/commerce"
	pb "github.com/aleemkin/reka-contracts/rpc/v1"
)

func (s *Server) Checkout(ctx context.Context, r *pb.CheckoutRequest) (*pb.CheckoutResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	if s.Payments == nil {
		return nil, api.EncodeError(api.ErrPaymentsUnavailable)
	}
	v, err := s.Payments.Checkout(ctx, r.Tenant, r.Key, r.Amount)
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.CheckoutResponse{Value: api.ToProtoCheckout(v)}, nil
}
func (s *Server) VerifyCheckout(ctx context.Context, r *pb.VerifyCheckoutRequest) (*pb.VerifyCheckoutResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	if s.Payments == nil {
		return nil, api.EncodeError(api.ErrPaymentsUnavailable)
	}
	v, err := s.Payments.VerifyIdempotent(ctx, r.Tenant, r.Key, r.CheckoutId, r.PaymentId, r.Signature)
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.VerifyCheckoutResponse{Value: api.ToProtoCheckout(v)}, nil
}
func (s *Server) ReceiveWebhook(ctx context.Context, r *pb.ReceiveWebhookRequest) (*pb.ReceiveWebhookResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	if s.Payments == nil {
		return nil, api.EncodeError(api.ErrPaymentsUnavailable)
	}
	if len(r.Body) > 1<<20 {
		return nil, api.EncodeError(api.ErrInvalidRequest)
	}
	if err := s.Payments.Webhook(ctx, r.Id, r.Body, r.Signature); err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ReceiveWebhookResponse{}, nil
}
func (s *Server) PaymentsEnabled(ctx context.Context, r *pb.PaymentsEnabledRequest) (*pb.PaymentsEnabledResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	return &pb.PaymentsEnabledResponse{Enabled: s.Payments != nil && s.Payments.PaymentsEnabled()}, nil
}
