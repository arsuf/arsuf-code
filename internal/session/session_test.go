package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/arsuf-code/internal/api"
)

// ============================================================================
// 辅助函数
// ============================================================================

// newTestManager 创建使用临时目录的测试管理器
func newTestManager(t *testing.T) *Manager {
	t.Helper()
	tmpDir := t.TempDir()
	sessionsDir := filepath.Join(tmpDir, "sessions")
	if err := os.MkdirAll(sessionsDir, 0755); err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	return &Manager{
		sessionsDir: sessionsDir,
	}
}

// makeTestMessages 创建测试消息
func makeTestMessages(count int) []api.Message {
	messages := make([]api.Message, 0, count)
	for i := 0; i < count; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		messages = append(messages, api.Message{
			Role: role,
			Content: []api.ContentBlock{
				{Type: "text", Text: "测试消息 " + string(rune('A'+i))},
			},
		})
	}
	return messages
}

// ============================================================================
// 测试 NewManager
// ============================================================================

func TestNewManager(t *testing.T) {
	mgr, err := NewManager()
	if err != nil {
		t.Fatalf("NewManager 失败: %v", err)
	}

	// 检查目录是否存在
	if _, err := os.Stat(mgr.sessionsDir); os.IsNotExist(err) {
		t.Error("会话目录应已创建")
	}

	// 检查路径包含 .arsuf/sessions
	if !strings.Contains(mgr.sessionsDir, ".arsuf") {
		t.Error("会话目录应在 .arsuf 下")
	}
	if !strings.HasSuffix(mgr.sessionsDir, "sessions") {
		t.Error("会话目录应以 sessions 结尾")
	}

	// 初始状态无当前会话
	if mgr.GetCurrent() != nil {
		t.Error("初始状态不应有当前会话")
	}
}

// ============================================================================
// 测试 NewSession
// ============================================================================

func TestNewSession(t *testing.T) {
	mgr := newTestManager(t)

	s := mgr.NewSession("gpt-4o", "openai")

	if s == nil {
		t.Fatal("NewSession 不应返回 nil")
	}

	// 检查 ID 格式（YYYYMMDD-HHMMSS）
	if len(s.ID) != 15 { // 20060102-150405
		t.Errorf("会话 ID 格式不正确: %q (长度 %d)", s.ID, len(s.ID))
	}

	if s.Model != "gpt-4o" {
		t.Errorf("Model = %q, want %q", s.Model, "gpt-4o")
	}

	if s.Provider != "openai" {
		t.Errorf("Provider = %q, want %q", s.Provider, "openai")
	}

	if s.WorkDir == "" {
		t.Error("WorkDir 不应为空")
	}

	if s.CreatedAt.IsZero() {
		t.Error("CreatedAt 不应为零值")
	}

	if len(s.Messages) != 0 {
		t.Error("新会话消息列表应为空")
	}

	// 应设为当前会话
	if mgr.GetCurrent() != s {
		t.Error("新会话应设为当前会话")
	}
}

// ============================================================================
// 测试 UpdateMessages
// ============================================================================

func TestUpdateMessages(t *testing.T) {
	mgr := newTestManager(t)
	s := mgr.NewSession("claude-3", "anthropic")

	messages := makeTestMessages(4)
	usage := api.Usage{InputTokens: 100, OutputTokens: 50}

	mgr.UpdateMessages(messages, usage)

	if s.MessageCount != 4 {
		t.Errorf("MessageCount = %d, want 4", s.MessageCount)
	}

	if s.TotalUsage.InputTokens != 100 {
		t.Errorf("InputTokens = %d, want 100", s.TotalUsage.InputTokens)
	}

	if s.TotalUsage.OutputTokens != 50 {
		t.Errorf("OutputTokens = %d, want 50", s.TotalUsage.OutputTokens)
	}

	// 累加 usage
	mgr.UpdateMessages(messages, api.Usage{InputTokens: 200, OutputTokens: 100})
	if s.TotalUsage.InputTokens != 300 {
		t.Errorf("累加后 InputTokens = %d, want 300", s.TotalUsage.InputTokens)
	}
}

