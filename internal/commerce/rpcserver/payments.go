package rpcserver

import (
	"context"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
)

func (server *Server) Checkout(ctx context.Context, request *pb.CheckoutRequest) (*pb.CheckoutResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	if server.Payments == nil {
		return nil, api.EncodeError(api.ErrPaymentsUnavailable)
	}
	v, err := server.Payments.Checkout(ctx, request.Tenant, request.Key, request.Amount)
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.CheckoutResponse{Value: api.ToProtoCheckout(v)}, nil
}
func (server *Server) VerifyCheckout(ctx context.Context, request *pb.VerifyCheckoutRequest) (*pb.VerifyCheckoutResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	if server.Payments == nil {
		return nil, api.EncodeError(api.ErrPaymentsUnavailable)
	}
	v, err := server.Payments.VerifyIdempotent(ctx, request.Tenant, request.Key, request.CheckoutId, request.PaymentId, request.Signature)
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.VerifyCheckoutResponse{Value: api.ToProtoCheckout(v)}, nil
}
func (server *Server) ReceiveWebhook(ctx context.Context, request *pb.ReceiveWebhookRequest) (*pb.ReceiveWebhookResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	if server.Payments == nil {
		return nil, api.EncodeError(api.ErrPaymentsUnavailable)
	}
	if len(request.Body) > 1<<20 {
		return nil, api.EncodeError(api.ErrInvalidRequest)
	}
	if err := server.Payments.Webhook(ctx, request.Id, request.Body, request.Signature); err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ReceiveWebhookResponse{}, nil
}
func (server *Server) PaymentsEnabled(ctx context.Context, request *pb.PaymentsEnabledRequest) (*pb.PaymentsEnabledResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	return &pb.PaymentsEnabledResponse{Enabled: server.Payments != nil && server.Payments.PaymentsEnabled()}, nil
}
