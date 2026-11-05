package main

import (
	"strings"
	"testing"
)

func cleanConfig(t *testing.T) {
	t.Helper()
	for key, value := range map[string]string{"STARTER_MODEL": "starter", "BALANCED_MODEL": "balanced", "FLAGSHIP_MODEL": "flagship", "GEMINI_PROJECT": "project", "COMMERCE_RPC_TARGET": "commerce:9093", "GEMINI_API_KEYS": "one,two", "GEMINI_API_KEY": "", "GEMINI_PROJECT_KEYS_JSON": "", "LLM_ALLOWED_MODELS": ""} {
		t.Setenv(key, value)
	}
}
func TestExplicitHostedDependencies(t *testing.T) {
	cleanConfig(t)
	for _, key := range []string{"STARTER_MODEL", "BALANCED_MODEL", "FLAGSHIP_MODEL", "GEMINI_PROJECT", "COMMERCE_RPC_TARGET", "GEMINI_API_KEYS"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "")
			if _, err := loadConfig(); err == nil {
				t.Fatal("required setting missing", key)
			}
		})
	}
}
func TestHistoricalAllowlistAndSingleKeyFallback(t *testing.T) {
	cleanConfig(t)
	t.Setenv("LLM_ALLOWED_MODELS", "retired-one, retired-two ")
	t.Setenv("GEMINI_API_KEYS", "")
	t.Setenv("GEMINI_API_KEY", "single")
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Model != "balanced" || len(cfg.AllowedModels) != 2 || len(cfg.APIKeys) != 1 || cfg.APIKeys[0] != "single" {
		t.Fatal("routing/key configuration lost")
	}
	t.Setenv("GEMINI_API_KEYS", "pool-one,pool-two")
	cfg, err = loadConfig()
	if err != nil || len(cfg.APIKeys) != 2 {
		t.Fatal("key pool did not override fallback", err)
	}
}

func TestProjectGroupsReplaceAmbiguousKeyPool(t *testing.T) {
	cleanConfig(t)
	t.Setenv("GEMINI_PROJECT_KEYS_JSON", `[{"project":"project-a","api_keys":["a","b"]},{"project":"project-b","api_keys":["c"]}]`)
	cfg, err := loadConfig()
	if err != nil || len(cfg.Projects) != 2 || len(cfg.APIKeys) != 0 || len(cfg.Projects[0].APIKeys) != 2 {
		t.Fatal("lost project grouping", err)
	}
	t.Setenv("GEMINI_PROJECT_KEYS_JSON", `[{"project":"a","api_keys":["same"]},{"project":"b","api_keys":["same"]}]`)
	if _, err = loadConfig(); err == nil {
		t.Fatal("accepted key in two project buckets")
	}
	t.Setenv("GEMINI_PROJECT_KEYS_JSON", `[{"project":"private-secret`)
	if _, err = loadConfig(); err == nil || strings.Contains(err.Error(), "private-secret") {
		t.Fatal("invalid configuration exposed")
	}
}
