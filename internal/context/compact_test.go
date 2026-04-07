package context

import (
	"context"
	"strings"
	"testing"

	"github.com/anthropics/arsuf-code/internal/api"
)

// ============================================================================
// 辅助函数
// ============================================================================

// makeToolResultMsg 创建包含 tool_result 的用户消息
func makeToolResultMsg(toolUseID, content string, isError bool) api.Message {
	return api.Message{
		Role: "user",
		Content: []api.ContentBlock{
			{
				Type:      "tool_result",
				ToolUseID: toolUseID,
				Content:   content,
				IsError:   isError,
			},
		},
	}
}

// makeTextMsg 创建文本消息
func makeTextMsg(role, text string) api.Message {
	return api.Message{
		Role: role,
		Content: []api.ContentBlock{
			{Type: "text", Text: text},
		},
	}
}

// makeLongString 生成指定长度的字符串
func makeLongString(length int) string {
	return strings.Repeat("a", length)
}

// ============================================================================
// 测试 DefaultCompactConfig
// ============================================================================

func TestDefaultCompactConfig(t *testing.T) {
	cfg := DefaultCompactConfig()

	if cfg.MaxContextTokens != 100000 {
		t.Errorf("MaxContextTokens = %d, want 100000", cfg.MaxContextTokens)
	}
	if cfg.ToolResultMaxLen != 30000 {
		t.Errorf("ToolResultMaxLen = %d, want 30000", cfg.ToolResultMaxLen)
	}
	if cfg.MicrocompactThreshold != 6 {
		t.Errorf("MicrocompactThreshold = %d, want 6", cfg.MicrocompactThreshold)
	}
	if cfg.Client != nil {
		t.Error("Client should be nil by default")
	}
	if cfg.Verbose {
		t.Error("Verbose should be false by default")
	}
}

// ============================================================================
// 测试 NeedsCompact / UpdateTokenCount
// ============================================================================

func TestNeedsCompact(t *testing.T) {
	cm := NewCompactManager(CompactConfig{
		MaxContextTokens: 1000,
	})

	// 初始状态不需要压缩
	if cm.NeedsCompact() {
		t.Error("初始状态不应需要压缩")
	}

	// 未超限
	cm.UpdateTokenCount(500)
	if cm.NeedsCompact() {
		t.Error("500 tokens 不应触发压缩 (阈值 1000)")
	}

	// 刚好等于阈值
	cm.UpdateTokenCount(1000)
	if cm.NeedsCompact() {
		t.Error("等于阈值不应触发压缩")
	}

	// 超过阈值
	cm.UpdateTokenCount(1001)
	if !cm.NeedsCompact() {
		t.Error("1001 tokens 应触发压缩 (阈值 1000)")
	}

	// 获取 token 数
	if cm.GetLastInputTokens() != 1001 {
		t.Errorf("GetLastInputTokens() = %d, want 1001", cm.GetLastInputTokens())
	}
}

// ============================================================================
// 测试 Microcompact
// ============================================================================

func TestMicrocompact_ShortMessages_NoChange(t *testing.T) {
	cm := NewCompactManager(CompactConfig{
		MicrocompactThreshold: 6,
	})

	// 少于阈值的消息不应被压缩
	messages := []api.Message{
		makeTextMsg("user", "你好"),
		makeTextMsg("assistant", "你好！"),
		makeToolResultMsg("tool-1", "短内容", false),
	}

	result := cm.Microcompact(messages)
	if len(result) != len(messages) {
		t.Errorf("消息数量变化: %d → %d", len(messages), len(result))
	}
}

