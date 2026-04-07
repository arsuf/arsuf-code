package api

import (
	"encoding/json"
	"testing"
)

// ============================================================================
// 测试 ContentBlock MarshalJSON
// ============================================================================

func TestContentBlock_MarshalJSON_Text(t *testing.T) {
	block := ContentBlock{
		Type: "text",
		Text: "hello world",
	}

	data, err := json.Marshal(block)
	if err != nil {
		t.Fatalf("Marshal 失败: %v", err)
	}

	var result map[string]interface{}
	json.Unmarshal(data, &result)

	if result["type"] != "text" {
		t.Errorf("type = %v, want 'text'", result["type"])
	}
	if result["text"] != "hello world" {
		t.Errorf("text = %v, want 'hello world'", result["text"])
	}
	// text 类型不应包含 tool_use_id
	if _, ok := result["tool_use_id"]; ok {
		t.Error("text 类型不应包含 tool_use_id")
	}
}

func TestContentBlock_MarshalJSON_ToolUse(t *testing.T) {
	block := ContentBlock{
		Type:  "tool_use",
		ID:    "tool-123",
		Name:  "Bash",
		Input: json.RawMessage(`{"command":"echo hi"}`),
	}

	data, err := json.Marshal(block)
	if err != nil {
		t.Fatalf("Marshal 失败: %v", err)
	}

	var result map[string]interface{}
	json.Unmarshal(data, &result)

	if result["type"] != "tool_use" {
		t.Errorf("type = %v, want 'tool_use'", result["type"])
	}
	if result["id"] != "tool-123" {
		t.Errorf("id = %v, want 'tool-123'", result["id"])
	}
	if result["name"] != "Bash" {
		t.Errorf("name = %v, want 'Bash'", result["name"])
	}
	// tool_use 不应包含 text
	if _, ok := result["text"]; ok {
		t.Error("tool_use 类型不应包含 text")
	}
}

func TestContentBlock_MarshalJSON_ToolResult(t *testing.T) {
	block := ContentBlock{
		Type:      "tool_result",
		ToolUseID: "tool-123",
		Content:   "执行成功",
		IsError:   false,
	}

	data, err := json.Marshal(block)
	if err != nil {
		t.Fatalf("Marshal 失败: %v", err)
	}

	var result map[string]interface{}
	json.Unmarshal(data, &result)

	if result["type"] != "tool_result" {
		t.Errorf("type = %v, want 'tool_result'", result["type"])
	}
	if result["tool_use_id"] != "tool-123" {
		t.Errorf("tool_use_id = %v, want 'tool-123'", result["tool_use_id"])
	}
	if result["content"] != "执行成功" {
		t.Errorf("content = %v, want '执行成功'", result["content"])
	}
}

func TestContentBlock_MarshalJSON_ToolResult_Error(t *testing.T) {
	block := ContentBlock{
		Type:      "tool_result",
		ToolUseID: "tool-456",
		Content:   "权限被拒绝",
		IsError:   true,
	}

	data, err := json.Marshal(block)
	if err != nil {
		t.Fatalf("Marshal 失败: %v", err)
	}

	var result map[string]interface{}
	json.Unmarshal(data, &result)

	if result["is_error"] != true {
		t.Error("is_error 应为 true")
	}
}

// ============================================================================
// 测试 Message 序列化
// ============================================================================

func TestMessage_MarshalJSON(t *testing.T) {
	msg := Message{
		Role: "user",
		Content: []ContentBlock{
			{Type: "text", Text: "你好"},
		},
	}

	data, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("Marshal 失败: %v", err)
	}

	var result map[string]interface{}
	json.Unmarshal(data, &result)

	if result["role"] != "user" {
		t.Errorf("role = %v, want 'user'", result["role"])
	}

	content, ok := result["content"].([]interface{})
	if !ok || len(content) != 1 {
		t.Fatal("content 应为长度 1 的数组")
	}
}

// ============================================================================
// 测试 CreateRequest 序列化
// ============================================================================

func TestCreateRequest_MarshalJSON(t *testing.T) {
	req := CreateRequest{
		Model:     "claude-sonnet-4-20250514",
		MaxTokens: 16384,
		System:    "你是一个助手",
		Messages: []Message{
			{
				Role: "user",
				Content: []ContentBlock{
					{Type: "text", Text: "你好"},
				},
			},
		},
		Stream: true,
		Tools: []ToolDef{
			{
				Name:        "Bash",
				Description: "执行命令",
				InputSchema: map[string]interface{}{
					"type": "object",
				},
			},
		},
	}

	data, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("Marshal 失败: %v", err)
	}

	var result map[string]interface{}
	json.Unmarshal(data, &result)

	if result["model"] != "claude-sonnet-4-20250514" {
		t.Errorf("model = %v", result["model"])
	}
	if result["system"] != "你是一个助手" {
		t.Errorf("system = %v", result["system"])
	}
	if result["stream"] != true {
		t.Error("stream 应为 true")
	}
}

