package commerce

import (
	"time"

	"github.com/aleemkin/reka/internal/contracts/invocation"
	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
)

func ToProtoConfig(value Config) *pb.Config {
	return &pb.Config{Mode: value.Mode, MaxCallNeurons: value.MaxCallNeurons, TaskNeuronCeilings: &pb.TaskNeuronCeilings{Extract: value.TaskNeuronCeilings.Extract, Question: value.TaskNeuronCeilings.Question, Judge: value.TaskNeuronCeilings.Judge}}
}
func FromProtoConfig(value *pb.Config) Config {
	if value == nil {
		return Config{}
	}
	return Config{Mode: value.Mode, MaxCallNeurons: value.MaxCallNeurons, TaskNeuronCeilings: TaskNeuronCeilings{Extract: value.GetTaskNeuronCeilings().GetExtract(), Question: value.GetTaskNeuronCeilings().GetQuestion(), Judge: value.GetTaskNeuronCeilings().GetJudge()}}
}

func ToProtoCall(value Call) *pb.Call {
	return &pb.Call{Id: value.ID, Fingerprint: value.Fingerprint, State: value.State, InvocationId: value.InvocationID, Response: value.Response, Attempt: value.Attempt}
}
func FromProtoCall(value *pb.Call) Call {
	if value == nil {
		return Call{}
	}
	return Call{ID: value.Id, Fingerprint: value.Fingerprint, State: value.State, InvocationID: value.InvocationId, Response: value.Response, Attempt: value.Attempt}
}
func ToProtoCallPtr(value *Call) *pb.Call {
	if value == nil {
		return nil
	}
	return ToProtoCall(*value)
}
func FromProtoCallPtr(value *pb.Call) *Call {
	if value == nil {
		return nil
	}
	out := FromProtoCall(value)
	return &out
}

func ToProtoIdentity(value invocation.Identity) *pb.Identity {
	return &pb.Identity{TenantId: value.TenantID, OperationId: value.OperationID, JobId: value.JobID, Purpose: value.Purpose, TariffVersion: value.TariffVersion, LogicalCallId: value.LogicalCallID, ClaimToken: value.ClaimToken, HoldId: value.HoldID, Pool: value.Pool}
}
func FromProtoIdentity(value *pb.Identity) invocation.Identity {
	if value == nil {
		return invocation.Identity{}
	}
	return invocation.Identity{TenantID: value.TenantId, OperationID: value.OperationId, JobID: value.JobId, Purpose: value.Purpose, TariffVersion: value.TariffVersion, LogicalCallID: value.LogicalCallId, ClaimToken: value.ClaimToken, HoldID: value.HoldId, Pool: value.Pool}
}

func unixMillis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}