func TestMicrocompact_LongToolResult_Compressed(t *testing.T) {
	cm := NewCompactManager(CompactConfig{
		MicrocompactThreshold: 2,
	})

	longContent := makeLongString(500) // 超过 200 字符阈值

	messages := []api.Message{
		makeTextMsg("user", "请读取文件"),
		makeTextMsg("assistant", "好的"),
		makeToolResultMsg("tool-1", longContent, false), // 这条在 cutoff 之前，应被压缩
		makeTextMsg("user", "继续"),                       // 最近 2 条
		makeTextMsg("assistant", "好的"),                   // 最近 2 条
	}

	result := cm.Microcompact(messages)

	// 检查第 3 条消息（tool_result）是否被压缩
	toolResultContent, ok := result[2].Content[0].Content.(string)
	if !ok {
		t.Fatal("tool_result Content 应为 string 类型")
	}

	if !strings.Contains(toolResultContent, "已压缩") {
		t.Error("超过 200 字符的旧 tool_result 应被压缩")
	}

	if strings.Contains(toolResultContent, longContent) {
		t.Error("压缩后不应包含完整原始内容")
	}
}

func TestMicrocompact_ShortToolResult_NotCompressed(t *testing.T) {
	cm := NewCompactManager(CompactConfig{
		MicrocompactThreshold: 2,
	})

	shortContent := "OK" // 少于 200 字符

	messages := []api.Message{
		makeTextMsg("user", "请读取文件"),
		makeTextMsg("assistant", "好的"),
		makeToolResultMsg("tool-1", shortContent, false), // 短内容不压缩
		makeTextMsg("user", "继续"),
		makeTextMsg("assistant", "好的"),
	}

	result := cm.Microcompact(messages)

	toolResultContent, ok := result[2].Content[0].Content.(string)
	if !ok {
		t.Fatal("tool_result Content 应为 string 类型")
	}

	if toolResultContent != shortContent {
		t.Errorf("短 tool_result 不应被压缩: got %q, want %q", toolResultContent, shortContent)
	}
}

func TestMicrocompact_RecentMessages_Preserved(t *testing.T) {
	cm := NewCompactManager(CompactConfig{
		MicrocompactThreshold: 4,
	})

	longContent := makeLongString(500)

	messages := []api.Message{
		makeTextMsg("user", "旧消息"),
		makeTextMsg("assistant", "旧回复"),
		makeToolResultMsg("tool-old", longContent, false),
		makeTextMsg("user", "新消息 1"),                       // 最近 4 条
		makeTextMsg("assistant", "新回复 1"),                   // 最近 4 条
		makeToolResultMsg("tool-new", longContent, false), // 最近 4 条，不应被压缩
		makeTextMsg("user", "新消息 2"),                       // 最近 4 条
	}

	result := cm.Microcompact(messages)

	// 旧的 tool_result (index 2) 应被压缩
	oldContent, _ := result[2].Content[0].Content.(string)
	if !strings.Contains(oldContent, "已压缩") {
		t.Error("旧 tool_result 应被压缩")
	}

	// 新的 tool_result (index 5) 在最近 4 条内，不应被压缩
	newContent, _ := result[5].Content[0].Content.(string)
	if newContent != longContent {
		t.Error("最近的 tool_result 不应被压缩")
	}
}

func TestMicrocompact_AssistantMessages_Untouched(t *testing.T) {
	cm := NewCompactManager(CompactConfig{
		MicrocompactThreshold: 2,
	})

	messages := []api.Message{
		makeTextMsg("user", "你好"),
		makeTextMsg("assistant", "这是一段很长的回复" + makeLongString(500)),
		makeTextMsg("user", "继续"),
		makeTextMsg("assistant", "好的"),
	}

	result := cm.Microcompact(messages)

	// assistant 消息不应被修改
	if result[1].Content[0].Text != messages[1].Content[0].Text {
		t.Error("assistant 消息不应被 Microcompact 修改")
	}
}

// ============================================================================
// 测试 ApplyToolResultBudget
// ============================================================================

