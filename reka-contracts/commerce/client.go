package commerce

import (
	"context"
	"github.com/aleemkin/reka-contracts/invocation"
	pb "github.com/aleemkin/reka-contracts/rpc/v1"
	"google.golang.org/grpc"
	"io"
	"time"
)

type Client struct {
	rpc         pb.CommerceClient
	conn        io.Closer
	cfg         Config
	checkpoints bool
}

func NewClient(ctx context.Context, conn grpc.ClientConnInterface) (*Client, error) {
	client := &Client{rpc: pb.NewCommerceClient(conn)}
	if closer, ok := conn.(io.Closer); ok {
		client.conn = closer
	}
	cfg, cp, err := client.PublicConfig(ctx)
	if err != nil {
		return nil, err
	}
	client.cfg = cfg
	client.checkpoints = cp
	return client, nil
}
func (client *Client) Mode() string         { return client.cfg.Mode }
func (client *Client) Config() Config       { return client.cfg }
func (client *Client) HasCheckpoints() bool { return client.checkpoints }
func (client *Client) Close() error {
	if client.conn != nil {
		return client.conn.Close()
	}
	return nil
}
func (client *Client) Balance(ctx context.Context, tenant string) (Balance, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.Balance(ctx, &pb.BalanceRequest{Tenant: tenant})
	var v0 Balance
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoBalance(reply.Value), nil
}
func (client *Client) Suspend(ctx context.Context, tenant string, suspended bool, reason string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.Suspend(ctx, &pb.SuspendRequest{Tenant: tenant, Suspended: suspended, Reason: reason})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
func (client *Client) SetRecoveryGate(ctx context.Context, recoveryOK bool, reconciliationOK bool) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.SetRecoveryGate(ctx, &pb.SetRecoveryGateRequest{RecoveryOk: recoveryOK, ReconciliationOk: reconciliationOK})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
func (client *Client) PauseBilling(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.PauseBilling(ctx, &pb.PauseBillingRequest{})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
func (client *Client) AuditOperator(ctx context.Context, tenant string, action string, reason string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.AuditOperator(ctx, &pb.AuditOperatorRequest{Tenant: tenant, Action: action, Reason: reason})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
func (client *Client) Adjust(ctx context.Context, tenant string, idempotencyKey string, amountUnits int64, reason string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.Adjust(ctx, &pb.AdjustRequest{Tenant: tenant, IdempotencyKey: idempotencyKey, AmountUnits: amountUnits, Reason: reason})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
func (client *Client) ReserveHold(ctx context.Context, tenant string, logicalID string, model string, tariff string) (Hold, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ReserveHold(ctx, &pb.ReserveHoldRequest{Tenant: tenant, LogicalId: logicalID, Model: model, Tariff: tariff})
	var v0 Hold
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoHold(reply.Value), nil
}
func (client *Client) ReleaseHold(ctx context.Context, tenant string, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ReleaseHold(ctx, &pb.ReleaseHoldRequest{Tenant: tenant, Id: id})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
func (client *Client) PublishRate(ctx context.Context, r RateCard) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.PublishRate(ctx, &pb.PublishRateRequest{R: ToProtoRateCard(r)})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
func (client *Client) ResolveRate(ctx context.Context, model string) (RateCard, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ResolveRate(ctx, &pb.ResolveRateRequest{Model: model})
	var v0 RateCard
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoRateCard(reply.Value), nil
}
func (client *Client) GetRate(ctx context.Context, version string) (RateCard, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.GetRate(ctx, &pb.GetRateRequest{Version: version})
	var v0 RateCard
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoRateCard(reply.Value), nil
}
func (client *Client) ListRates(ctx context.Context) ([]RateCard, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ListRates(ctx, &pb.ListRatesRequest{})
	var v0 []RateCard
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoRateCardList(reply.Value), nil
}
func (client *Client) LookupCall(ctx context.Context, tenant string, logicalID string, fingerprint string) (*Call, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.LookupCall(ctx, &pb.LookupCallRequest{Tenant: tenant, LogicalId: logicalID, Fingerprint: fingerprint})
	var v0 *Call
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoCallPtr(reply.Value), nil
}
func (client *Client) LatestCall(ctx context.Context, tenant string, group string, fingerprint string) (*Call, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.LatestCall(ctx, &pb.LatestCallRequest{Tenant: tenant, Group: group, Fingerprint: fingerprint})
	var v0 *Call
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoCallPtr(reply.Value), nil
}
func (client *Client) ListUsage(ctx context.Context, tenant string, p Page) ([]Usage, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ListUsage(ctx, &pb.ListUsageRequest{Tenant: tenant, P: ToProtoPage(p)})
	var v0 []Usage
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoUsageList(reply.Value), nil
}
func (client *Client) Maintain(ctx context.Context, now time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.Maintain(ctx, &pb.MaintainRequest{Now: unixMillis(now)})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
func (client *Client) CheckInvariants(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.CheckInvariants(ctx, &pb.CheckInvariantsRequest{})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
func (client *Client) CreateCheckout(ctx context.Context, tenant string, key string, amount int64) (Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.CreateCheckout(ctx, &pb.CreateCheckoutRequest{Tenant: tenant, Key: key, Amount: amount})
	var v0 Checkout
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoCheckout(reply.Value), nil
}
func (client *Client) GetCheckout(ctx context.Context, tenant string, id string) (Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.GetCheckout(ctx, &pb.GetCheckoutRequest{Tenant: tenant, Id: id})
	var v0 Checkout
	if err != nil {
		return v0, DecodeError(err)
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
	var v0 Checkout
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoCheckout(reply.Value), nil
}
func (client *Client) AttachOrder(ctx context.Context, tenant string, id string, order string) (Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.AttachOrder(ctx, &pb.AttachOrderRequest{Tenant: tenant, Id: id, Order: order})
	var v0 Checkout
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoCheckout(reply.Value), nil
}
func (client *Client) Capture(ctx context.Context, c Capture) (Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.Capture(ctx, &pb.CaptureRequest{C: ToProtoCapture(c)})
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
	var v0 []Checkout
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoCheckoutList(reply.Value), nil
}
func (client *Client) ListPayments(ctx context.Context, tenant string, p Page) ([]Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ListPayments(ctx, &pb.ListPaymentsRequest{Tenant: tenant, P: ToProtoPage(p)})
	var v0 []Checkout
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoCheckoutList(reply.Value), nil
}
func (client *Client) ListReceipts(ctx context.Context, tenant string, p Page) ([]Receipt, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ListReceipts(ctx, &pb.ListReceiptsRequest{Tenant: tenant, P: ToProtoPage(p)})
	var v0 []Receipt
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoReceiptList(reply.Value), nil
}
func (client *Client) PrepareRefund(ctx context.Context, tenant string, key string, payment string, paise int64) (Refund, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.PrepareRefund(ctx, &pb.PrepareRefundRequest{Tenant: tenant, Key: key, Payment: payment, Paise: paise})
	var v0 Refund
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoRefund(reply.Value), nil
}
func (client *Client) GetRefund(ctx context.Context, id string) (Refund, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.GetRefund(ctx, &pb.GetRefundRequest{Id: id})
	var v0 Refund
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoRefund(reply.Value), nil
}
func (client *Client) CompleteRefund(ctx context.Context, id string, gatewayID string, state string) (Refund, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.CompleteRefund(ctx, &pb.CompleteRefundRequest{Id: id, GatewayId: gatewayID, State: state})
	var v0 Refund
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoRefund(reply.Value), nil
}
func (client *Client) PendingRefunds(ctx context.Context, limit int) ([]Refund, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.PendingRefunds(ctx, &pb.PendingRefundsRequest{Limit: int64(limit)})
	var v0 []Refund
	if err != nil {
		return v0, DecodeError(err)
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
func (client *Client) IngestWebhook(ctx context.Context, id string, kind string, body []byte) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.IngestWebhook(ctx, &pb.IngestWebhookRequest{Id: id, Kind: kind, Body: body})
	var v0 bool
	if err != nil {
		return v0, DecodeError(err)
	}
	return reply.Value, nil
}
func (client *Client) PendingWebhooks(ctx context.Context, limit int) ([]Webhook, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.PendingWebhooks(ctx, &pb.PendingWebhooksRequest{Limit: int64(limit)})
	var v0 []Webhook
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoWebhookList(reply.Value), nil
}
func (client *Client) ReconciliationOutstanding(ctx context.Context) (int64, int64, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ReconciliationOutstanding(ctx, &pb.ReconciliationOutstandingRequest{})
	var v0 int64
	var v1 int64
	var v2 int64
	if err != nil {
		return v0, v1, v2, DecodeError(err)
	}
	return reply.UnresolvedOrders, reply.UnknownRefunds, reply.PendingEvents, nil
}
func (client *Client) CompleteWebhook(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.CompleteWebhook(ctx, &pb.CompleteWebhookRequest{Id: id})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
func (client *Client) PublicConfig(ctx context.Context) (Config, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.PublicConfig(ctx, &pb.PublicConfigRequest{})
	var v0 Config
	var v1 bool
	if err != nil {
		return v0, v1, DecodeError(err)
	}
	return FromProtoConfig(reply.Config), reply.Checkpoints, nil
}
func (client *Client) QuotaReserve(ctx context.Context, id string, project string, request invocation.GenerateRequest, attempt int) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.QuotaReserve(ctx, &pb.QuotaReserveRequest{Id: id, Project: project, Request: ToProtoGenerateRequest(request), Attempt: int64(attempt)})
	var v0 time.Duration
	if err != nil {
		return v0, DecodeError(err)
	}
	return time.Duration(reply.Wait), nil
}
func (client *Client) QuotaSettle(ctx context.Context, id string, outcome string, response *invocation.GenerateResponse) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.QuotaSettle(ctx, &pb.QuotaSettleRequest{Id: id, Outcome: outcome, Response: ToProtoGenerateResponsePtr(response)})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
func (client *Client) QuotaCooldown(ctx context.Context, project string, model string, until time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.QuotaCooldown(ctx, &pb.QuotaCooldownRequest{Project: project, Model: model, Until: unixMillis(until)})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
func (client *Client) QuotaForgetWaiter(ctx context.Context, project string, request invocation.GenerateRequest) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.QuotaForgetWaiter(ctx, &pb.QuotaForgetWaiterRequest{Project: project, Request: ToProtoGenerateRequest(request)})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
func (client *Client) SpeechReserve(ctx context.Context, account string, id string, tenant string, operation string, audioMS int64) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.SpeechReserve(ctx, &pb.SpeechReserveRequest{Account: account, Id: id, Tenant: tenant, Operation: operation, AudioMs: audioMS})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
func (client *Client) SpeechSettle(ctx context.Context, id string, outcome string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.SpeechSettle(ctx, &pb.SpeechSettleRequest{Id: id, Outcome: outcome})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
func (client *Client) Checkout(ctx context.Context, tenant string, key string, amount int64) (Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.Checkout(ctx, &pb.CheckoutRequest{Tenant: tenant, Key: key, Amount: amount})
	var v0 Checkout
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoCheckout(reply.Value), nil
}
func (client *Client) VerifyCheckout(ctx context.Context, tenant string, key string, checkoutID string, paymentID string, signature string) (Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.VerifyCheckout(ctx, &pb.VerifyCheckoutRequest{Tenant: tenant, Key: key, CheckoutId: checkoutID, PaymentId: paymentID, Signature: signature})
	var v0 Checkout
	if err != nil {
		return v0, DecodeError(err)
	}
	return FromProtoCheckout(reply.Value), nil
}
func (client *Client) ReceiveWebhook(ctx context.Context, id string, body []byte, signature string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ReceiveWebhook(ctx, &pb.ReceiveWebhookRequest{Id: id, Body: body, Signature: signature})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}
func (client *Client) PaymentsEnabled(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.PaymentsEnabled(ctx, &pb.PaymentsEnabledRequest{})
	var v0 bool
	if err != nil {
		return v0, DecodeError(err)
	}
	return reply.Enabled, nil
}
