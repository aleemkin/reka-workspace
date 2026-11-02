// Package client adapts the typed Inference API to Core's learning task port.
package client

import (
	"context"

	"github.com/aleemkin/reka-contracts/commerce"
	"github.com/aleemkin/reka-contracts/learning"
	pb "github.com/aleemkin/reka-contracts/rpc/v1"
	"github.com/aleemkin/reka-core/internal/llm"
	"github.com/aleemkin/reka-platform/transport"
	"google.golang.org/grpc"
)

type GRPCClient struct {
	conn    *grpc.ClientConn
	service pb.LanguageModelClient
}

func NewGRPC(target string) (*GRPCClient, error) {
	conn, err := transport.DialTimeout(target, transport.TaskTimeout)
	if err != nil {
		return nil, err
	}
	return &GRPCClient{conn: conn, service: pb.NewLanguageModelClient(conn)}, nil
}
func (client *GRPCClient) Close() error                   { return client.conn.Close() }
func (client *GRPCClient) Ping(ctx context.Context) error { return transport.Check(ctx, client.conn) }
func taskIdentity(ctx context.Context, model, purpose string) *pb.Identity {
	return commerce.ToProtoIdentity(llm.TaskIdentity(ctx, model, purpose))
}
func (client *GRPCClient) ExtractConcepts(ctx context.Context, model, title string, sections []learning.SectionInput, existing []learning.ExistingConceptRef) (*learning.ExtractionResponse, error) {
	response, err := client.service.ExtractConcepts(ctx, &pb.ExtractConceptsRequest{Identity: taskIdentity(ctx, model, "extract_note"), TaskVersion: llm.TaskVersion(ctx), NoteTitle: title, Sections: learning.ToProtoSectionInputList(sections), Existing: learning.ToProtoExistingConceptRefList(existing)})
	if err != nil {
		return nil, taskError(err)
	}
	out := learning.FromProtoExtractionResponse(response)
	return &out, nil
}
func (client *GRPCClient) GenerateQuestion(ctx context.Context, model, qtype string, primary learning.ConceptContext, related []learning.ConceptContext) (*learning.QuestionResponse, error) {
	response, err := client.service.GenerateQuestion(ctx, &pb.GenerateQuestionRequest{Identity: taskIdentity(ctx, model, "generate_questions"), TaskVersion: llm.TaskVersion(ctx), Qtype: qtype, Primary: learning.ToProtoConceptContext(primary), Related: learning.ToProtoConceptContextList(related)})
	if err != nil {
		return nil, taskError(err)
	}
	out := learning.FromProtoQuestionResponse(response)
	return &out, nil
}
func (client *GRPCClient) JudgeAttempt(ctx context.Context, model string, input learning.JudgeInput) (*learning.JudgeResponse, error) {
	response, err := client.service.JudgeAttempt(ctx, &pb.JudgeAttemptRequest{Identity: taskIdentity(ctx, model, "evaluate_attempt"), TaskVersion: llm.TaskVersion(ctx), Input: learning.ToProtoJudgeInput(input)})
	if err != nil {
		return nil, taskError(err)
	}
	out := learning.FromProtoJudgeResponse(response)
	return &out, nil
}

type billingBlocked struct {
	reason string
	cause  error
}

func (e *billingBlocked) Error() string          { return e.reason }
func (e *billingBlocked) Unwrap() error          { return e.cause }
func (e *billingBlocked) BillingBlocked() string { return e.reason }
func taskError(err error) error {
	decoded := commerce.DecodeError(err)
	switch decoded {
	case commerce.ErrBillingRequired:
		return &billingBlocked{"billing_required", decoded}
	case commerce.ErrRecoveryPaused, commerce.ErrSuspended:
		return &billingBlocked{"billing_paused", decoded}
	case commerce.ErrUnknownCall, commerce.ErrConflict:
		return &billingBlocked{"upstream_outcome_unresolved", decoded}
	}
	return decoded
}