func TestApplyToolResultBudget_ShortContent_NoChange(t *testing.T) {
	cm := NewCompactManager(CompactConfig{
		ToolResultMaxLen: 100,
	})

	messages := []api.Message{
		makeToolResultMsg("tool-1", "短内容", false),
	}

	result := cm.ApplyToolResultBudget(messages)
	content, _ := result[0].Content[0].Content.(string)
	if content != "短内容" {
		t.Errorf("短内容不应被截断: got %q", content)
	}
}

func TestApplyToolResultBudget_LongContent_Truncated(t *testing.T) {
	cm := NewCompactManager(CompactConfig{
		ToolResultMaxLen: 100,
	})

	longContent := makeLongString(500)
	messages := []api.Message{
		makeToolResultMsg("tool-1", longContent, false),
	}

	result := cm.ApplyToolResultBudget(messages)
	content, _ := result[0].Content[0].Content.(string)

	if len(content) >= len(longContent) {
		t.Error("超长内容应被截断")
	}

	if !strings.Contains(content, "内容已截断") {
		t.Error("截断后应包含截断标记")
	}

	if !strings.Contains(content, "原始 500 字符") {
		t.Error("截断标记应包含原始长度信息")
	}
}

func TestApplyToolResultBudget_ZeroMaxLen_NoChange(t *testing.T) {
	cm := NewCompactManager(CompactConfig{
		ToolResultMaxLen: 0, // 禁用
	})

	longContent := makeLongString(500)
	messages := []api.Message{
		makeToolResultMsg("tool-1", longContent, false),
	}

	result := cm.ApplyToolResultBudget(messages)
	content, _ := result[0].Content[0].Content.(string)
	if content != longContent {
		t.Error("ToolResultMaxLen=0 时不应截断")
	}
}

func TestApplyToolResultBudget_PreservesHeadAndTail(t *testing.T) {
	cm := NewCompactManager(CompactConfig{
		ToolResultMaxLen: 90,
	})

	// 构造一个有明确头尾标记的内容
	head := "HEAD_MARKER_" + strings.Repeat("x", 50)
	tail := strings.Repeat("y", 50) + "_TAIL_MARKER"
	content := head + strings.Repeat("z", 200) + tail

	messages := []api.Message{
		makeToolResultMsg("tool-1", content, false),
	}

	result := cm.ApplyToolResultBudget(messages)
	truncated, _ := result[0].Content[0].Content.(string)

	if !strings.HasPrefix(truncated, "HEAD_MARKER_") {
		t.Error("截断后应保留头部内容")
	}
	if !strings.HasSuffix(truncated, "_TAIL_MARKER") {
		t.Error("截断后应保留尾部内容")
	}
}

// ============================================================================
// 测试 estimateTokens
// ============================================================================

func TestEstimateTokens_EmptyMessages(t *testing.T) {
	tokens := estimateTokens(nil)
	if tokens != 0 {
		t.Errorf("空消息列表应返回 0 tokens, got %d", tokens)
	}
}

func TestEstimateTokens_TextMessages(t *testing.T) {
	messages := []api.Message{
		makeTextMsg("user", strings.Repeat("a", 300)), // 300 字符 ≈ 100 tokens
	}

	tokens := estimateTokens(messages)
	if tokens != 100 {
		t.Errorf("300 字符应估算为 100 tokens (300/3), got %d", tokens)
	}
}

func TestEstimateTokens_MixedContent(t *testing.T) {
	messages := []api.Message{
		makeTextMsg("user", strings.Repeat("a", 150)),
		makeToolResultMsg("tool-1", strings.Repeat("b", 150), false),
	}

	tokens := estimateTokens(messages)
	// 150 + 150 = 300 字符 / 3 = 100 tokens
	if tokens != 100 {
		t.Errorf("300 字符应估算为 100 tokens, got %d", tokens)
	}
}

// ============================================================================
// 测试 CompactIfNeeded（不触发 Auto Compact 的场景）
// ============================================================================