func TestUpdateMessages_Summary(t *testing.T) {
	mgr := newTestManager(t)
	mgr.NewSession("claude-3", "anthropic")

	messages := []api.Message{
		{
			Role: "user",
			Content: []api.ContentBlock{
				{Type: "text", Text: "请帮我写一个 Go 程序"},
			},
		},
		{
			Role: "assistant",
			Content: []api.ContentBlock{
				{Type: "text", Text: "好的"},
			},
		},
	}

	mgr.UpdateMessages(messages, api.Usage{})

	s := mgr.GetCurrent()
	if s.Summary != "请帮我写一个 Go 程序" {
		t.Errorf("Summary = %q, want %q", s.Summary, "请帮我写一个 Go 程序")
	}
}

func TestUpdateMessages_LongSummary_Truncated(t *testing.T) {
	mgr := newTestManager(t)
	mgr.NewSession("claude-3", "anthropic")

	longText := strings.Repeat("测试", 100) // 200 个中文字符 = 600 bytes
	messages := []api.Message{
		{
			Role: "user",
			Content: []api.ContentBlock{
				{Type: "text", Text: longText},
			},
		},
	}

	mgr.UpdateMessages(messages, api.Usage{})

	s := mgr.GetCurrent()
	if len(s.Summary) > 110 { // 100 + "..."
		t.Errorf("Summary 应被截断: 长度 %d", len(s.Summary))
	}
	if !strings.HasSuffix(s.Summary, "...") {
		t.Error("截断的 Summary 应以 ... 结尾")
	}
}

func TestUpdateMessages_NilCurrent(t *testing.T) {
	mgr := newTestManager(t)
	// 不创建会话，直接更新
	mgr.UpdateMessages(makeTestMessages(2), api.Usage{InputTokens: 100})
	// 不应 panic
}

func TestUpdateMessages_SkipsToolResultForSummary(t *testing.T) {
	mgr := newTestManager(t)
	mgr.NewSession("claude-3", "anthropic")

	messages := []api.Message{
		{
			Role: "user",
			Content: []api.ContentBlock{
				{Type: "tool_result", ToolUseID: "t1", Content: "工具结果"},
			},
		},
		{
			Role: "user",
			Content: []api.ContentBlock{
				{Type: "text", Text: "真正的用户消息"},
			},
		},
	}

	mgr.UpdateMessages(messages, api.Usage{})

	s := mgr.GetCurrent()
	// 第一条 user 消息只有 tool_result，没有 text，应跳过
	// Summary 应为空（因为第一条 user 消息没有 text block）
	// 注意：当前实现只检查第一条 user 消息
	if s.Summary == "工具结果" {
		t.Error("Summary 不应取 tool_result 的内容")
	}
}

// ============================================================================
// 测试 Save / Load
// ============================================================================

func TestSaveAndLoad(t *testing.T) {
	mgr := newTestManager(t)
	s := mgr.NewSession("gpt-4o", "openai")

	messages := makeTestMessages(4)
	mgr.UpdateMessages(messages, api.Usage{InputTokens: 500, OutputTokens: 200})

	// 保存
	if err := mgr.Save(); err != nil {
		t.Fatalf("Save 失败: %v", err)
	}

	// 检查文件是否存在
	filePath := filepath.Join(mgr.sessionsDir, s.ID+".json")
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		t.Fatal("会话文件应已创建")
	}

	// 加载
	loaded, err := mgr.Load(s.ID)
	if err != nil {
		t.Fatalf("Load 失败: %v", err)
	}

	if loaded.ID != s.ID {
		t.Errorf("ID = %q, want %q", loaded.ID, s.ID)
	}
	if loaded.Model != "gpt-4o" {
		t.Errorf("Model = %q, want %q", loaded.Model, "gpt-4o")
	}
	if loaded.Provider != "openai" {
		t.Errorf("Provider = %q, want %q", loaded.Provider, "openai")
	}
	if loaded.MessageCount != 4 {
		t.Errorf("MessageCount = %d, want 4", loaded.MessageCount)
	}
	if loaded.TotalUsage.InputTokens != 500 {
		t.Errorf("InputTokens = %d, want 500", loaded.TotalUsage.InputTokens)
	}
	if len(loaded.Messages) != 4 {
		t.Errorf("Messages 长度 = %d, want 4", len(loaded.Messages))
	}
}

