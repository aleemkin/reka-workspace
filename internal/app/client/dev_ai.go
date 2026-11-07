package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	task "github.com/aleemkin/reka/internal/ai/llm"
	learning "github.com/aleemkin/reka/internal/knowledge/learning/content"
	"github.com/aleemkin/reka/internal/knowledge/learning/extract"
	"github.com/aleemkin/reka/internal/knowledge/learning/questions"
	"github.com/aleemkin/reka/internal/practice/grading/judge"
)

// DevelopmentAI is an HTTP client for local development AI services.
type DevelopmentAI struct {
	endpoint string
	client   *http.Client
}

// NewDevelopmentAI creates a new DevelopmentAI client targeting the given endpoint.
func NewDevelopmentAI(endpoint string) *DevelopmentAI {
	return &DevelopmentAI{
		endpoint: endpoint,
		client: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// ExtractConcepts delegates concept extraction to the dev AI endpoint.
func (d *DevelopmentAI) ExtractConcepts(ctx context.Context, title, source string, existing []learning.ExistingConceptRef) (*learning.ExtractionResponse, error) {
	return extract.Run(ctx, d, "development", title, source, existing)
}

// GenerateQuestion delegates question generation to the dev AI endpoint.
func (d *DevelopmentAI) GenerateQuestion(ctx context.Context, kind string, primary learning.ConceptContext, related []learning.ConceptContext) (*learning.QuestionResponse, error) {
	return questions.Run(ctx, d, "development", kind, primary, related)
}

// JudgeAttempt delegates attempt judging to the dev AI endpoint.
func (d *DevelopmentAI) JudgeAttempt(ctx context.Context, answer judge.Input) (*judge.Response, error) {
	return judge.Run(ctx, d, "development", answer)
}

// GenerateJSON posts a task prompt to the dev AI endpoint and reads the JSON response.
func (d *DevelopmentAI) GenerateJSON(ctx context.Context, taskRequest task.JSONRequest) ([]byte, task.Usage, error) {
	data, err := json.Marshal(map[string]string{"task": taskRequest.Purpose, "prompt": taskRequest.User})
	if err != nil {
		return nil, task.Usage{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, d.endpoint, bytes.NewReader(data))
	if err != nil {
		return nil, task.Usage{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := d.client.Do(request)
	if err != nil {
		return nil, task.Usage{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, task.Usage{}, fmt.Errorf("development AI returned HTTP %d", response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	return raw, task.Usage{Model: "development"}, err
}