func TestCompactIfNeeded_NotNeeded(t *testing.T) {
	cm := NewCompactManager(CompactConfig{
		MaxContextTokens: 100000,
	})

	// 未超限，不应压缩
	cm.UpdateTokenCount(5000)

	messages := []api.Message{
		makeTextMsg("user", "你好"),
		makeTextMsg("assistant", "你好！"),
	}

	result, compactResult, err := cm.CompactIfNeeded(context.Background(), messages, "system")
	if err != nil {
		t.Fatalf("不应返回错误: %v", err)
	}
	if compactResult != nil {
		t.Error("未超限时不应返回压缩结果")
	}
	if len(result) != len(messages) {
		t.Error("未超限时消息不应变化")
	}
}

func TestCompactIfNeeded_MicrocompactAndBudget(t *testing.T) {
	cm := NewCompactManager(CompactConfig{
		MaxContextTokens:      10, // 低阈值触发压缩
		ToolResultMaxLen:      50,
		MicrocompactThreshold: 2,
	})

	// 模拟超限
	cm.UpdateTokenCount(20)

	longContent := makeLongString(300)
	messages := []api.Message{
		makeTextMsg("user", "旧消息"),
		makeTextMsg("assistant", "旧回复"),
		makeToolResultMsg("tool-1", longContent, false),
		makeTextMsg("user", "新消息"),
		makeTextMsg("assistant", "新回复"),
	}

	// 没有 Client，Auto Compact 会失败，但前两层应该生效
	result, compactResult, err := cm.CompactIfNeeded(context.Background(), messages, "system")
	if err != nil {
		t.Fatalf("不应返回错误: %v", err)
	}

	if compactResult == nil {
		t.Fatal("应返回压缩结果")
	}

	// 检查旧的 tool_result 是否被 Microcompact 处理
	toolContent, _ := result[2].Content[0].Content.(string)
	if toolContent == longContent {
		t.Error("旧 tool_result 应被 Microcompact 压缩")
	}

	t.Logf("压缩策略: %s", compactResult.Strategy)
}

// ============================================================================
// 测试 AutoCompact（无 Client 时应报错）
// ============================================================================

func TestAutoCompact_NoClient_Error(t *testing.T) {
	cm := NewCompactManager(CompactConfig{})

	messages := []api.Message{
		makeTextMsg("user", "你好"),
	}

	_, err := cm.AutoCompact(context.Background(), messages, "system")
	if err == nil {
		t.Error("没有 Client 时 AutoCompact 应返回错误")
	}
	if !strings.Contains(err.Error(), "API Client") {
		t.Errorf("错误信息应提及 API Client: %v", err)
	}
}

// ============================================================================
// 测试 ForceCompact（无 Client 时应报错）
// ============================================================================

func TestForceCompact_NoClient_Error(t *testing.T) {
	cm := NewCompactManager(CompactConfig{
		MicrocompactThreshold: 2,
		ToolResultMaxLen:      100,
	})

	messages := []api.Message{
		makeTextMsg("user", "你好"),
		makeTextMsg("assistant", "你好！"),
	}

	_, _, err := cm.ForceCompact(context.Background(), messages, "system")
	if err == nil {
		t.Error("没有 Client 时 ForceCompact 应返回错误")
	}
}

// ============================================================================
// 测试 buildSummaryPrompt
// ============================================================================

