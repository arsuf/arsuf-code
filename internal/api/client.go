package api

import (
	"context"
	"fmt"

"github.com/anthropics/arsuf-code/internal/config"
)

// Provider API 提供商接口
type Provider interface {
	CreateMessageStream(ctx context.Context, req CreateRequest, callbacks StreamCallbacks) error
}

// ClientConfig API 客户端配置
type ClientConfig struct {
	Provider config.Provider
	APIKey   string
	Model    string
	BaseURL  string
}

// Client 统一 API 客户端
type Client struct {
	config   ClientConfig
	provider Provider
}

// NewClient 创建新的 API 客户端（根据 Provider 自动选择实现）
func NewClient(cfg ClientConfig) *Client {
	var p Provider
	switch cfg.Provider {
	case config.ProviderOpenAI:
		p = NewOpenAIProvider(cfg.APIKey, cfg.BaseURL)
	case config.ProviderGemini:
		// Gemini 使用 OpenAI 兼容接口
		p = NewOpenAIProvider(cfg.APIKey, cfg.BaseURL)
	case config.ProviderDeepSeek:
		// DeepSeek 使用 OpenAI 兼容接口
		p = NewOpenAIProvider(cfg.APIKey, cfg.BaseURL)
	default:
		p = NewAnthropicProvider(cfg.APIKey, cfg.BaseURL)
	}
	return &Client{
		config:   cfg,
		provider: p,
	}
}

// GetModel 获取当前模型名
func (c *Client) GetModel() string {
	return c.config.Model
}

// GetProviderName 获取当前 Provider 名称
func (c *Client) GetProviderName() string {
	return string(c.config.Provider)
}

// CreateMessageStream 流式创建消息（委托给具体 Provider）
func (c *Client) CreateMessageStream(ctx context.Context, req CreateRequest, callbacks StreamCallbacks) error {
	if req.Model == "" {
		req.Model = c.config.Model
	}
	if req.MaxTokens == 0 {
		req.MaxTokens = 16384
	}
	err := c.provider.CreateMessageStream(ctx, req, callbacks)
	if err != nil {
		return fmt.Errorf("[%s] %w", c.config.Provider, err)
	}
	return nil
}
