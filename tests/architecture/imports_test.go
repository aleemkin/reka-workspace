package architecture

import (
	"os/exec"
	"strings"
	"testing"
)

const module = "github.com/aleemkin/reka/"

func deps(t *testing.T, packages ...string) []string {
	t.Helper()
	args := append([]string{"list", "-deps"}, packages...)
	out, err := exec.Command("go", args...).Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	return strings.Fields(string(out))
}

func forbid(t *testing.T, label string, packages []string, forbidden ...string) {
	t.Helper()
	for _, dep := range deps(t, packages...) {
		for _, pattern := range forbidden {
			path, subtree := strings.CutSuffix(pattern, "/...")
			if dep == path || (subtree && strings.HasPrefix(dep, path+"/")) {
				t.Errorf("%s depends on %s", label, dep)
			}
		}
	}
}

func TestBinariesKeepSpeechAdaptersIsolated(t *testing.T) {
	forbid(t, "API and learning", []string{module + "cmd/reka-api", module + "cmd/reka-learning"},
		module+"internal/speech/workersai/...", module+"internal/speech/pockettts/...")
	forbid(t, "transcription", []string{module + "cmd/reka-transcribe"}, module+"internal/speech/pockettts/...")
	forbid(t, "TTS", []string{module + "cmd/reka-tts"}, "database/sql",
		module+"internal/speech/workersai/...", module+"internal/persistence/...", module+"internal/app/...")
}

func TestContractsAndAlgorithmsStayIndependent(t *testing.T) {
	forbid(t, "protocol types and algorithms", []string{
		module + "internal/knowledge/learning/content", module + "internal/ai/llm",
		module + "internal/knowledge/learning/reconcile", module + "internal/practice/fsrs", module + "internal/practice/grading",
		module + "internal/speech/audio", module + "internal/speech/quota", module + "internal/speech/tts",
	}, "database/sql", "net/http", module+"internal/platform/...", module+"internal/app/...",
		module+"internal/persistence/...")
}

func TestPlatformStaysIndependentOfFeatures(t *testing.T) {
	forbid(t, "platform", []string{module + "internal/platform/..."},
		module+"internal/ai/...", module+"internal/app/...", module+"internal/auth/...",
		module+"internal/httpapi/...", module+"internal/knowledge/...", module+"internal/persistence/...",
		module+"internal/practice/...", module+"internal/speech/...")
}

func TestBinariesExcludeTestInfrastructure(t *testing.T) {
	forbid(t, "binaries", []string{module + "cmd/..."}, module+"internal/testkit/...", module+"tests/...")
}

func TestLearningTasksStayIndependent(t *testing.T) {
	forbid(t, "pure learning tasks", []string{
		module + "internal/knowledge/learning/extract", module + "internal/knowledge/learning/questions",
		module + "internal/practice/grading/judge",
	}, "database/sql", "net/http", module+"internal/app/...", module+"internal/ai", module+"internal/ai/openai/...",
		module+"internal/ai/postgres/...", module+"internal/platform/...", module+"internal/persistence/...", module+"internal/speech/...")
}

func TestFeaturesStayIndependentOfTransportAndStartup(t *testing.T) {
	forbid(t, "features", []string{
		module + "internal/auth", module + "internal/knowledge/vault", module + "internal/knowledge/notes",
		module + "internal/practice", module + "internal/knowledge/learning", module + "internal/ai",
		module + "internal/speech", module + "internal/platform/jobs",
	}, module+"internal/app/...", module+"internal/httpapi/...", module+"cmd/...")
}

func TestRepositoriesDoNotImportWorkflows(t *testing.T) {
	forbid(t, "repositories", []string{
		module + "internal/ai/postgres", module + "internal/auth/postgres", module + "internal/platform/jobs/postgres",
		module + "internal/knowledge/learning/postgres", module + "internal/knowledge/notes/postgres", module + "internal/practice/postgres",
		module + "internal/speech/postgres", module + "internal/knowledge/vault/postgres", module + "internal/persistence",
	}, module+"internal/app/...", module+"internal/httpapi/...", module+"internal/auth",
		module+"internal/knowledge/vault", module+"internal/knowledge/notes", module+"internal/practice",
		module+"internal/knowledge/learning", module+"internal/ai", module+"internal/speech")
}
