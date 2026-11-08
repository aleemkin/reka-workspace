package commerce

import (
	"context"
	"time"

	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
)

func (client *Client) PrepareRefund(ctx context.Context, tenant string, key string, payment string, paise int64) (Refund, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.PrepareRefund(ctx, &pb.PrepareRefundRequest{Tenant: tenant, Key: key, Payment: payment, Paise: paise})
	var zeroRefund Refund
	if err != nil {
		return zeroRefund, DecodeError(err)
	}
	return FromProtoRefund(reply.Value), nil
}

func (client *Client) GetRefund(ctx context.Context, id string) (Refund, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.GetRefund(ctx, &pb.GetRefundRequest{Id: id})
	var zeroRefund Refund
	if err != nil {
		return zeroRefund, DecodeError(err)
	}
	return FromProtoRefund(reply.Value), nil
}

func (client *Client) CompleteRefund(ctx context.Context, id string, gatewayID string, state string) (Refund, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.CompleteRefund(ctx, &pb.CompleteRefundRequest{Id: id, GatewayId: gatewayID, State: state})
	var zeroRefund Refund
	if err != nil {
		return zeroRefund, DecodeError(err)
	}
	return FromProtoRefund(reply.Value), nil
}

func (client *Client) PendingRefunds(ctx context.Context, limit int) ([]Refund, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.PendingRefunds(ctx, &pb.PendingRefundsRequest{Limit: int64(limit)})
	var zeroRefunds []Refund
	if err != nil {
		return zeroRefunds, DecodeError(err)
	}
	return FromProtoRefundList(reply.Value), nil
}

func (client *Client) ApplyGatewayRefund(ctx context.Context, gatewayID string, paymentID string, amountPaise int64, state string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ApplyGatewayRefund(ctx, &pb.ApplyGatewayRefundRequest{GatewayId: gatewayID, PaymentId: paymentID, AmountPaise: amountPaise, State: state})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}

func (client *Client) ApplyDispute(ctx context.Context, disputeID string, paymentID string, amountPaise int64, state string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ApplyDispute(ctx, &pb.ApplyDisputeRequest{DisputeId: disputeID, PaymentId: paymentID, AmountPaise: amountPaise, State: state})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
