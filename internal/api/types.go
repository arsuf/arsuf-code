package api

import (
	"encoding/json"
)

// ============================================================================
// 统一消息类型（Provider 无关）
// ============================================================================

// Message 消息
type Message struct {
	Role    string         `json:"role"`
	Content []ContentBlock `json:"content"`
}

// ContentBlock 内容块
type ContentBlock struct {
	Type  string `json:"type"`
	Text  string `json:"text,omitempty"`
	ID    string `json:"id,omitempty"`
	Name  string `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`

	// tool_result 字段
	ToolUseID string      `json:"tool_use_id,omitempty"`
	Content   interface{} `json:"content,omitempty"`
	IsError   bool        `json:"is_error,omitempty"`
}

// MarshalJSON 自定义序列化，避免 Content 字段冲突
func (cb ContentBlock) MarshalJSON() ([]byte, error) {
	switch cb.Type {
	case "tool_result":
		return json.Marshal(struct {
			Type      string      `json:"type"`
			ToolUseID string      `json:"tool_use_id"`
			Content   interface{} `json:"content,omitempty"`
			IsError   bool        `json:"is_error,omitempty"`
		}{
			Type:      cb.Type,
			ToolUseID: cb.ToolUseID,
			Content:   cb.Content,
			IsError:   cb.IsError,
		})
	case "tool_use":
		return json.Marshal(struct {
			Type  string          `json:"type"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}{
			Type:  cb.Type,
			ID:    cb.ID,
			Name:  cb.Name,
			Input: cb.Input,
		})
	default:
		return json.Marshal(struct {
			Type string `json:"type"`
			Text string `json:"text,omitempty"`
		}{
			Type: cb.Type,
			Text: cb.Text,
		})
	}
}

// CreateRequest 创建消息请求（统一格式）
type CreateRequest struct {
	Model     string    `json:"model"`
	MaxTokens int       `json:"max_tokens"`
	System    string    `json:"system,omitempty"`
	Messages  []Message `json:"messages"`
	Stream    bool      `json:"stream"`
	Tools     []ToolDef `json:"tools,omitempty"`
}

// ToolDef 工具定义（发送给 API）
type ToolDef struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	InputSchema map[string]interface{} `json:"input_schema"`
}

// Usage token 使用量
type Usage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens,omitempty"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens,omitempty"`
}

// StreamCallbacks 流式回调
type StreamCallbacks struct {
	OnText      func(text string)                             // 文本增量
	OnToolUse   func(id, name string, input json.RawMessage)  // 工具调用完成
	OnToolInput func(id string, partialJSON string)           // 工具输入增量
	OnStop      func(reason string)                           // 停止
	OnUsage     func(usage Usage)                             // 使用量
	OnError     func(err error)                               // 错误
}
