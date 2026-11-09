package workersai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/inference/provider"
)

// DefaultMaxTokens applies when a task does not set an output limit.
const DefaultMaxTokens = 4096

// MaxTokens is the largest output limit a task may request.
const MaxTokens = 65536

// Generator runs language model tasks on Workers AI.
type Generator struct {
	client    *Client
	admission Admission
	// neuronsPerToken is an upper bound used only to reserve capacity and
	// customer funds before a call; settlement uses the reported neurons.
	neuronsPerToken float64
}

// NewGenerator returns a provider that admits every call through Commerce.
func NewGenerator(client *Client, admission Admission, neuronsPerThousandTokens float64) (*Generator, error) {
	if client == nil || admission == nil {
		return nil, errors.New("a Workers AI client and admission are required")
	}
	if neuronsPerThousandTokens <= 0 || neuronsPerThousandTokens > 100000 || math.IsNaN(neuronsPerThousandTokens) {
		return nil, errors.New("neuron estimate per thousand tokens must be positive")
	}
	return &Generator{client: client, admission: admission, neuronsPerToken: neuronsPerThousandTokens / 1000}, nil
}

// GenerateContent produces one JSON response. Paid work is replayed from
// encrypted checkpoints so a retried job never pays twice for the same call.
func (g *Generator) GenerateContent(ctx context.Context, request provider.GenerateRequest) (*provider.GenerateResponse, error) {
	if request.MaxTokens <= 0 {
		request.MaxTokens = DefaultMaxTokens
	}
	if request.MaxTokens > MaxTokens || request.Temperature < 0 || request.Temperature > 2 || math.IsNaN(float64(request.Temperature)) || request.Model == "" {
		return nil, provider.ErrInvalidLimits
	}
	if request.TenantID == "" {
		return nil, provider.ErrIdentityRequired
	}
	identify(&request)
	base := request.LogicalCallID
	checkpoints := g.admission.HasCheckpoints() && base != ""
	if g.admission.Mode() == commerce.ModeEnforced && !checkpoints {
		return nil, errors.New("paid generation requires a logical call identity and encrypted checkpoints")
	}
	first := 0
	if checkpoints {
		replayed, next, err := g.resume(ctx, request, base)
		if err != nil || replayed != nil {
			return replayed, err
		}
		first = next
	}
	estimate := g.estimate(request)
	var result *provider.GenerateResponse
	var replayed *provider.GenerateResponse
	slot := first
	next := func(int) (commerce.WorkersAIReservation, error) {
		r := commerce.WorkersAIReservation{Task: request.Purpose, Model: request.Model, EstimatedNeurons: estimate, Identity: request.Identity, Fingerprint: request.InputFingerprint}
		if r.Task == "" {
			r.Task = "generate"
		}
		if !checkpoints {
			id, err := randomID()
			r.ID = id
			return r, err
		}
		for range maxSkippedSlots {
			n := slot
			slot++
			r.Identity.LogicalCallID = fmt.Sprintf("%s/upstream/%d", base, n)
			r.CallGroup, r.CallAttempt = base, int64(n)
			digest := sha256.Sum256([]byte(request.TenantID + ":" + r.Identity.LogicalCallID))
			r.ID = hex.EncodeToString(digest[:])
			previous, err := g.admission.LookupCall(ctx, request.TenantID, r.Identity.LogicalCallID, request.InputFingerprint)
			if err != nil || previous == nil {
				return r, err
			}
			switch previous.State {
			case "success":
				if replayed, err = decodeCheckpoint(previous); err == nil {
					err = errReplayed
				}
				return r, err
			case "failed":
				continue
			default:
				return r, commerce.ErrUnknownCall
			}
		}
		return r, provider.ErrInvalidLimits
	}
	_, err := run(ctx, g.admission, g.client.Accounts(), next, func(ctx context.Context, a attempt) (commerce.UsageReport, error) {
		chat, err := g.client.Chat(ctx, a.account, ChatRequest{Model: request.Model, System: request.SystemInstruction, User: request.Prompt, Temperature: request.Temperature, MaxTokens: request.MaxTokens})
		if err != nil {
			return commerce.UsageReport{}, err
		}
		result = &provider.GenerateResponse{
			FinishReason: chat.FinishReason, UsageKnown: chat.UsageKnown, InvocationID: a.reservation.ID, Content: chat.Content,
			InputTokens: chat.InputTokens, OutputTokens: chat.OutputTokens, Neurons: wholeNeurons(chat.Neurons), ModelName: chat.Model,
		}
		checkpoint, err := json.Marshal(result)
		if err != nil {
			return commerce.UsageReport{}, err
		}
		return commerce.UsageReport{Known: chat.UsageKnown, InputTokens: int64(chat.InputTokens), OutputTokens: int64(chat.OutputTokens), Neurons: result.Neurons, ActualModel: chat.Model, Response: checkpoint}, nil
	})
	if errors.Is(err, errReplayed) {
		return replayed, nil
	}
	if err != nil {
		var transport *TransportError
		if checkpoints && (errors.Is(err, errNotSettled) || errors.As(err, &transport)) {
			return nil, commerce.ErrUnknownCall
		}
		return nil, err
	}
	return result, nil
}

