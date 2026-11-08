// Command modelbench evaluates Workers AI models on Reka's learning tasks. It
// runs the production task runners and prompts against synthetic cases, and
// never touches a Reka database, job queue or billing record.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aleemkin/reka/internal/contracts/invocation"
	learning "github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/inference/tasks/extract"
	"github.com/aleemkin/reka/internal/inference/tasks/generate"
	"github.com/aleemkin/reka/internal/inference/tasks/judge"
	llm "github.com/aleemkin/reka/internal/inference/tasks/runtime"
	pool "github.com/aleemkin/reka/internal/platform/workersai"
)

type gold struct {
	Verdicts           map[string]string `json:"verdicts"`
	NoAnswer           bool              `json:"no_answer"`
	ContradictionKinds []string          `json:"contradiction_kinds"`
}
type testCase struct {
	ID            string                        `json:"id"`
	Kind          string                        `json:"kind"`
	Title         string                        `json:"title"`
	Content       string                        `json:"content"`
	Existing      []learning.ExistingConceptRef `json:"existing"`
	ExpectedMatch []string                      `json:"expected_match"`
	ExpectEmpty   bool                          `json:"expect_empty"`
	QType         string                        `json:"qtype"`
	Primary       learning.ConceptContext       `json:"primary"`
	Related       []learning.ConceptContext     `json:"related"`
	Input         learning.JudgeInput           `json:"input"`
	Gold          gold                          `json:"gold"`
}
type usage struct {
	Prompt     int             `json:"prompt_tokens"`
	Completion int             `json:"completion_tokens"`
	Total      int             `json:"total_tokens"`
	Neurons    float64         `json:"neurons"`
	Details    json.RawMessage `json:"completion_tokens_details,omitempty"`
}
type call struct {
	ActualModel   string `json:"actual_model,omitempty"`
	Index         int    `json:"repair_step"`
	HTTPStatus    int    `json:"http_status"`
	LatencyMS     int64  `json:"latency_ms"`
	Finish        string `json:"finish_reason,omitempty"`
	Usage         usage  `json:"usage"`
	Raw           string `json:"content,omitempty"`
	Error         string `json:"error,omitempty"`
	ErrorCodes    []int  `json:"error_codes,omitempty"`
	RetryAfter    int    `json:"retry_after_seconds,omitempty"`
	ErrorCategory string `json:"error_category,omitempty"`
}
type result struct {
	Model      string         `json:"model"`
	Thinking   string         `json:"thinking,omitempty"`
	CaseID     string         `json:"case_id"`
	Kind       string         `json:"kind"`
	Repeat     int            `json:"repeat"`
	Started    time.Time      `json:"started"`
	DurationMS int64          `json:"duration_ms"`
	Output     any            `json:"output,omitempty"`
	Error      string         `json:"error,omitempty"`
	Calls      []call         `json:"calls"`
	Scores     map[string]any `json:"scores,omitempty"`
}
type client struct {
	endpoint, token string
	http            *http.Client
	calls           []call
	extractTokens   int
	requestTimeout  time.Duration
	thinking        string
}

