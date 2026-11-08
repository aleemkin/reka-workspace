package rpcserver

import (
	"context"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
)

func (server *Server) CreateCheckout(ctx context.Context, request *pb.CreateCheckoutRequest) (*pb.CreateCheckoutResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	checkout, err := server.Engine.CreateCheckout(ctx, request.GetTenant(), request.GetKey(), request.GetAmount())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.CreateCheckoutResponse{Value: api.ToProtoCheckout(checkout)}, nil
}

func (server *Server) GetCheckout(ctx context.Context, request *pb.GetCheckoutRequest) (*pb.GetCheckoutResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	checkout, err := server.Engine.GetCheckout(ctx, request.GetTenant(), request.GetId())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.GetCheckoutResponse{Value: api.ToProtoCheckout(checkout)}, nil
}

func (server *Server) BindVerification(ctx context.Context, request *pb.BindVerificationRequest) (*pb.BindVerificationResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	err := server.Engine.BindVerification(ctx, request.GetTenant(), request.GetKey(), request.GetCheckoutId(), request.GetPaymentId())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.BindVerificationResponse{}, nil
}

func (server *Server) CheckoutByOrder(ctx context.Context, request *pb.CheckoutByOrderRequest) (*pb.CheckoutByOrderResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	checkout, err := server.Engine.CheckoutByOrder(ctx, request.GetId())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.CheckoutByOrderResponse{Value: api.ToProtoCheckout(checkout)}, nil
}

func (server *Server) AttachOrder(ctx context.Context, request *pb.AttachOrderRequest) (*pb.AttachOrderResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	checkout, err := server.Engine.AttachOrder(ctx, request.GetTenant(), request.GetId(), request.GetOrder())
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.AttachOrderResponse{Value: api.ToProtoCheckout(checkout)}, nil
}

func (server *Server) Capture(ctx context.Context, request *pb.CaptureRequest) (*pb.CaptureResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	checkout, err := server.Engine.Capture(ctx, api.FromProtoCapture(request.GetC()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.CaptureResponse{Value: api.ToProtoCheckout(checkout)}, nil
}

func (server *Server) PendingCheckouts(ctx context.Context, request *pb.PendingCheckoutsRequest) (*pb.PendingCheckoutsResponse, error) {
	if err := authorize(ctx, "operator"); err != nil {
		return nil, err
	}
	checkouts, err := server.Engine.PendingCheckouts(ctx, int(request.GetLimit()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.PendingCheckoutsResponse{Value: api.ToProtoCheckoutList(checkouts)}, nil
}

func (server *Server) ListPayments(ctx context.Context, request *pb.ListPaymentsRequest) (*pb.ListPaymentsResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	payments, err := server.Engine.ListPayments(ctx, request.GetTenant(), api.FromProtoPage(request.GetP()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ListPaymentsResponse{Value: api.ToProtoCheckoutList(payments)}, nil
}

func (server *Server) ListReceipts(ctx context.Context, request *pb.ListReceiptsRequest) (*pb.ListReceiptsResponse, error) {
	if err := authorize(ctx, "core", "operator"); err != nil {
		return nil, err
	}
	receipts, err := server.Engine.ListReceipts(ctx, request.GetTenant(), api.FromProtoPage(request.GetP()))
	if err != nil {
		return nil, api.EncodeError(err)
	}
	return &pb.ListReceiptsResponse{Value: api.ToProtoReceiptList(receipts)}, nil
}
