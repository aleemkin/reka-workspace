package commerce

import (
	"context"
	"time"

	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
)

func (client *Client) IngestWebhook(ctx context.Context, id string, kind string, body []byte) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.IngestWebhook(ctx, &pb.IngestWebhookRequest{Id: id, Kind: kind, Body: body})
	var zeroInserted bool
	if err != nil {
		return zeroInserted, DecodeError(err)
	}
	return reply.Value, nil
}

func (client *Client) PendingWebhooks(ctx context.Context, limit int) ([]Webhook, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.PendingWebhooks(ctx, &pb.PendingWebhooksRequest{Limit: int64(limit)})
	var zeroWebhooks []Webhook
	if err != nil {
		return zeroWebhooks, DecodeError(err)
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
