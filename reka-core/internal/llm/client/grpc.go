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
func (c *GRPCClient) Close() error                   { return c.conn.Close() }
func (c *GRPCClient) Ping(ctx context.Context) error { return transport.Check(ctx, c.conn) }
func taskIdentity(ctx context.Context, model, purpose string) *pb.Identity {
	return commerce.ToProtoIdentity(llm.TaskIdentity(ctx, model, purpose))
}
func (c *GRPCClient) ExtractConcepts(ctx context.Context, model, title string, sections []learning.SectionInput, existing []learning.ExistingConceptRef) (*learning.ExtractionResponse, error) {
	r, err := c.service.ExtractConcepts(ctx, &pb.ExtractConceptsRequest{Identity: taskIdentity(ctx, model, "extract_card"), TaskVersion: llm.TaskVersion(ctx), NoteTitle: title, Sections: learning.ToProtoSectionInputList(sections), Existing: learning.ToProtoExistingConceptRefList(existing)})
	if err != nil {
		return nil, taskError(err)
	}
	out := learning.FromProtoExtractionResponse(r)
	return &out, nil
}
func (c *GRPCClient) GeneratePrompt(ctx context.Context, model, qtype string, primary learning.ConceptContext, related []learning.ConceptContext) (*learning.QuestionResponse, error) {
	r, err := c.service.GeneratePrompt(ctx, &pb.GeneratePromptRequest{Identity: taskIdentity(ctx, model, "generate_questions"), TaskVersion: llm.TaskVersion(ctx), Qtype: qtype, Primary: learning.ToProtoConceptContext(primary), Related: learning.ToProtoConceptContextList(related)})
	if err != nil {
		return nil, taskError(err)
	}
	out := learning.FromProtoQuestionResponse(r)
	return &out, nil
}
func (c *GRPCClient) JudgeAttempt(ctx context.Context, model string, input learning.JudgeInput) (*learning.JudgeResponse, error) {
	r, err := c.service.JudgeAttempt(ctx, &pb.JudgeAttemptRequest{Identity: taskIdentity(ctx, model, "evaluate_attempt"), TaskVersion: llm.TaskVersion(ctx), Input: learning.ToProtoJudgeInput(input)})
	if err != nil {
		return nil, taskError(err)
	}
	out := learning.FromProtoJudgeResponse(r)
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
