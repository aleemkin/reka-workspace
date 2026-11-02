package commerce

import (
	"context"
	"time"

	"github.com/aleemkin/reka-contracts/invocation"
	pb "github.com/aleemkin/reka-contracts/rpc/v1"
)

func (client *Client) QuotaReserve(ctx context.Context, id string, project string, request invocation.GenerateRequest, attempt int) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.QuotaReserve(ctx, &pb.QuotaReserveRequest{Id: id, Project: project, Request: ToProtoGenerateRequest(request), Attempt: int64(attempt)})
	var zeroWaitDuration time.Duration
	if err != nil {
		return zeroWaitDuration, DecodeError(err)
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
