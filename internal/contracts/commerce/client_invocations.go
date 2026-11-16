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
