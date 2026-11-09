package ai

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	aidb "github.com/aleemkin/reka/internal/ai/postgres"
)

func taskName(task string) string {
	switch task {
	case "extract_note":
		return "study"
	case "generate_questions":
		return "question"
	case "evaluate_attempt":
		return "judge"
	}
	return task
}
func validTask(task string) bool {
	return task == "study" || task == "question" || task == "judge" || task == "chat"
}
func (s *Service) Settings(ctx context.Context, user string) (map[string]Setting, error) {
	result := map[string]Setting{}
	for _, task := range []string{"study", "question", "judge", "chat"} {
		result[task] = Setting{Model: DefaultModel, Reasoning: "low"}
	}
	stored, err := aidb.Settings(ctx, s.DB.Reader(), user)
	if err != nil {
		return nil, err
	}
	for task, setting := range stored {
		result[task] = setting
	}
	return result, nil
}
func (s *Service) Configuration(ctx context.Context, user, task string) (Setting, error) {
	settings, err := s.Settings(ctx, user)
	if err != nil {
		return Setting{}, err
	}
	v, ok := settings[taskName(task)]
	if !ok {
		return v, errors.New("unknown task")
	}
	return v, nil
}
func (s *Service) SaveSetting(ctx context.Context, task string, setting Setting) error {
	user, err := userID(ctx)
	if err != nil {
		return err
	}
	if !validTask(task) {
		return failure("unknown_task", 400)
	}
	profile, err := s.profile(ctx, user, setting)
	if err != nil {
		return err
	}
	checkedAt, _ := aidb.ModelCheckedAt(ctx, s.DB.Reader(), user, setting, canonical(profile))
	if checkedAt < time.Now().Add(-24*time.Hour).UnixMilli() {
		probe, _, err := s.complete(ctx, user, setting, "Return exactly one JSON object with the string field ok set to yes.", []Message{{Role: "user", Content: "Check JSON support."}}, "", true, nil)
		if err != nil {
			return err
		}
		var checked struct {
			OK string `json:"ok"`
		}
		if json.Unmarshal([]byte(probe.Text), &checked) != nil || checked.OK != "yes" {
			return failure("model_json_check_failed", 422)
		}
		if err = aidb.SaveModelCheck(ctx, s.DB.Writer(), user, setting, canonical(profile), time.Now().UnixMilli()); err != nil {
			return err
		}
	}
	return aidb.SaveSetting(ctx, s.DB.Writer(), user, task, setting)
}

func canonical(v any) string { b, _ := json.Marshal(v); return string(b) }