func TestSave_NoCurrent_Error(t *testing.T) {
	mgr := newTestManager(t)

	err := mgr.Save()
	if err == nil {
		t.Error("没有当前会话时 Save 应返回错误")
	}
	if !strings.Contains(err.Error(), "没有活跃的会话") {
		t.Errorf("错误信息不正确: %v", err)
	}
}

func TestLoad_NotFound_Error(t *testing.T) {
	mgr := newTestManager(t)

	_, err := mgr.Load("nonexistent")
	if err == nil {
		t.Error("加载不存在的会话应返回错误")
	}
}

// ============================================================================
// 测试 Resume
// ============================================================================

func TestResume(t *testing.T) {
	mgr := newTestManager(t)

	// 创建并保存一个会话
	s := mgr.NewSession("claude-3", "anthropic")
	messages := makeTestMessages(6)
	mgr.UpdateMessages(messages, api.Usage{InputTokens: 1000})
	if err := mgr.Save(); err != nil {
		t.Fatalf("Save 失败: %v", err)
	}

	// 创建新会话（模拟新启动）
	mgr.NewSession("gpt-4o", "openai")

	// 恢复旧会话
	resumed, err := mgr.Resume(s.ID)
	if err != nil {
		t.Fatalf("Resume 失败: %v", err)
	}

	if resumed.ID != s.ID {
		t.Errorf("恢复的会话 ID = %q, want %q", resumed.ID, s.ID)
	}
	if len(resumed.Messages) != 6 {
		t.Errorf("恢复的消息数 = %d, want 6", len(resumed.Messages))
	}

	// 应设为当前会话
	if mgr.GetCurrent().ID != s.ID {
		t.Error("恢复后应设为当前会话")
	}
}

func TestResume_NotFound_Error(t *testing.T) {
	mgr := newTestManager(t)

	_, err := mgr.Resume("nonexistent")
	if err == nil {
		t.Error("恢复不存在的会话应返回错误")
	}
}

// ============================================================================
// 测试 ResumeLatest
// ============================================================================

func TestResumeLatest(t *testing.T) {
	mgr := newTestManager(t)

	// 创建多个会话
	s1 := mgr.NewSession("model-1", "anthropic")
	s1.UpdatedAt = time.Now().Add(-2 * time.Hour)
	mgr.UpdateMessages(makeTestMessages(2), api.Usage{})
	if err := mgr.Save(); err != nil {
		t.Fatalf("Save s1 失败: %v", err)
	}

	// 等一下确保时间戳不同
	time.Sleep(10 * time.Millisecond)

	s2 := mgr.NewSession("model-2", "openai")
	mgr.UpdateMessages(makeTestMessages(4), api.Usage{})
	if err := mgr.Save(); err != nil {
		t.Fatalf("Save s2 失败: %v", err)
	}

	// 恢复最新的
	latest, err := mgr.ResumeLatest()
	if err != nil {
		t.Fatalf("ResumeLatest 失败: %v", err)
	}

	if latest.ID != s2.ID {
		t.Errorf("最新会话 ID = %q, want %q", latest.ID, s2.ID)
	}
}

func TestResumeLatest_NoSessions_Error(t *testing.T) {
	mgr := newTestManager(t)

	_, err := mgr.ResumeLatest()
	if err == nil {
		t.Error("没有会话时 ResumeLatest 应返回错误")
	}
	if !strings.Contains(err.Error(), "没有可恢复的会话") {
		t.Errorf("错误信息不正确: %v", err)
	}
}

