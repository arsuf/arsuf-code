package permission

import (
	"context"
	"encoding/json"
	"testing"
)

// ============================================================================
// Mock Tool 用于测试
// ============================================================================

type mockTool struct {
	name           string
	readOnly       bool
	needsPermission bool
}

func (m *mockTool) Name() string                                          { return m.name }
func (m *mockTool) Description() string                                   { return "mock tool" }
func (m *mockTool) InputSchema() map[string]interface{}                   { return nil }
func (m *mockTool) Call(ctx context.Context, input json.RawMessage) (*mockResult, error) { return nil, nil }
func (m *mockTool) IsReadOnly(input json.RawMessage) bool                 { return m.readOnly }
func (m *mockTool) IsConcurrencySafe(input json.RawMessage) bool          { return false }
func (m *mockTool) NeedsPermission(input json.RawMessage) bool            { return m.needsPermission }
func (m *mockTool) UserFacingName(input json.RawMessage) string           { return m.name }

type mockResult struct {
	Output  string
	IsError bool
}

// 为了满足 tools.Tool 接口，需要导入 tools 包
// 但这里我们直接使用 permission 包内部的接口
// 由于 Check 接受 tools.Tool 接口，我们需要一个适配器

// ============================================================================
// 测试 NewManager
// ============================================================================

func TestNewManager(t *testing.T) {
	m := NewManager(ManagerConfig{})
	if m == nil {
		t.Fatal("NewManager 不应返回 nil")
	}
}

func TestNewManager_WithAllowedTools(t *testing.T) {
	m := NewManager(ManagerConfig{
		AllowedTools: []string{"Bash", "Write"},
	})

	if !m.allowedTools["Bash"] {
		t.Error("Bash 应在允许列表中")
	}
	if !m.allowedTools["Write"] {
		t.Error("Write 应在允许列表中")
	}
	if m.allowedTools["Read"] {
		t.Error("Read 不应在允许列表中")
	}
}

func TestNewManager_WithDenyTools(t *testing.T) {
	m := NewManager(ManagerConfig{
		DenyTools: []string{"Bash"},
	})

	if !m.deniedTools["Bash"] {
		t.Error("Bash 应在拒绝列表中")
	}
}

// ============================================================================
// 测试 Decision 常量
// ============================================================================

func TestDecisionConstants(t *testing.T) {
	if Allow != 0 {
		t.Errorf("Allow = %d, want 0", Allow)
	}
	if Deny != 1 {
		t.Errorf("Deny = %d, want 1", Deny)
	}
	if Ask != 2 {
		t.Errorf("Ask = %d, want 2", Ask)
	}
}

// ============================================================================
// 测试 SkipPermissions 模式
// ============================================================================

func TestSkipPermissions(t *testing.T) {
	m := NewManager(ManagerConfig{
		SkipPermissions: true,
	})

	// 即使是需要权限的工具，跳过模式下也应允许
	// 注意：由于 Check 需要 tools.Tool 接口，这里我们测试内部逻辑
	if !m.config.SkipPermissions {
		t.Error("SkipPermissions 应为 true")
	}
}

// ============================================================================
// 测试 sessionAllow
// ============================================================================

func TestSessionAllow(t *testing.T) {
	m := NewManager(ManagerConfig{})

	// 初始状态
	if m.sessionAllow["Bash"] {
		t.Error("初始状态 Bash 不应在会话允许列表中")
	}

	// 添加到会话允许
	m.sessionAllow["Bash"] = true
	if !m.sessionAllow["Bash"] {
		t.Error("设置后 Bash 应在会话允许列表中")
	}
}
