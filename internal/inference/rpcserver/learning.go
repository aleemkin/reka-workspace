package rpcserver

import (
	"context"

	"github.com/aleemkin/reka/internal/contracts/invocation"
	"github.com/aleemkin/reka/internal/contracts/learning"
	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	"github.com/aleemkin/reka/internal/inference/provider"
	"github.com/aleemkin/reka/internal/inference/tasks/extract"
	"github.com/aleemkin/reka/internal/inference/tasks/generate"
	"github.com/aleemkin/reka/internal/inference/tasks/judge"
	llm "github.com/aleemkin/reka/internal/inference/tasks/runtime"
	"github.com/aleemkin/reka/internal/platform/transport"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// Models routes each learning task to a Workers AI model.
type Models struct {
	Extract, Question, Judge string
}

// Learning serves the extraction, question and judging tasks.
type Learning struct {
	pb.UnimplementedLanguageModelServer
	Provider provider.Provider
	Models   Models
}

func taskContext(ctx context.Context, id *pb.Identity, version, purpose string, request proto.Message) (context.Context, error) {
	if role := transport.Role(ctx); role != "core" && role != "operator" {
		return ctx, status.Error(codes.PermissionDenied, "service identity denied")
	}
	if version != learning.TaskVersion {
		return ctx, status.Error(codes.FailedPrecondition, "unsupported learning task version")
	}
	if id == nil || id.TenantId == "" || id.JobId == "" || id.OperationId == "" || id.ClaimToken == "" || proto.Size(request) > 1<<20 {
		return ctx, status.Error(codes.InvalidArgument, "invalid learning request")
	}
	if id.Purpose != "" && id.Purpose != purpose {
		return ctx, status.Error(codes.InvalidArgument, "invalid task purpose")
	}
	return invocation.WithIdentity(ctx, invocation.Identity{
		TenantID: id.TenantId, OperationID: id.OperationId, JobID: id.JobId,
		TariffVersion: id.TariffVersion, ClaimToken: id.ClaimToken, HoldID: id.HoldId, Pool: id.Pool,
	}), nil
}
func (server *Learning) ExtractConcepts(ctx context.Context, request *pb.ExtractConceptsRequest) (*pb.ExtractionResponse, error) {
	ctx, err := taskContext(ctx, request.Identity, request.TaskVersion, "extract_note", request)
	if err != nil {
		return nil, err
	}
	if err := learning.ValidateContent(request.Content); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	out, err := extract.Run(ctx, llm.Adapter{Provider: server.Provider}, server.Models.Extract, request.NoteTitle, request.Content, learning.FromProtoExistingConceptRefList(request.Existing))
	if err != nil {
		return nil, learningError(ctx, err)
	}
	return learning.ToProtoExtractionResponse(*out), nil
}
func (server *Learning) GenerateQuestion(ctx context.Context, request *pb.GenerateQuestionRequest) (*pb.QuestionResponse, error) {
	ctx, err := taskContext(ctx, request.Identity, request.TaskVersion, "generate_questions", request)
	if err != nil {
		return nil, err
	}
	out, err := generate.Run(ctx, llm.Adapter{Provider: server.Provider}, server.Models.Question, request.Qtype, learning.FromProtoConceptContext(request.Primary), learning.FromProtoConceptContextList(request.Related))
	if err != nil {
		return nil, learningError(ctx, err)
	}
	return learning.ToProtoQuestionResponse(*out), nil
}
func (server *Learning) JudgeAttempt(ctx context.Context, request *pb.JudgeAttemptRequest) (*pb.JudgeResponse, error) {
	ctx, err := taskContext(ctx, request.Identity, request.TaskVersion, "evaluate_attempt", request)
	if err != nil {
		return nil, err
	}
	out, err := judge.Run(ctx, llm.Adapter{Provider: server.Provider}, server.Models.Judge, learning.FromProtoJudgeInput(request.Input))
	if err != nil {
		return nil, learningError(ctx, err)
	}
	return learning.ToProtoJudgeResponse(*out), nil
}