// ============================================================================
// 测试 List
// ============================================================================

func TestList_Empty(t *testing.T) {
	mgr := newTestManager(t)

	sessions, err := mgr.List()
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if len(sessions) != 0 {
		t.Errorf("空目录应返回空列表, got %d", len(sessions))
	}
}

func TestList_MultipleSessions(t *testing.T) {
	mgr := newTestManager(t)

	// 手动创建 3 个不同 ID 的会话，避免秒级时间戳冲突
	for i := 0; i < 3; i++ {
		s := &Session{
			ID:        fmt.Sprintf("20260403-10000%d", i),
			CreatedAt: time.Now().Add(time.Duration(i) * time.Minute),
			UpdatedAt: time.Now().Add(time.Duration(i) * time.Minute),
			WorkDir:   "/tmp",
			Model:     "model",
			Provider:  "anthropic",
			Messages:  makeTestMessages(2 * (i + 1)),
		}
		s.MessageCount = len(s.Messages)
		mgr.SetCurrent(s)
		if err := mgr.Save(); err != nil {
			t.Fatalf("Save 失败: %v", err)
		}
	}

	sessions, err := mgr.List()
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}

	if len(sessions) != 3 {
		t.Errorf("应有 3 个会话, got %d", len(sessions))
	}

	// 应按更新时间倒序
	for i := 1; i < len(sessions); i++ {
		if sessions[i].UpdatedAt.After(sessions[i-1].UpdatedAt) {
			t.Error("会话列表应按更新时间倒序排列")
		}
	}
}

func TestList_IgnoresNonJSON(t *testing.T) {
	mgr := newTestManager(t)

	// 创建一个非 JSON 文件
	nonJSONPath := filepath.Join(mgr.sessionsDir, "readme.txt")
	os.WriteFile(nonJSONPath, []byte("not a session"), 0644)

	// 创建一个无效 JSON 文件
	invalidPath := filepath.Join(mgr.sessionsDir, "invalid.json")
	os.WriteFile(invalidPath, []byte("{invalid json}"), 0644)

	// 创建一个有效会话
	mgr.NewSession("model", "anthropic")
	mgr.UpdateMessages(makeTestMessages(2), api.Usage{})
	mgr.Save()

	sessions, err := mgr.List()
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}

	// 应只返回有效的会话
	if len(sessions) != 1 {
		t.Errorf("应只有 1 个有效会话, got %d", len(sessions))
	}
}

func TestList_SessionInfo_Fields(t *testing.T) {
	mgr := newTestManager(t)

	mgr.NewSession("gpt-4o", "openai")
	messages := []api.Message{
		{
			Role: "user",
			Content: []api.ContentBlock{
				{Type: "text", Text: "测试摘要内容"},
			},
		},
	}
	mgr.UpdateMessages(messages, api.Usage{InputTokens: 100})
	mgr.Save()

	sessions, _ := mgr.List()
	if len(sessions) != 1 {
		t.Fatal("应有 1 个会话")
	}

	info := sessions[0]
	if info.Model != "gpt-4o" {
		t.Errorf("Model = %q, want %q", info.Model, "gpt-4o")
	}
	if info.Provider != "openai" {
		t.Errorf("Provider = %q, want %q", info.Provider, "openai")
	}
	if info.Summary != "测试摘要内容" {
		t.Errorf("Summary = %q, want %q", info.Summary, "测试摘要内容")
	}
	if info.MessageCount != 1 {
		t.Errorf("MessageCount = %d, want 1", info.MessageCount)
	}
}

// ============================================================================
// 测试 Delete
// ============================================================================

func TestDelete(t *testing.T) {
	mgr := newTestManager(t)

	s := mgr.NewSession("model", "anthropic")
	mgr.UpdateMessages(makeTestMessages(2), api.Usage{})
	mgr.Save()

	// 确认文件存在
	filePath := filepath.Join(mgr.sessionsDir, s.ID+".json")
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		t.Fatal("会话文件应存在")
	}

	// 删除
	if err := mgr.Delete(s.ID); err != nil {
		t.Fatalf("Delete 失败: %v", err)
	}

	// 确认文件已删除
	if _, err := os.Stat(filePath); !os.IsNotExist(err) {
		t.Error("会话文件应已删除")
	}
}

