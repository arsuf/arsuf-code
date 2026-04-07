package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	OpenAIDefaultBaseURL = "https://api.openai.com"
)

// ============================================================================
// OpenAI Provider — OpenAI Chat Completions API（兼容格式）
// 支持: OpenAI, DeepSeek, 通义千问, Moonshot, 零一万物, Ollama 等
// ============================================================================

// OpenAIProvider OpenAI 兼容 API 实现
type OpenAIProvider struct {
	apiKey     string
	baseURL    string
	httpClient *http.Client
}

// NewOpenAIProvider 创建 OpenAI Provider
func NewOpenAIProvider(apiKey, baseURL string) *OpenAIProvider {
	if baseURL == "" {
		baseURL = OpenAIDefaultBaseURL
	}
	return &OpenAIProvider{
		apiKey:     apiKey,
		baseURL:    baseURL,
		httpClient: &http.Client{},
	}
}

// ---- OpenAI 请求/响应类型 ----

// openaiRequest OpenAI Chat Completions 请求
type openaiRequest struct {
	Model    string          `json:"model"`
	Messages []openaiMessage `json:"messages"`
	Stream   bool            `json:"stream"`
	Tools    []openaiTool    `json:"tools,omitempty"`
	// stream_options 用于获取流式模式下的 usage
	StreamOptions *openaiStreamOptions `json:"stream_options,omitempty"`
}

type openaiStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// openaiMessage OpenAI 消息格式
type openaiMessage struct {
	Role       string              `json:"role"`
	Content    interface{}         `json:"content,omitempty"`     // string 或 null
	ToolCalls  []openaiToolCall    `json:"tool_calls,omitempty"`  // assistant 的工具调用
	ToolCallID string              `json:"tool_call_id,omitempty"` // tool 角色的回复
	Name       string              `json:"name,omitempty"`
}

// openaiToolCall OpenAI 工具调用
type openaiToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"` // "function"
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// openaiTool OpenAI 工具定义
type openaiTool struct {
	Type     string         `json:"type"` // "function"
	Function openaiFunction `json:"function"`
}

// openaiFunction OpenAI 函数定义
type openaiFunction struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Parameters  map[string]interface{} `json:"parameters"`
}

// openaiStreamChunk SSE 流式响应块
type openaiStreamChunk struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Choices []struct {
		Index        int    `json:"index"`
		Delta        openaiDelta `json:"delta"`
		FinishReason *string     `json:"finish_reason"`
	} `json:"choices"`
	Usage *openaiUsage `json:"usage,omitempty"`
}

// openaiDelta 流式增量
type openaiDelta struct {
	Role      string            `json:"role,omitempty"`
	Content   *string           `json:"content,omitempty"`
	ToolCalls []openaiDeltaToolCall `json:"tool_calls,omitempty"`
}

// openaiDeltaToolCall 流式工具调用增量
type openaiDeltaToolCall struct {
	Index    int    `json:"index"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments,omitempty"`
	} `json:"function"`
}

// openaiUsage OpenAI 使用量
type openaiUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// ---- 消息格式转换 ----

// convertToOpenAIMessages 将统一消息格式转换为 OpenAI 格式
func convertToOpenAIMessages(system string, messages []Message) []openaiMessage {
	var result []openaiMessage

	// system prompt → system 消息
	if system != "" {
		result = append(result, openaiMessage{
			Role:    "system",
			Content: system,
		})
	}

	for _, msg := range messages {
		switch msg.Role {
		case "user":
			// 检查是否包含 tool_result（工具返回）
			hasToolResult := false
			for _, block := range msg.Content {
				if block.Type == "tool_result" {
					hasToolResult = true
					break
				}
			}

			if hasToolResult {
				// 每个 tool_result 转为独立的 tool 角色消息
				for _, block := range msg.Content {
					if block.Type == "tool_result" {
						content := ""
						switch v := block.Content.(type) {
						case string:
							content = v
						default:
							b, _ := json.Marshal(v)
							content = string(b)
						}
						result = append(result, openaiMessage{
							Role:       "tool",
							Content:    content,
							ToolCallID: block.ToolUseID,
						})
					}
				}
			} else {
				// 普通用户消息：拼接所有 text block
				var texts []string
				for _, block := range msg.Content {
					if block.Type == "text" {
						texts = append(texts, block.Text)
					}
				}
				if len(texts) > 0 {
					result = append(result, openaiMessage{
						Role:    "user",
						Content: strings.Join(texts, "\n"),
					})
				}
			}

		case "assistant":
			oaiMsg := openaiMessage{Role: "assistant"}

			// 提取文本
			var texts []string
			for _, block := range msg.Content {
				if block.Type == "text" {
					texts = append(texts, block.Text)
				}
			}
			if len(texts) > 0 {
				content := strings.Join(texts, "\n")
				oaiMsg.Content = content
			}

			// 提取工具调用
			for _, block := range msg.Content {
				if block.Type == "tool_use" {
					tc := openaiToolCall{
						ID:   block.ID,
						Type: "function",
					}
					tc.Function.Name = block.Name
					tc.Function.Arguments = string(block.Input)
					oaiMsg.ToolCalls = append(oaiMsg.ToolCalls, tc)
				}
			}

			result = append(result, oaiMsg)
		}
	}

	return result
}

