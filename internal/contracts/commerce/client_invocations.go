package commerce

import (
	"context"
	"time"

	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
)

func (client *Client) LookupCall(ctx context.Context, tenant string, logicalID string, fingerprint string) (*Call, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.LookupCall(ctx, &pb.LookupCallRequest{Tenant: tenant, LogicalId: logicalID, Fingerprint: fingerprint})
	var zeroCheckpoint *Call
	if err != nil {
		return zeroCheckpoint, DecodeError(err)
	}
	return FromProtoCallPtr(reply.Value), nil
}

func (client *Client) LatestCall(ctx context.Context, tenant string, group string, fingerprint string) (*Call, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.LatestCall(ctx, &pb.LatestCallRequest{Tenant: tenant, Group: group, Fingerprint: fingerprint})
	var zeroCheckpoint *Call
	if err != nil {
		return zeroCheckpoint, DecodeError(err)
	}
	return FromProtoCallPtr(reply.Value), nil
}

func (client *Client) ListUsage(ctx context.Context, tenant string, page Page) ([]Usage, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ListUsage(ctx, &pb.ListUsageRequest{Tenant: tenant, P: ToProtoPage(page)})
	var zeroUsage []Usage
	if err != nil {
		return zeroUsage, DecodeError(err)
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
