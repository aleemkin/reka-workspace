package speech

import (
	"context"
	"github.com/aleemkin/reka-contracts/commerce"
	pb "github.com/aleemkin/reka-contracts/rpc/v1"
	"github.com/aleemkin/reka-platform/transport"
	"google.golang.org/grpc"
	"strings"
	"time"
)

type Admission struct {
	conn    *grpc.ClientConn
	client  pb.CommerceClient
	account string
}

func NewAdmission(target, account string) (*Admission, error) {
	conn, err := transport.DialTimeout(target, 10*time.Second)
	if err != nil {
		return nil, err
	}
	return &Admission{conn: conn, client: pb.NewCommerceClient(conn), account: strings.ToLower(account)}, nil
}
func (a *Admission) Close() error { return a.conn.Close() }
func (a *Admission) Reserve(ctx context.Context, r *pb.TranscriptionRequest, audioMS int64) error {
	_, err := a.client.SpeechReserve(ctx, &pb.SpeechReserveRequest{Account: a.account, Id: r.InvocationId, Tenant: r.TenantId, Operation: r.OperationId, AudioMs: audioMS})
	return commerce.DecodeError(err)
}
func (a *Admission) Settle(ctx context.Context, id, outcome string) error {
	_, err := a.client.SpeechSettle(ctx, &pb.SpeechSettleRequest{Id: id, Outcome: outcome})
	return commerce.DecodeError(err)
}
