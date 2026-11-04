package rpcserver

import (
	"context"

	"github.com/aleemkin/reka-contracts/commerce"
	"github.com/aleemkin/reka-contracts/learning"
	pb "github.com/aleemkin/reka-contracts/rpc/v1"
	"github.com/aleemkin/reka-inference/internal/provider"
	"github.com/aleemkin/reka-inference/internal/tasks"
	llm "github.com/aleemkin/reka-inference/internal/tasks/runtime"
	"github.com/aleemkin/reka-platform/transport"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

type Learning struct {
	pb.UnimplementedLanguageModelServer
	Provider provider.Provider
}

func taskContext(ctx context.Context, id *pb.Identity, version, purpose string, request proto.Message) (context.Context, error) {
	if role := transport.Role(ctx); role != "core" && role != "operator" {
		return ctx, status.Error(codes.PermissionDenied, "service identity denied")
	}
	if version != learning.TaskVersion {
		return ctx, status.Error(codes.FailedPrecondition, "unsupported learning task version")
	}
	if id == nil || id.Model == "" || id.TenantId == "" || id.JobId == "" || id.OperationId == "" || id.ClaimToken == "" || proto.Size(request) > 1<<20 {
		return ctx, status.Error(codes.InvalidArgument, "invalid learning request")
	}
	if id.Purpose != "" && id.Purpose != purpose {
		return ctx, status.Error(codes.InvalidArgument, "invalid task purpose")
	}
	ctx = llm.WithInvocation(ctx, id.TenantId, id.OperationId, id.JobId)
	return llm.WithCommercialInvocation(ctx, id.TariffVersion, id.ClaimToken, id.HoldId, id.Pool), nil
}
func (server *Learning) ExtractConcepts(ctx context.Context, request *pb.ExtractConceptsRequest) (*pb.ExtractionResponse, error) {
	ctx, err := taskContext(ctx, request.Identity, request.TaskVersion, "extract_note", request)
	if err != nil {
		return nil, err
	}
	if err := learning.ValidateContent(request.Content); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	out, err := tasks.ExtractConcepts(ctx, llm.Adapter{Provider: server.Provider}, request.Identity.Model, request.NoteTitle, request.Content, learning.FromProtoExistingConceptRefList(request.Existing))
	if err != nil {
		return nil, commerce.EncodeError(err)
	}
	return learning.ToProtoExtractionResponse(*out), nil
}
func (server *Learning) GenerateQuestion(ctx context.Context, request *pb.GenerateQuestionRequest) (*pb.QuestionResponse, error) {
	ctx, err := taskContext(ctx, request.Identity, request.TaskVersion, "generate_questions", request)
	if err != nil {
		return nil, err
	}
	out, err := tasks.GenerateQuestion(ctx, llm.Adapter{Provider: server.Provider}, request.Identity.Model, request.Qtype, learning.FromProtoConceptContext(request.Primary), learning.FromProtoConceptContextList(request.Related))
	if err != nil {
		return nil, commerce.EncodeError(err)
	}
	return learning.ToProtoQuestionResponse(*out), nil
}
func (server *Learning) JudgeAttempt(ctx context.Context, request *pb.JudgeAttemptRequest) (*pb.JudgeResponse, error) {
	ctx, err := taskContext(ctx, request.Identity, request.TaskVersion, "evaluate_attempt", request)
	if err != nil {
		return nil, err
	}
	out, err := tasks.JudgeAnswer(ctx, llm.Adapter{Provider: server.Provider}, request.Identity.Model, learning.FromProtoJudgeInput(request.Input))
	if err != nil {
		return nil, commerce.EncodeError(err)
	}
	return learning.ToProtoJudgeResponse(*out), nil
}
