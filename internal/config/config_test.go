package config

import (
	"os"
	"testing"
)

// ============================================================================
// 辅助函数
// ============================================================================

// clearEnvVars 清除所有相关环境变量
func clearEnvVars(t *testing.T) {
	t.Helper()
	vars := []string{
		"ANTHROPIC_API_KEY", "OPENAI_API_KEY",
		"LLM_PROVIDER", "LLM_API_KEY", "LLM_BASE_URL", "LLM_MODEL",
		"ANTHROPIC_BASE_URL", "ANTHROPIC_MODEL",
		"OPENAI_BASE_URL", "OPENAI_API_BASE", "OPENAI_MODEL",
	}
	for _, v := range vars {
		t.Setenv(v, "")
		os.Unsetenv(v)
	}
}

// ============================================================================
// 测试常量
// ============================================================================

func TestConstants(t *testing.T) {
	if ProviderAnthropic != "anthropic" {
		t.Errorf("ProviderAnthropic = %q, want %q", ProviderAnthropic, "anthropic")
	}
	if ProviderOpenAI != "openai" {
		t.Errorf("ProviderOpenAI = %q, want %q", ProviderOpenAI, "openai")
	}
	if DefaultAnthropicModel == "" {
		t.Error("DefaultAnthropicModel 不应为空")
	}
	if DefaultOpenAIModel == "" {
		t.Error("DefaultOpenAIModel 不应为空")
	}
}

// ============================================================================
// 测试 detectProvider
// ============================================================================

func TestDetectProvider_Default(t *testing.T) {
	clearEnvVars(t)

	p := detectProvider()
	if p != ProviderAnthropic {
		t.Errorf("默认 Provider = %q, want %q", p, ProviderAnthropic)
	}
}

func TestDetectProvider_ExplicitLLMProvider(t *testing.T) {
	clearEnvVars(t)
	t.Setenv("LLM_PROVIDER", "openai")

	p := detectProvider()
	if p != ProviderOpenAI {
		t.Errorf("LLM_PROVIDER=openai 时 Provider = %q, want %q", p, ProviderOpenAI)
	}
}

func TestDetectProvider_OnlyOpenAIKey(t *testing.T) {
	clearEnvVars(t)
	t.Setenv("OPENAI_API_KEY", "sk-test")

	p := detectProvider()
	if p != ProviderOpenAI {
		t.Errorf("仅 OPENAI_API_KEY 时 Provider = %q, want %q", p, ProviderOpenAI)
	}
}

func TestDetectProvider_OnlyAnthropicKey(t *testing.T) {
	clearEnvVars(t)
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test")

	p := detectProvider()
	if p != ProviderAnthropic {
		t.Errorf("仅 ANTHROPIC_API_KEY 时 Provider = %q, want %q", p, ProviderAnthropic)
	}
}

func TestDetectProvider_BothKeys(t *testing.T) {
	clearEnvVars(t)
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test")
	t.Setenv("OPENAI_API_KEY", "sk-test")

	p := detectProvider()
	if p != ProviderAnthropic {
		t.Errorf("两个 Key 都有时 Provider = %q, want %q (默认 anthropic)", p, ProviderAnthropic)
	}
}

// ============================================================================
// 测试 Load
// ============================================================================

func TestLoad_Anthropic(t *testing.T) {
	clearEnvVars(t)
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test-key")

	cfg := Load()
	if cfg.Provider != ProviderAnthropic {
		t.Errorf("Provider = %q, want %q", cfg.Provider, ProviderAnthropic)
	}
	if cfg.APIKey != "sk-ant-test-key" {
		t.Errorf("APIKey = %q, want %q", cfg.APIKey, "sk-ant-test-key")
	}
	if cfg.Model != DefaultAnthropicModel {
		t.Errorf("Model = %q, want %q", cfg.Model, DefaultAnthropicModel)
	}
}

func TestLoad_OpenAI(t *testing.T) {
	clearEnvVars(t)
	t.Setenv("OPENAI_API_KEY", "sk-openai-test")

	cfg := Load()
	if cfg.Provider != ProviderOpenAI {
		t.Errorf("Provider = %q, want %q", cfg.Provider, ProviderOpenAI)
	}
	if cfg.APIKey != "sk-openai-test" {
		t.Errorf("APIKey = %q, want %q", cfg.APIKey, "sk-openai-test")
	}
	if cfg.Model != DefaultOpenAIModel {
		t.Errorf("Model = %q, want %q", cfg.Model, DefaultOpenAIModel)
	}
}

func TestLoad_LLMGenericVars(t *testing.T) {
	clearEnvVars(t)
	t.Setenv("LLM_PROVIDER", "openai")
	t.Setenv("LLM_API_KEY", "generic-key")
	t.Setenv("LLM_BASE_URL", "https://custom.api.com")
	t.Setenv("LLM_MODEL", "custom-model")

	cfg := Load()
	if cfg.Provider != ProviderOpenAI {
		t.Errorf("Provider = %q, want %q", cfg.Provider, ProviderOpenAI)
	}
	if cfg.APIKey != "generic-key" {
		t.Errorf("APIKey = %q, want %q", cfg.APIKey, "generic-key")
	}
	if cfg.BaseURL != "https://custom.api.com" {
		t.Errorf("BaseURL = %q, want %q", cfg.BaseURL, "https://custom.api.com")
	}
	if cfg.Model != "custom-model" {
		t.Errorf("Model = %q, want %q", cfg.Model, "custom-model")
	}
}

func TestLoad_CustomModel(t *testing.T) {
	clearEnvVars(t)
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test")
	t.Setenv("ANTHROPIC_MODEL", "claude-opus-4-20250514")

	cfg := Load()
	if cfg.Model != "claude-opus-4-20250514" {
		t.Errorf("Model = %q, want %q", cfg.Model, "claude-opus-4-20250514")
	}
}

func TestLoad_CustomBaseURL(t *testing.T) {
	clearEnvVars(t)
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("OPENAI_BASE_URL", "https://api.deepseek.com")

	cfg := Load()
	if cfg.BaseURL != "https://api.deepseek.com" {
		t.Errorf("BaseURL = %q, want %q", cfg.BaseURL, "https://api.deepseek.com")
	}
}

func TestLoad_NoAPIKey(t *testing.T) {
	clearEnvVars(t)

	cfg := Load()
	if cfg.APIKey != "" {
		t.Errorf("无 API Key 时 APIKey 应为空: %q", cfg.APIKey)
	}
}

// ============================================================================
// 测试 firstNonEmpty
// ============================================================================

func TestFirstNonEmpty(t *testing.T) {
	tests := []struct {
		name   string
		values []string
		want   string
	}{
		{"全空", []string{"", "", ""}, ""},
		{"第一个非空", []string{"a", "b", "c"}, "a"},
		{"中间非空", []string{"", "b", "c"}, "b"},
		{"最后非空", []string{"", "", "c"}, "c"},
		{"无参数", []string{}, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := firstNonEmpty(tt.values...)
			if got != tt.want {
				t.Errorf("firstNonEmpty(%v) = %q, want %q", tt.values, got, tt.want)
			}
		})
	}
}
