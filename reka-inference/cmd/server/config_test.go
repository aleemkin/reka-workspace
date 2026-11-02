package main

import "testing"

func cleanConfig(t *testing.T) {
	t.Helper()
	for key, value := range map[string]string{"STARTER_MODEL": "starter", "BALANCED_MODEL": "balanced", "FLAGSHIP_MODEL": "flagship", "GEMINI_PROJECT": "project", "COMMERCE_RPC_TARGET": "commerce:9093", "GEMINI_API_KEYS": "one,two", "GEMINI_API_KEY": "", "LLM_ALLOWED_MODELS": ""} {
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
