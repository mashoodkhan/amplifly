package config

import "testing"

func TestAIProvider(t *testing.T) {
	t.Setenv("XAI_API_KEY", "xai-key")
	t.Setenv("GROK_MODEL", "grok-x")
	c := Load()
	if c.GrokAPIKey != "xai-key" || c.GrokModel != "grok-x" || c.GrokBaseURL != "https://api.x.ai/v1" {
		t.Fatalf("xAI defaults: %+v", c)
	}
	t.Setenv("LLM_BASE_URL", "https://openrouter.ai/api/v1")
	t.Setenv("LLM_API_KEY", "or-key")
	t.Setenv("LLM_MODEL", "some/free-model")
	c = Load()
	if c.GrokAPIKey != "or-key" || c.GrokModel != "some/free-model" || c.GrokBaseURL != "https://openrouter.ai/api/v1" {
		t.Fatalf("LLM override: %+v", c)
	}
}
