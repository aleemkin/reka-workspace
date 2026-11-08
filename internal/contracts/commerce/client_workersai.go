package commerce

import (
	"context"
	"time"

	"github.com/aleemkin/reka/internal/contracts/invocation"
	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
)

// WorkersAIReservation identifies one upstream Workers AI attempt.
type WorkersAIReservation struct {
	ID               string
	Task             string
	Model            string
	EstimatedNeurons int64
	ExcludeAccounts  []string
	Identity         invocation.Identity
	Fingerprint      string
	CallGroup        string
	CallAttempt      int64
}

// WorkersAIReserve admits one attempt and returns the account name to use.
func (client *Client) WorkersAIReserve(ctx context.Context, r WorkersAIReservation) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.WorkersAIReserve(ctx, &pb.WorkersAIReserveRequest{
		Id: r.ID, Task: r.Task, Model: r.Model, EstimatedNeurons: r.EstimatedNeurons, ExcludeAccounts: r.ExcludeAccounts,
		Identity: ToProtoIdentity(r.Identity), Fingerprint: r.Fingerprint, CallGroup: r.CallGroup, CallAttempt: r.CallAttempt,
	})
	if err != nil {
		return "", DecodeError(err)
	}
	return reply.Account, nil
}

// WorkersAISettle records the outcome and measured usage of a reserved attempt.
func (client *Client) WorkersAISettle(ctx context.Context, id, outcome string, usage UsageReport) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := client.rpc.WorkersAISettle(ctx, &pb.WorkersAISettleRequest{Id: id, Outcome: outcome, Usage: ToProtoUsageReport(usage)})
	return DecodeError(err)
}

// WorkersAIReportFailure removes an account from selection until the given time.
func (client *Client) WorkersAIReportFailure(ctx context.Context, account, reason string, until time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := client.rpc.WorkersAIReportFailure(ctx, &pb.WorkersAIReportFailureRequest{Account: account, Reason: reason, Until: unixMillis(until)})
	return DecodeError(err)
}

func ToProtoUsageReport(value UsageReport) *pb.UsageReport {
	return &pb.UsageReport{Known: value.Known, InputTokens: value.InputTokens, OutputTokens: value.OutputTokens, Neurons: value.Neurons, ActualModel: value.ActualModel, Response: value.Response}
}

func FromProtoUsageReport(value *pb.UsageReport) UsageReport {
	if value == nil {
		return UsageReport{}
	}
	return UsageReport{Known: value.Known, InputTokens: value.InputTokens, OutputTokens: value.OutputTokens, Neurons: value.Neurons, ActualModel: value.ActualModel, Response: value.Response}
}