func (c *client) GenerateJSON(ctx context.Context, r llm.JSONRequest) ([]byte, llm.Usage, error) {
	maxTokens := 4096
	if r.Purpose == "extract_note" {
		maxTokens = c.extractTokens
		if maxTokens <= 0 {
			maxTokens = 16384
		}
	}
	body := map[string]any{"model": r.Model, "messages": []map[string]string{{"role": "system", "content": r.System}, {"role": "user", "content": r.User}}, "temperature": r.Temperature, "max_tokens": maxTokens, "stream": false, "response_format": map[string]string{"type": "json_object"}}
	if c.thinking == "off" || c.thinking == "on" {
		body["chat_template_kwargs"] = map[string]bool{"enable_thinking": c.thinking == "on"}
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, llm.Usage{}, err
	}
	timeout := c.requestTimeout
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(data))
	if err != nil {
		return nil, llm.Usage{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	started := time.Now()
	entry := call{Index: r.CallIndex}
	defer func() { entry.LatencyMS = time.Since(started).Milliseconds(); c.calls = append(c.calls, entry) }()
	resp, err := c.http.Do(req)
	if err != nil {
		entry.Error = "transport failure (execution outcome unknown; no automatic retry)"
		return nil, llm.Usage{}, errors.New(entry.Error)
	}
	defer resp.Body.Close()
	entry.HTTPStatus = resp.StatusCode
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		entry.Error = "response read failure"
		return nil, llm.Usage{}, errors.New(entry.Error)
	}
	if resp.StatusCode != http.StatusOK {
		// Provider errors can echo request material. Persist only status and numeric codes.
		var providerError struct {
			Errors []struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"errors"`
		}
		if json.Unmarshal(raw, &providerError) == nil {
			for _, e := range providerError.Errors {
				entry.ErrorCodes = append(entry.ErrorCodes, e.Code)
				message := strings.ToLower(e.Message)
				switch {
				case e.Code == 3036 || strings.Contains(message, "daily free allocation") || strings.Contains(message, "daily quota"):
					entry.ErrorCategory = "daily_quota"
				case e.Code == 3040 || strings.Contains(message, "capacity") || strings.Contains(message, "overloaded"):
					entry.ErrorCategory = "capacity"
				case strings.Contains(message, "rate limit"):
					entry.ErrorCategory = "rate_limit"
				}
			}
		}
		entry.RetryAfter, _ = strconv.Atoi(resp.Header.Get("Retry-After"))
		entry.Error = fmt.Sprintf("Cloudflare HTTP %d", resp.StatusCode)
		return nil, llm.Usage{}, errors.New(entry.Error)
	}
	var envelope struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			Finish string `json:"finish_reason"`
		} `json:"choices"`
		Usage usage `json:"usage"`
	}
	if json.Unmarshal(raw, &envelope) != nil || len(envelope.Choices) != 1 {
		entry.Error = "invalid chat completion envelope"
		return nil, llm.Usage{}, errors.New(entry.Error)
	}
	entry.Usage = envelope.Usage
	entry.Finish = envelope.Choices[0].Finish
	entry.Raw = envelope.Choices[0].Message.Content
	if entry.Finish != "stop" {
		entry.Error = "incomplete generation: " + entry.Finish
		return nil, llm.Usage{}, errors.New(entry.Error)
	}
	return []byte(entry.Raw), llm.Usage{Model: envelope.Model, InputTokens: entry.Usage.Prompt, OutputTokens: entry.Usage.Completion, Neurons: int64(entry.Usage.Neurons + 0.999999)}, nil
}
func score(tc testCase, output any) map[string]any {
	s := map[string]any{}
	switch o := output.(type) {
	case *learning.ExtractionResponse:
		s["concept_count"] = len(o.Concepts)
		if tc.ExpectEmpty {
			s["correct_empty"] = len(o.Concepts) == 0 && o.SkippedReason != nil && strings.TrimSpace(*o.SkippedReason) != ""
		}
		if len(tc.ExpectedMatch) > 0 {
			matches := map[string]bool{}
			for _, v := range o.Concepts {
				if v.MatchKey != nil {
					matches[*v.MatchKey] = true
				}
			}
			count := 0
			for _, key := range tc.ExpectedMatch {
				if matches[key] {
					count++
				}
			}
			s["identity_matches"] = count
			s["identity_expected"] = len(tc.ExpectedMatch)
		}
	case *learning.QuestionResponse:
		s["requested_angle"] = tc.QType
		s["angle_matches"] = o.QType == tc.QType
		s["question_words"] = len(strings.Fields(o.QuestionText))
		s["answer_words"] = len(strings.Fields(o.ExpectedAnswer))
		s["rubric_points"] = len(o.Rubric)
	case *learning.JudgeResponse:
		hit, total := 0, 0
		actual := map[string]string{}
		for _, p := range o.Points {
			actual[p.ID] = p.Verdict
		}
		for id, want := range tc.Gold.Verdicts {
			total++
			if actual[id] == want {
				hit++
			}
		}
		s["verdict_correct"] = hit
		s["verdict_total"] = total
		s["no_answer_correct"] = o.NoAnswer == tc.Gold.NoAnswer
		expected, got := map[string]bool{}, map[string]bool{}
		for _, kind := range tc.Gold.ContradictionKinds {
			expected[kind] = true
		}
		for _, v := range o.Contradictions {
			got[v.Kind] = true
		}
		match := len(expected) == len(got)
		for kind := range expected {
			if !got[kind] {
				match = false
			}
		}
		s["contradiction_kinds_correct"] = match
		s["all_verdicts_correct"] = hit == total
		s["feedback_within_40_words"] = len(strings.Fields(o.FeedbackSpoken)) <= 40
	}
	return s
}
func main() {
	accountsFile := flag.String("accounts", ".secrets/secrets.yaml", "Workers AI secrets YAML or mounted accounts JSON")
	accountName := flag.String("account", "", "Account name to use; defaults to the first account")
	corpus := flag.String("cases", "tools/modelbench/testdata/extract.json", "Case file: extract.json, extract_large.json, question.json or judge.json")
	out := flag.String("out", ".generated/modelbench/results.jsonl", "Resumable results file (JSON lines)")
	modelList := flag.String("models", "@cf/qwen/qwen3.8-27b,@cf/google/gemma-4-26b-a4b-it", "Comma-separated Workers AI model IDs")
	repeats := flag.Int("judge-repeats", 2, "Independent judge runs per case")
	extractRepeats := flag.Int("extract-repeats", 1, "Independent extraction runs per case")
	workers := flag.Int("workers", 1, "Concurrent requests per model")
	extractTokens := flag.Int("extract-tokens", 16384, "Extraction output allowance")
	requestTimeout := flag.Duration("request-timeout", 240*time.Second, "Per-request deadline")
	thinking := flag.String("thinking", "default", "Reasoning mode for models that support it: default, on, or off")
	filter := flag.String("filter", "", "Optional case ID substring")
	flag.Parse()
	fatal := func(err error) {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if *thinking != "default" && *thinking != "on" && *thinking != "off" {
		fatal(errors.New("thinking must be default, on or off"))
	}
	if *workers < 1 || *workers > 8 || *extractRepeats < 1 || *repeats < 1 || *extractTokens < 1 || *extractTokens > 65536 {
		fatal(errors.New("invalid benchmark limits"))
	}
	accounts, err := pool.LoadFile(*accountsFile, true)
	fatal(err)
	account := accounts[0]
	for _, a := range accounts {
		if a.Name == *accountName {
			account = a
		}
	}
	if *accountName != "" && account.Name != *accountName {
		fatal(fmt.Errorf("account %q not found", *accountName))
	}
	var models []string
	for _, m := range strings.Split(*modelList, ",") {
		if m = strings.TrimSpace(m); m != "" {
			if !strings.HasPrefix(m, "@cf/") {
				fatal(fmt.Errorf("model %q must be a Workers AI model ID (@cf/...)", m))
			}
			models = append(models, m)
		}
	}
	data, err := os.ReadFile(*corpus)
	fatal(err)
	var cases []testCase
	fatal(json.Unmarshal(data, &cases))
	fatal(os.MkdirAll(filepath.Dir(*out), 0700))
	done := map[string]bool{}
	if previous, err := os.ReadFile(*out); err == nil {
		for _, line := range bytes.Split(previous, []byte{'\n'}) {
			var r result
			if json.Unmarshal(line, &r) == nil {
				previousThinking := r.Thinking
				if previousThinking == "" {
					previousThinking = "default"
				}
				if previousThinking != *thinking {
					fatal(errors.New("output contains a different thinking mode; use a new output file"))
				}
				done[fmt.Sprintf("%s|%s|%d", r.Model, r.CaseID, r.Repeat)] = true
			}
		}
	}
	file, err := os.OpenFile(*out, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	fatal(err)
	defer file.Close()
	enc := json.NewEncoder(file)
	var mu sync.Mutex
	var wg sync.WaitGroup
	type work struct {
		tc  testCase
		rep int
	}
	for _, model := range models {
		jobs := make(chan work, len(cases)*max(*repeats, *extractRepeats))
		for _, tc := range cases {
			if *filter != "" && !strings.Contains(tc.ID, *filter) {
				continue
			}
			n := 1
			if tc.Kind == "judge" {
				n = *repeats
			}
			if tc.Kind == "extract" {
				n = *extractRepeats
			}
			for rep := 1; rep <= n; rep++ {
				if !done[fmt.Sprintf("%s|%s|%d", model, tc.ID, rep)] {
					jobs <- work{tc, rep}
				}
			}
		}
		close(jobs)
		stopped := &atomic.Bool{}
		for worker := 0; worker < *workers; worker++ {
			wg.Add(1)
			go func(model string, jobs <-chan work, stopped *atomic.Bool) {
				defer wg.Done()
				c := &client{endpoint: "https://api.cloudflare.com/client/v4/accounts/" + account.AccountID + "/ai/v1/chat/completions", token: account.APIToken, http: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, extractTokens: *extractTokens, requestTimeout: *requestTimeout, thinking: *thinking}
				for w := range jobs {
					if stopped.Load() {
						return
					}
					tc, rep := w.tc, w.rep
					r := result{Model: model, Thinking: *thinking, CaseID: tc.ID, Kind: tc.Kind, Repeat: rep, Started: time.Now().UTC()}
					c.calls = nil
					ctx, cancel := context.WithTimeout(context.Background(), 3*(*requestTimeout)+time.Minute)
					ctx = invocation.WithIdentity(ctx, invocation.Identity{TenantID: "benchmark", OperationID: "benchmark", JobID: tc.ID})
					var output any
					var err error
					switch tc.Kind {
					case "extract":
						output, err = extract.Run(ctx, c, model, tc.Title, tc.Content, tc.Existing)
					case "question":
						output, err = generate.Run(ctx, c, model, tc.QType, tc.Primary, tc.Related)
					case "judge":
						output, err = judge.Run(ctx, c, model, tc.Input)
					default:
						err = errors.New("unknown benchmark kind")
					}
					cancel()
					r.DurationMS = time.Since(r.Started).Milliseconds()
					r.Calls = c.calls
					if err != nil {
						r.Error = err.Error()
					} else {
						r.Output = output
						r.Scores = score(tc, output)
					}
					mu.Lock()
					fatal(enc.Encode(r))
					fatal(file.Sync())
					fmt.Printf("%s %s repeat=%d success=%t calls=%d seconds=%.1f\n", strings.TrimPrefix(model, "@cf/"), tc.ID, rep, err == nil, len(r.Calls), float64(r.DurationMS)/1000)
					mu.Unlock()
					if len(c.calls) > 0 && (c.calls[len(c.calls)-1].HTTPStatus == 429 || c.calls[len(c.calls)-1].HTTPStatus == 401 || c.calls[len(c.calls)-1].HTTPStatus == 403) {
						stopped.Store(true)
						return
					}
				}
			}(model, jobs, stopped)
		}
	}

	wg.Wait()
}
