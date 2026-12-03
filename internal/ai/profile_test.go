package ai

import "testing"

func TestDeepSeekProfileAndCredentialSetting(t *testing.T) {
	p := customProfile("deepseek")
	if p.ContextTokens != 1000000 || p.OutputTokens != 65536 {
		t.Fatalf("deepseek profile = %+v, want ContextTokens=1000000 OutputTokens=65536", p)
	}
	s := (apiCredential{Provider: "deepseek", Model: "deepseek-flash"}).setting()
	if s.Model != "deepseek-flash" || s.Reasoning != "medium" {
		t.Fatalf("deepseek setting = %+v, want Reasoning=medium", s)
	}
}