// convertToOpenAITools 将统一工具定义转换为 OpenAI 格式
func convertToOpenAITools(tools []ToolDef) []openaiTool {
	var result []openaiTool
	for _, t := range tools {
		result = append(result, openaiTool{
			Type: "function",
			Function: openaiFunction{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.InputSchema,
			},
		})
	}
	return result
}

// ---- 实现 Provider 接口 ----

func (p *OpenAIProvider) CreateMessageStream(ctx context.Context, req CreateRequest, callbacks StreamCallbacks) error {
	// 转换为 OpenAI 格式
	oaiReq := openaiRequest{
		Model:    req.Model,
		Messages: convertToOpenAIMessages(req.System, req.Messages),
		Stream:   true,
		StreamOptions: &openaiStreamOptions{
			IncludeUsage: true,
		},
	}
	if len(req.Tools) > 0 {
		oaiReq.Tools = convertToOpenAITools(req.Tools)
	}

	body, err := json.Marshal(oaiReq)
	if err != nil {
		return fmt.Errorf("序列化请求失败: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", p.baseURL+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("创建请求失败: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("API 请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("API 错误 (HTTP %d): %s", resp.StatusCode, string(bodyBytes))
	}

	return p.processSSEStream(resp.Body, callbacks)
}

// processSSEStream 处理 OpenAI SSE 流
func (p *OpenAIProvider) processSSEStream(reader io.Reader, callbacks StreamCallbacks) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 1024*1024), 1024*1024)

	// 追踪工具调用状态
	type toolCallState struct {
		id       string
		name     string
		argsBuf  strings.Builder
	}
	toolCalls := make(map[int]*toolCallState)

	for scanner.Scan() {
		line := scanner.Text()

		if !strings.HasPrefix(line, "data: ") {
			continue
		}

		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			// 流结束，发送所有未完成的工具调用
			for _, tc := range toolCalls {
				if callbacks.OnToolUse != nil {
					inputJSON := json.RawMessage(tc.argsBuf.String())
					callbacks.OnToolUse(tc.id, tc.name, inputJSON)
				}
			}
			break
		}

		var chunk openaiStreamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}

		// 处理 usage（stream_options.include_usage=true 时最后一个 chunk 包含）
		if chunk.Usage != nil && callbacks.OnUsage != nil {
			callbacks.OnUsage(Usage{
				InputTokens:  chunk.Usage.PromptTokens,
				OutputTokens: chunk.Usage.CompletionTokens,
			})
		}

		if len(chunk.Choices) == 0 {
			continue
		}

		choice := chunk.Choices[0]
		delta := choice.Delta

		// 处理文本增量
		if delta.Content != nil && *delta.Content != "" {
			if callbacks.OnText != nil {
				callbacks.OnText(*delta.Content)
			}
		}

		// 处理工具调用增量
		for _, tc := range delta.ToolCalls {
			state, exists := toolCalls[tc.Index]
			if !exists {
				state = &toolCallState{}
				toolCalls[tc.Index] = state
			}

			// 首次出现时设置 id 和 name
			if tc.ID != "" {
				state.id = tc.ID
			}
			if tc.Function.Name != "" {
				state.name = tc.Function.Name
			}

			// 累积 arguments
			if tc.Function.Arguments != "" {
				state.argsBuf.WriteString(tc.Function.Arguments)
				if callbacks.OnToolInput != nil {
					callbacks.OnToolInput(state.id, tc.Function.Arguments)
				}
			}
		}

		// 处理 finish_reason
		if choice.FinishReason != nil {
			reason := *choice.FinishReason

			// 如果是 tool_calls 结束，发送所有工具调用
			if reason == "tool_calls" {
				for _, tc := range toolCalls {
					if callbacks.OnToolUse != nil {
						inputJSON := json.RawMessage(tc.argsBuf.String())
						callbacks.OnToolUse(tc.id, tc.name, inputJSON)
					}
				}
				// 清空，避免 [DONE] 时重复发送
				toolCalls = make(map[int]*toolCallState)
			}

			// 映射 OpenAI finish_reason → 统一格式
			switch reason {
			case "stop":
				if callbacks.OnStop != nil {
					callbacks.OnStop("end_turn")
				}
			case "tool_calls":
				if callbacks.OnStop != nil {
					callbacks.OnStop("tool_use")
				}
			case "length":
				if callbacks.OnStop != nil {
					callbacks.OnStop("max_tokens")
				}
			default:
				if callbacks.OnStop != nil {
					callbacks.OnStop(reason)
				}
			}
		}
	}

	return scanner.Err()
}
