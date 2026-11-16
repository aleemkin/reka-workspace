package commerce

import (
	"context"
	"io"
	"time"

	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	"google.golang.org/grpc"
)

type Client struct {
	rpc         pb.AdmissionClient
	conn        io.Closer
	cfg         Config
	checkpoints bool
}

func NewClient(ctx context.Context, conn grpc.ClientConnInterface) (*Client, error) {
	client := &Client{rpc: pb.NewAdmissionClient(conn)}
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

func (client *Client) Mode() string { return client.cfg.Mode }

func (client *Client) Config() Config { return client.cfg }

func (client *Client) HasCheckpoints() bool { return client.checkpoints }

func (client *Client) Close() error {
	if client.conn != nil {
		return client.conn.Close()
	}
	return nil
}

// PublicConfig waits for Core admission to become reachable, so dependent services
// can start in any order; the caller's context bounds the wait.
func (client *Client) PublicConfig(ctx context.Context) (Config, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	reply, err := client.rpc.PublicConfig(ctx, &pb.PublicConfigRequest{}, grpc.WaitForReady(true))
	var v0 Config
	var v1 bool
	if err != nil {
		return v0, v1, DecodeError(err)
	}
	return FromProtoConfig(reply.Config), reply.Checkpoints, nil
}
