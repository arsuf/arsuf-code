package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/anthropics/arsuf-code/internal/api"
)

// ============================================================================
// 测试 Agent 创建
// ============================================================================

func TestNew(t *testing.T) {
	ag := New(Config{})
	if ag == nil {
		t.Fatal("New 不应返回 nil")
	}
	if len(ag.messages) != 0 {
		t.Error("新 Agent 消息列表应为空")
	}
}

// ============================================================================
// 测试 RunResult
// ============================================================================

func TestRunResult_FinalText(t *testing.T) {
	result := &RunResult{
		Messages: []api.Message{
			{
				Role: "user",
				Content: []api.ContentBlock{
					{Type: "text", Text: "你好"},
				},
			},
			{
				Role: "assistant",
				Content: []api.ContentBlock{
					{Type: "text", Text: "你好！我是 AI 助手。"},
				},
			},
		},
	}

	text := result.FinalText()
	if text != "你好！我是 AI 助手。" {
		t.Errorf("FinalText() = %q, want %q", text, "你好！我是 AI 助手。")
	}
}

func TestRunResult_FinalText_MultipleBlocks(t *testing.T) {
	result := &RunResult{
		Messages: []api.Message{
			{
				Role: "assistant",
				Content: []api.ContentBlock{
					{Type: "text", Text: "第一段"},
					{Type: "tool_use", Name: "Bash"},
					{Type: "text", Text: "第二段"},
				},
			},
		},
	}

	text := result.FinalText()
	if !strings.Contains(text, "第一段") || !strings.Contains(text, "第二段") {
		t.Errorf("FinalText 应包含所有文本块: %q", text)
	}
}

func TestRunResult_FinalText_Empty(t *testing.T) {
	result := &RunResult{
		Messages: []api.Message{},
	}

	text := result.FinalText()
	if text != "" {
		t.Errorf("空消息列表 FinalText 应为空: %q", text)
	}
}

func TestRunResult_FinalText_NoAssistant(t *testing.T) {
	result := &RunResult{
		Messages: []api.Message{
			{
				Role: "user",
				Content: []api.ContentBlock{
					{Type: "text", Text: "你好"},
				},
			},
		},
	}

	text := result.FinalText()
	if text != "" {
		t.Errorf("无 assistant 消息时 FinalText 应为空: %q", text)
	}
}

func TestRunResult_FinalText_LastAssistant(t *testing.T) {
	result := &RunResult{
		Messages: []api.Message{
			{
				Role: "assistant",
				Content: []api.ContentBlock{
					{Type: "text", Text: "第一次回复"},
				},
			},
			{
				Role: "user",
				Content: []api.ContentBlock{
					{Type: "text", Text: "继续"},
				},
			},
			{
				Role: "assistant",
				Content: []api.ContentBlock{
					{Type: "text", Text: "第二次回复"},
				},
			},
		},
	}

	text := result.FinalText()
	if text != "第二次回复" {
		t.Errorf("FinalText 应返回最后一条 assistant 消息: %q", text)
	}
}

func TestRunResult_ToJSON(t *testing.T) {
	result := &RunResult{
		StopReason: "end_turn",
		TotalUsage: api.Usage{InputTokens: 100, OutputTokens: 50},
	}

	jsonStr := result.ToJSON()
	if jsonStr == "" {
		t.Error("ToJSON 不应返回空字符串")
	}

	// 应是有效 JSON
	var parsed map[string]interface{}
	if err := json.Unmarshal([]byte(jsonStr), &parsed); err != nil {
		t.Errorf("ToJSON 输出应为有效 JSON: %v", err)
	}
}

// ============================================================================
// 测试 Agent 消息管理
// ============================================================================

func TestAgent_Reset(t *testing.T) {
	ag := New(Config{})
	ag.messages = append(ag.messages, api.Message{Role: "user"})

	ag.Reset()
	if len(ag.messages) != 0 {
		t.Error("Reset 后消息列表应为空")
	}
}

func TestAgent_AddUserMessage(t *testing.T) {
	ag := New(Config{})
	ag.AddUserMessage("你好")

	if len(ag.messages) != 1 {
		t.Fatalf("消息数量 = %d, want 1", len(ag.messages))
	}
	if ag.messages[0].Role != "user" {
		t.Error("消息 role 应为 user")
	}
	if ag.messages[0].Content[0].Text != "你好" {
		t.Error("消息文本不匹配")
	}
}

func TestAgent_GetSetMessages(t *testing.T) {
	ag := New(Config{})

	messages := []api.Message{
		{Role: "user", Content: []api.ContentBlock{{Type: "text", Text: "msg1"}}},
		{Role: "assistant", Content: []api.ContentBlock{{Type: "text", Text: "msg2"}}},
	}

	ag.SetMessages(messages)
	got := ag.GetMessages()

	if len(got) != 2 {
		t.Errorf("GetMessages 长度 = %d, want 2", len(got))
	}
	if got[0].Content[0].Text != "msg1" {
		t.Error("消息内容不匹配")
	}
}

// ============================================================================
// 测试 buildSystemPrompt
// ============================================================================

func TestBuildSystemPrompt(t *testing.T) {
	ag := New(Config{})
	prompt := ag.buildSystemPrompt()

	if prompt == "" {
		t.Fatal("系统提示词不应为空")
	}

	// 应包含核心身份
	if !strings.Contains(prompt, "Claude") {
		t.Error("系统提示词应包含 Claude 身份")
	}

	// 应包含日期
	if !strings.Contains(prompt, "日期") {
		t.Error("系统提示词应包含日期")
	}

	// 应包含工作目录
	if !strings.Contains(prompt, "工作目录") {
		t.Error("系统提示词应包含工作目录")
	}

	// 应包含核心规则
	if !strings.Contains(prompt, "工具") {
		t.Error("系统提示词应包含工具使用规则")
	}
}

// ============================================================================
// 测试 ForceCompact（无 CompactManager）
// ============================================================================

func TestAgent_ForceCompact_NoManager(t *testing.T) {
	ag := New(Config{})

	_, err := ag.ForceCompact()
	if err == nil {
		t.Error("无 CompactManager 时 ForceCompact 应返回错误")
	}
	if !strings.Contains(err.Error(), "未启用") {
		t.Errorf("错误信息应提及未启用: %v", err)
	}
}

// ============================================================================
// 测试 autoSaveSession（无 SessionManager 时不 panic）
// ============================================================================

func TestAgent_AutoSaveSession_NilManager(t *testing.T) {
	ag := New(Config{})

	// 不应 panic
	ag.autoSaveSession(api.Usage{InputTokens: 100})
}