func TestBuildSummaryPrompt(t *testing.T) {
	messages := []api.Message{
		makeTextMsg("user", "请帮我写一个 Hello World"),
		makeTextMsg("assistant", "好的，我来帮你写"),
		{
			Role: "assistant",
			Content: []api.ContentBlock{
				{Type: "tool_use", Name: "Write"},
			},
		},
		makeToolResultMsg("tool-1", "文件已写入", false),
		makeToolResultMsg("tool-2", "执行出错了", true),
	}

	prompt := buildSummaryPrompt(messages)

	// 应包含用户消息
	if !strings.Contains(prompt, "Hello World") {
		t.Error("摘要提示词应包含用户消息内容")
	}

	// 应包含工具调用
	if !strings.Contains(prompt, "调用工具") {
		t.Error("摘要提示词应包含工具调用信息")
	}

	// 应包含工具结果
	if !strings.Contains(prompt, "工具结果") {
		t.Error("摘要提示词应包含工具结果")
	}

	// 应包含工具错误
	if !strings.Contains(prompt, "工具错误") {
		t.Error("摘要提示词应包含工具错误")
	}

	// 应包含摘要要求
	if !strings.Contains(prompt, "主要目标") {
		t.Error("摘要提示词应包含摘要要求")
	}
}

// ============================================================================
// 测试 truncateForSummary
// ============================================================================

func TestTruncateForSummary(t *testing.T) {
	// 短文本不截断
	short := "hello"
	if truncateForSummary(short, 10) != short {
		t.Error("短文本不应被截断")
	}

	// 长文本截断
	long := strings.Repeat("a", 100)
	result := truncateForSummary(long, 10)
	if len(result) != 13 { // 10 + "..."
		t.Errorf("截断后长度应为 13, got %d", len(result))
	}
	if !strings.HasSuffix(result, "...") {
		t.Error("截断后应以 ... 结尾")
	}
}

// ============================================================================
// 测试 microcompactToolResult 内部函数
// ============================================================================

func TestMicrocompactToolResult_ShortContent(t *testing.T) {
	block := api.ContentBlock{
		Type:      "tool_result",
		ToolUseID: "tool-1",
		Content:   "OK",
	}

	result := microcompactToolResult(block)
	if result != "OK" {
		t.Errorf("短内容不应被压缩: got %q", result)
	}
}

func TestMicrocompactToolResult_LongContent(t *testing.T) {
	longContent := makeLongString(500)
	block := api.ContentBlock{
		Type:      "tool_result",
		ToolUseID: "tool-1",
		Content:   longContent,
	}

	result := microcompactToolResult(block)

	if len(result) >= len(longContent) {
		t.Error("长内容应被压缩")
	}

	// 应包含前 100 字符
	if !strings.HasPrefix(result, longContent[:100]) {
		t.Error("压缩结果应保留前 100 字符")
	}

	// 应包含后 50 字符
	if !strings.HasSuffix(result, longContent[len(longContent)-50:]) {
		t.Error("压缩结果应保留后 50 字符")
	}

	// 应包含原始长度信息
	if !strings.Contains(result, "500") {
		t.Error("压缩结果应包含原始长度")
	}
}

// ============================================================================
// 测试边界情况
// ============================================================================

func TestMicrocompact_EmptyMessages(t *testing.T) {
	cm := NewCompactManager(CompactConfig{
		MicrocompactThreshold: 6,
	})

	result := cm.Microcompact(nil)
	if result != nil {
		t.Error("空消息列表应返回 nil")
	}
}

func TestApplyToolResultBudget_EmptyMessages(t *testing.T) {
	cm := NewCompactManager(CompactConfig{
		ToolResultMaxLen: 100,
	})

	result := cm.ApplyToolResultBudget(nil)
	if len(result) != 0 {
		t.Error("空消息列表应返回空列表")
	}
}

func TestMicrocompact_ExactThreshold(t *testing.T) {
	cm := NewCompactManager(CompactConfig{
		MicrocompactThreshold: 3,
	})

	// 刚好等于阈值
	messages := []api.Message{
		makeToolResultMsg("tool-1", makeLongString(500), false),
		makeTextMsg("user", "消息2"),
		makeTextMsg("assistant", "消息3"),
	}

	result := cm.Microcompact(messages)
	// 等于阈值时不应压缩
	content, _ := result[0].Content[0].Content.(string)
	if content != makeLongString(500) {
		t.Error("消息数等于阈值时不应压缩")
	}
}
