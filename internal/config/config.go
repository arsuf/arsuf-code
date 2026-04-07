package config

import (
	"os"
	"strings"
)

// Provider API 提供商类型
type Provider string

const (
	ProviderAnthropic Provider = "anthropic"
	ProviderOpenAI    Provider = "openai"
	ProviderGemini    Provider = "gemini"
	ProviderDeepSeek  Provider = "deepseek"
)

const (
	DefaultAnthropicModel = "claude-sonnet-4-20250514"
	DefaultOpenAIModel    = "gpt-4o"
	DefaultGeminiModel    = "gemini-2.5-pro"
	DefaultDeepSeekModel  = "deepseek-chat"
	GeminiOpenAIBaseURL   = "https://generativelanguage.googleapis.com/v1beta/openai"
	DeepSeekBaseURL       = "https://api.deepseek.com"
)

// Config 全局配置
type Config struct {
	Provider Provider
	APIKey   string
	Model    string
	BaseURL  string
	Verbose  bool
}

// Load 从环境变量和配置文件加载配置
// 支持自动检测 Provider：
//   - 设置了 OPENAI_API_KEY → openai
//   - 设置了 ANTHROPIC_API_KEY → anthropic（默认）
//   - 环境变量 LLM_PROVIDER 可显式指定
func Load() *Config {
	cfg := &Config{}

	// 1. 检测 Provider
	cfg.Provider = detectProvider()

	// 2. 根据 Provider 加载对应配置
	switch cfg.Provider {
	case ProviderOpenAI:
		cfg.APIKey = firstNonEmpty(
			os.Getenv("OPENAI_API_KEY"),
			os.Getenv("LLM_API_KEY"),
		)
		cfg.BaseURL = firstNonEmpty(
			os.Getenv("OPENAI_BASE_URL"),
			os.Getenv("OPENAI_API_BASE"),
			os.Getenv("LLM_BASE_URL"),
		)
		cfg.Model = firstNonEmpty(
			os.Getenv("OPENAI_MODEL"),
			os.Getenv("LLM_MODEL"),
			DefaultOpenAIModel,
		)
	case ProviderGemini:
		cfg.APIKey = firstNonEmpty(
			os.Getenv("GEMINI_API_KEY"),
			os.Getenv("GOOGLE_API_KEY"),
			os.Getenv("LLM_API_KEY"),
		)
		cfg.BaseURL = firstNonEmpty(
			os.Getenv("GEMINI_BASE_URL"),
			os.Getenv("LLM_BASE_URL"),
			GeminiOpenAIBaseURL,
		)
		cfg.Model = firstNonEmpty(
			os.Getenv("GEMINI_MODEL"),
			os.Getenv("LLM_MODEL"),
			DefaultGeminiModel,
		)
	case ProviderDeepSeek:
		cfg.APIKey = firstNonEmpty(
			os.Getenv("DEEPSEEK_API_KEY"),
			os.Getenv("LLM_API_KEY"),
		)
		cfg.BaseURL = firstNonEmpty(
			os.Getenv("DEEPSEEK_BASE_URL"),
			os.Getenv("LLM_BASE_URL"),
			DeepSeekBaseURL,
		)
		cfg.Model = firstNonEmpty(
			os.Getenv("DEEPSEEK_MODEL"),
			os.Getenv("LLM_MODEL"),
			DefaultDeepSeekModel,
		)
	default: // anthropic
		cfg.APIKey = firstNonEmpty(
			os.Getenv("ANTHROPIC_API_KEY"),
			os.Getenv("LLM_API_KEY"),
		)
		cfg.BaseURL = firstNonEmpty(
			os.Getenv("ANTHROPIC_BASE_URL"),
			os.Getenv("LLM_BASE_URL"),
		)
		cfg.Model = firstNonEmpty(
			os.Getenv("ANTHROPIC_MODEL"),
			os.Getenv("LLM_MODEL"),
			DefaultAnthropicModel,
		)
	}

	return cfg
}

// detectProvider 自动检测 API 提供商
func detectProvider() Provider {
	// 显式指定优先
	if p := os.Getenv("LLM_PROVIDER"); p != "" {
		switch strings.ToLower(p) {
		case "openai":
			return ProviderOpenAI
		case "gemini", "google":
			return ProviderGemini
		case "deepseek":
			return ProviderDeepSeek
		default:
			return ProviderAnthropic
		}
	}

	// 根据 API Key 环境变量自动检测
	if os.Getenv("DEEPSEEK_API_KEY") != "" {
		return ProviderDeepSeek
	}
	if os.Getenv("GEMINI_API_KEY") != "" || os.Getenv("GOOGLE_API_KEY") != "" {
		return ProviderGemini
	}
	if os.Getenv("OPENAI_API_KEY") != "" && os.Getenv("ANTHROPIC_API_KEY") == "" {
		return ProviderOpenAI
	}

	return ProviderAnthropic
}

// firstNonEmpty 返回第一个非空字符串
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