// ============================================================================
// 测试 Usage
// ============================================================================

func TestUsage_MarshalJSON(t *testing.T) {
	usage := Usage{
		InputTokens:              1000,
		OutputTokens:             500,
		CacheCreationInputTokens: 100,
		CacheReadInputTokens:     200,
	}

	data, err := json.Marshal(usage)
	if err != nil {
		t.Fatalf("Marshal 失败: %v", err)
	}

	var result map[string]interface{}
	json.Unmarshal(data, &result)

	if int(result["input_tokens"].(float64)) != 1000 {
		t.Errorf("input_tokens = %v, want 1000", result["input_tokens"])
	}
	if int(result["output_tokens"].(float64)) != 500 {
		t.Errorf("output_tokens = %v, want 500", result["output_tokens"])
	}
}

func TestUsage_OmitEmpty(t *testing.T) {
	usage := Usage{
		InputTokens:  100,
		OutputTokens: 50,
	}

	data, err := json.Marshal(usage)
	if err != nil {
		t.Fatalf("Marshal 失败: %v", err)
	}

	str := string(data)
	if contains(str, "cache_creation_input_tokens") {
		t.Error("cache_creation_input_tokens 为 0 时应省略")
	}
	if contains(str, "cache_read_input_tokens") {
		t.Error("cache_read_input_tokens 为 0 时应省略")
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && jsonContains(s, substr)
}

func jsonContains(s, key string) bool {
	return len(s) > 0 && len(key) > 0 && findInString(s, key)
}

func findInString(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// ============================================================================
// 测试 ToolDef 序列化
// ============================================================================

func TestToolDef_MarshalJSON(t *testing.T) {
	def := ToolDef{
		Name:        "Read",
		Description: "读取文件",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"file_path": map[string]interface{}{
					"type": "string",
				},
			},
		},
	}

	data, err := json.Marshal(def)
	if err != nil {
		t.Fatalf("Marshal 失败: %v", err)
	}

	var result map[string]interface{}
	json.Unmarshal(data, &result)

	if result["name"] != "Read" {
		t.Errorf("name = %v, want 'Read'", result["name"])
	}
	if result["description"] != "读取文件" {
		t.Errorf("description = %v", result["description"])
	}
}

// ============================================================================
// 测试 Client
// ============================================================================

func TestNewClient_Anthropic(t *testing.T) {
	client := NewClient(ClientConfig{
		Provider: "anthropic",
		APIKey:   "test-key",
		Model:    "claude-sonnet-4-20250514",
	})

	if client == nil {
		t.Fatal("NewClient 不应返回 nil")
	}
	if client.GetModel() != "claude-sonnet-4-20250514" {
		t.Errorf("GetModel() = %q", client.GetModel())
	}
	if client.GetProviderName() != "anthropic" {
		t.Errorf("GetProviderName() = %q", client.GetProviderName())
	}
}

func TestNewClient_OpenAI(t *testing.T) {
	client := NewClient(ClientConfig{
		Provider: "openai",
		APIKey:   "test-key",
		Model:    "gpt-4o",
	})

	if client == nil {
		t.Fatal("NewClient 不应返回 nil")
	}
	if client.GetModel() != "gpt-4o" {
		t.Errorf("GetModel() = %q", client.GetModel())
	}
	if client.GetProviderName() != "openai" {
		t.Errorf("GetProviderName() = %q", client.GetProviderName())
	}
}

// ============================================================================
// 测试 ContentBlock 各类型的隔离性
// ============================================================================

func TestContentBlock_TypeIsolation(t *testing.T) {
	// text 类型不应泄漏 tool_use 字段
	textBlock := ContentBlock{Type: "text", Text: "hello", ID: "should-not-appear"}
	data, _ := json.Marshal(textBlock)
	str := string(data)
	if findInString(str, "should-not-appear") {
		t.Error("text 类型序列化不应包含 ID 字段")
	}

	// tool_use 类型不应泄漏 text 字段
	toolBlock := ContentBlock{Type: "tool_use", ID: "t1", Name: "Bash", Input: json.RawMessage(`{}`), Text: "should-not-appear"}
	data, _ = json.Marshal(toolBlock)
	str = string(data)
	if findInString(str, "should-not-appear") {
		t.Error("tool_use 类型序列化不应包含 Text 字段")
	}

	// tool_result 类型不应泄漏 text 字段
	resultBlock := ContentBlock{Type: "tool_result", ToolUseID: "t1", Content: "ok", Text: "should-not-appear"}
	data, _ = json.Marshal(resultBlock)
	str = string(data)
	if findInString(str, "should-not-appear") {
		t.Error("tool_result 类型序列化不应包含 Text 字段")
	}
}