var errReplayed = errors.New("replayed checkpoint")

// maxSkippedSlots bounds the scan past definitely failed attempts.
const maxSkippedSlots = 64

// resume returns a stored success, or the next unused attempt number after
// definite failures. An unresolved attempt blocks repeat dispatch.
func (g *Generator) resume(ctx context.Context, request provider.GenerateRequest, base string) (*provider.GenerateResponse, int, error) {
	latest, err := g.admission.LatestCall(ctx, request.TenantID, base, request.InputFingerprint)
	if err != nil || latest == nil {
		return nil, 0, err
	}
	switch latest.State {
	case "success":
		result, err := decodeCheckpoint(latest)
		return result, 0, err
	case "failed":
		if latest.Attempt > math.MaxInt32-1000 {
			return nil, 0, provider.ErrInvalidLimits
		}
		return nil, int(latest.Attempt) + 1, nil
	default:
		return nil, 0, commerce.ErrUnknownCall
	}
}

func decodeCheckpoint(call *commerce.Call) (*provider.GenerateResponse, error) {
	var result provider.GenerateResponse
	if len(call.Response) == 0 || json.Unmarshal(call.Response, &result) != nil {
		return nil, commerce.ErrUnknownCall
	}
	return &result, nil
}

// expectedOutputTokens caps the output counted when reserving account capacity.
// Answers are far shorter than their limits (an extraction of a 500-word note
// uses about 2,000 of its 16,384 tokens); counting the whole limit would make
// a modest daily neuron limit refuse every extraction. Settlement records the
// neurons Cloudflare reports, and customer funds are held at the job's neuron
// ceiling, so this estimate only steers account selection.
const expectedOutputTokens = 4096

// estimate approximates the call's neurons: about three bytes per input token,
// and output up to expectedOutputTokens.
func (g *Generator) estimate(request provider.GenerateRequest) int64 {
	input := float64(len(request.SystemInstruction)+len(request.Prompt)) / 3
	tokens := input + float64(min(request.MaxTokens, expectedOutputTokens))
	return max(int64(math.Ceil(tokens*g.neuronsPerToken)), 1)
}

// identify sets a stable request fingerprint and a default logical call ID.
func identify(request *provider.GenerateRequest) {
	fingerprint, _ := json.Marshal(struct {
		Model, System, Prompt, Tariff string
		Temperature                   float32
		MaxTokens                     int
	}{request.Model, request.SystemInstruction, request.Prompt, request.TariffVersion, request.Temperature, request.MaxTokens})
	digest := sha256.Sum256(fingerprint)
	request.InputFingerprint = hex.EncodeToString(digest[:])
	if request.LogicalCallID == "" && request.JobID != "" {
		request.LogicalCallID = request.JobID + "/" + request.Purpose
	}
}
