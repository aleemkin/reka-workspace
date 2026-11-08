package commerce

import (
	"context"
	"time"

	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
)

func (client *Client) CreateCheckout(ctx context.Context, tenant string, key string, amount int64) (Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.CreateCheckout(ctx, &pb.CreateCheckoutRequest{Tenant: tenant, Key: key, Amount: amount})
	var zeroCheckout Checkout
	if err != nil {
		return zeroCheckout, DecodeError(err)
	}
	return FromProtoCheckout(reply.Value), nil
}

func (client *Client) GetCheckout(ctx context.Context, tenant string, id string) (Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.GetCheckout(ctx, &pb.GetCheckoutRequest{Tenant: tenant, Id: id})
	var zeroCheckout Checkout
	if err != nil {
		return zeroCheckout, DecodeError(err)
	}
	return FromProtoCheckout(reply.Value), nil
}

func (client *Client) BindVerification(ctx context.Context, tenant string, key string, checkoutID string, paymentID string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.BindVerification(ctx, &pb.BindVerificationRequest{Tenant: tenant, Key: key, CheckoutId: checkoutID, PaymentId: paymentID})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}

func (client *Client) CheckoutByOrder(ctx context.Context, id string) (Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.CheckoutByOrder(ctx, &pb.CheckoutByOrderRequest{Id: id})
	var zeroCheckout Checkout
	if err != nil {
		return zeroCheckout, DecodeError(err)
	}
	return FromProtoCheckout(reply.Value), nil
}

func (client *Client) AttachOrder(ctx context.Context, tenant string, id string, order string) (Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.AttachOrder(ctx, &pb.AttachOrderRequest{Tenant: tenant, Id: id, Order: order})
	var zeroCheckout Checkout
	if err != nil {
		return zeroCheckout, DecodeError(err)
	}
	return FromProtoCheckout(reply.Value), nil
}

func (client *Client) Capture(ctx context.Context, capture Capture) (Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.Capture(ctx, &pb.CaptureRequest{C: ToProtoCapture(capture)})
	var v0 Checkout
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoCheckout(reply.Value), nil
}

func (client *Client) PendingCheckouts(ctx context.Context, limit int) ([]Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.PendingCheckouts(ctx, &pb.PendingCheckoutsRequest{Limit: int64(limit)})
	var zeroCheckouts []Checkout
	if err != nil {
		return zeroCheckouts, DecodeError(err)
	}
	return FromProtoCheckoutList(reply.Value), nil
}

func (client *Client) ListPayments(ctx context.Context, tenant string, page Page) ([]Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ListPayments(ctx, &pb.ListPaymentsRequest{Tenant: tenant, P: ToProtoPage(page)})
	var zeroPayments []Checkout
	if err != nil {
		return zeroPayments, DecodeError(err)
	}
	return FromProtoCheckoutList(reply.Value), nil
}

func (client *Client) ListReceipts(ctx context.Context, tenant string, page Page) ([]Receipt, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ListReceipts(ctx, &pb.ListReceiptsRequest{Tenant: tenant, P: ToProtoPage(page)})
	var zeroReceipts []Receipt
	if err != nil {
		return zeroReceipts, DecodeError(err)
	}
	return FromProtoReceiptList(reply.Value), nil
}

func (client *Client) Checkout(ctx context.Context, tenant string, key string, amount int64) (Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.Checkout(ctx, &pb.CheckoutRequest{Tenant: tenant, Key: key, Amount: amount})
	var zeroCheckout Checkout
	if err != nil {
		return zeroCheckout, DecodeError(err)
	}
	return FromProtoCheckout(reply.Value), nil
}

func (client *Client) VerifyCheckout(ctx context.Context, tenant string, key string, checkoutID string, paymentID string, signature string) (Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.VerifyCheckout(ctx, &pb.VerifyCheckoutRequest{Tenant: tenant, Key: key, CheckoutId: checkoutID, PaymentId: paymentID, Signature: signature})
	var zeroCheckout Checkout
	if err != nil {
		return zeroCheckout, DecodeError(err)
	}
	return FromProtoCheckout(reply.Value), nil
}

func (client *Client) PaymentsEnabled(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.PaymentsEnabled(ctx, &pb.PaymentsEnabledRequest{})
	var zeroEnabled bool
	if err != nil {
		return zeroEnabled, DecodeError(err)
	}
	return reply.Enabled, nil
}