func TestDelete_NotFound_Error(t *testing.T) {
	mgr := newTestManager(t)

	err := mgr.Delete("nonexistent")
	if err == nil {
		t.Error("删除不存在的会话应返回错误")
	}
}

// ============================================================================
// 测试 AutoSave
// ============================================================================

func TestAutoSave(t *testing.T) {
	mgr := newTestManager(t)

	s := mgr.NewSession("model", "anthropic")
	mgr.UpdateMessages(makeTestMessages(2), api.Usage{InputTokens: 50})

	// AutoSave 应静默保存
	mgr.AutoSave()

	// 检查文件是否存在
	filePath := filepath.Join(mgr.sessionsDir, s.ID+".json")
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		t.Error("AutoSave 后文件应存在")
	}
}

func TestAutoSave_NilCurrent(t *testing.T) {
	mgr := newTestManager(t)

	// 不应 panic
	mgr.AutoSave()
}

// ============================================================================
// 测试 GetSessionsDir
// ============================================================================

func TestGetSessionsDir(t *testing.T) {
	mgr := newTestManager(t)

	dir := mgr.GetSessionsDir()
	if dir == "" {
		t.Error("GetSessionsDir 不应返回空字符串")
	}
	if !strings.HasSuffix(dir, "sessions") {
		t.Error("目录应以 sessions 结尾")
	}
}

// ============================================================================
// 测试 SetCurrent
// ============================================================================

func TestSetCurrent(t *testing.T) {
	mgr := newTestManager(t)

	s := &Session{
		ID:    "test-session",
		Model: "test-model",
	}

	mgr.SetCurrent(s)

	if mgr.GetCurrent() != s {
		t.Error("SetCurrent 后 GetCurrent 应返回设置的会话")
	}
}

// ============================================================================
// 测试消息序列化/反序列化完整性
// ============================================================================

func TestMessageSerializationRoundTrip(t *testing.T) {
	mgr := newTestManager(t)
	mgr.NewSession("model", "anthropic")

	// 构造包含各种类型的消息
	messages := []api.Message{
		{
			Role: "user",
			Content: []api.ContentBlock{
				{Type: "text", Text: "请帮我读取文件"},
			},
		},
		{
			Role: "assistant",
			Content: []api.ContentBlock{
				{Type: "text", Text: "好的，我来读取"},
				{Type: "tool_use", ID: "tool-1", Name: "Read", Input: []byte(`{"path":"/tmp/test.go"}`)},
			},
		},
		{
			Role: "user",
			Content: []api.ContentBlock{
				{Type: "tool_result", ToolUseID: "tool-1", Content: "package main\nfunc main() {}"},
			},
		},
	}

	mgr.UpdateMessages(messages, api.Usage{InputTokens: 500, OutputTokens: 200})
	mgr.Save()

	// 重新加载
	s := mgr.GetCurrent()
	loaded, err := mgr.Load(s.ID)
	if err != nil {
		t.Fatalf("Load 失败: %v", err)
	}

	if len(loaded.Messages) != 3 {
		t.Fatalf("消息数 = %d, want 3", len(loaded.Messages))
	}

	// 验证第一条消息
	if loaded.Messages[0].Role != "user" {
		t.Error("第一条消息 role 应为 user")
	}
	if loaded.Messages[0].Content[0].Text != "请帮我读取文件" {
		t.Error("第一条消息文本不匹配")
	}

	// 验证第二条消息（包含 tool_use）
	if loaded.Messages[1].Role != "assistant" {
		t.Error("第二条消息 role 应为 assistant")
	}
	if len(loaded.Messages[1].Content) != 2 {
		t.Errorf("第二条消息应有 2 个 content block, got %d", len(loaded.Messages[1].Content))
	}
}
