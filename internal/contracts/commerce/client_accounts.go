package commerce

import (
	"context"
	"time"

	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
)

func (client *Client) Balance(ctx context.Context, tenant string) (Balance, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.Balance(ctx, &pb.BalanceRequest{Tenant: tenant})
	var zeroBalance Balance
	if err != nil {
		return zeroBalance, DecodeError(err)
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

func (client *Client) ReserveHold(ctx context.Context, tenant string, logicalID string, tariff string) (Hold, error) {
	return client.ReserveTaskHold(ctx, tenant, logicalID, tariff, client.cfg.MaxCallNeurons)
}

// ReserveTaskHold reserves a task ceiling before receiving audio or queuing work.
func (client *Client) ReserveTaskHold(ctx context.Context, tenant, logicalID, tariff string, neurons int64) (Hold, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ReserveHold(ctx, &pb.ReserveHoldRequest{Tenant: tenant, LogicalId: logicalID, Tariff: tariff, NeuronCeiling: neurons})
	var zeroHold Hold
	if err != nil {
		return zeroHold, DecodeError(err)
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
