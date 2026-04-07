package permission

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/anthropics/arsuf-code/internal/tools"
)

// ManagerConfig 权限管理器配置
type ManagerConfig struct {
	SkipPermissions bool
	AllowedTools    []string
	DenyTools       []string
}

// Decision 权限决策
type Decision int

const (
	Allow Decision = iota
	Deny
	Ask
)

// PromptFunc 用户输入回调函数类型
// 参数为提示文本，返回用户输入的字符串
type PromptFunc func(prompt string) (string, error)

// PermissionRequestFunc 权限请求回调函数类型（Web 模式使用）
// 参数：工具名称、用户可见名称、输入参数的 key-value 摘要
// 返回：用户决策字符串 "y" / "n" / "a"
type PermissionRequestFunc func(toolName string, userFacingName string, inputSummary map[string]string) (string, error)

// Manager 权限管理器 — 对应 TS 版 permissions.ts
type Manager struct {
	config              ManagerConfig
	allowedTools        map[string]bool        // 永久允许的工具
	deniedTools         map[string]bool        // 永久拒绝的工具
	sessionAllow        map[string]bool        // 本次会话允许的工具
	promptFunc          PromptFunc             // 自定义用户输入函数（解决 readline 冲突）
	permissionRequestFn PermissionRequestFunc  // 权限请求回调（Web 模式）
}

// NewManager 创建权限管理器
func NewManager(cfg ManagerConfig) *Manager {
	m := &Manager{
		config:       cfg,
		allowedTools: make(map[string]bool),
		deniedTools:  make(map[string]bool),
		sessionAllow: make(map[string]bool),
	}

	for _, t := range cfg.AllowedTools {
		m.allowedTools[t] = true
	}
	for _, t := range cfg.DenyTools {
		m.deniedTools[t] = true
	}

	return m
}

// SetPromptFunc 设置自定义用户输入函数
// 在 REPL 模式下应注入 readline 实例的读取函数，避免与 readline 冲突
func (m *Manager) SetPromptFunc(fn PromptFunc) {
	m.promptFunc = fn
}

// SetPermissionRequestFunc 设置权限请求回调函数
// Web 模式下使用此方法，将权限请求转发到前端页面
func (m *Manager) SetPermissionRequestFunc(fn PermissionRequestFunc) {
	m.permissionRequestFn = fn
}

// SetSkipPermissions 动态设置是否跳过权限检查
func (m *Manager) SetSkipPermissions(skip bool) {
	m.config.SkipPermissions = skip
}

// Check 检查工具是否有权限执行
func (m *Manager) Check(tool tools.Tool, input json.RawMessage) Decision {
	name := tool.Name()

	// 跳过权限检查模式
	if m.config.SkipPermissions {
		return Allow
	}

	// 只读工具不需要权限
	if tool.IsReadOnly(input) {
		return Allow
	}

	// 不需要权限的工具
	if !tool.NeedsPermission(input) {
		return Allow
	}

	// 检查拒绝列表
	if m.deniedTools[name] {
		return Deny
	}

	// 检查允许列表
	if m.allowedTools[name] {
		return Allow
	}

	// 检查会话允许
	if m.sessionAllow[name] {
		return Allow
	}

	// 需要询问用户
	return Ask
}

// readUserInput 读取用户输入（优先使用自定义 PromptFunc）
func (m *Manager) readUserInput(prompt string) string {
	if m.promptFunc != nil {
		response, err := m.promptFunc(prompt)
		if err != nil {
			return "n"
		}
		return strings.TrimSpace(strings.ToLower(response))
	}

	// 回退到 bufio（非 REPL 模式）
	fmt.Print(prompt)
	reader := bufio.NewReader(os.Stdin)
	response, _ := reader.ReadString('\n')
	return strings.TrimSpace(strings.ToLower(response))
}

// RequestPermission 向用户请求权限
// 返回 true 表示允许，false 表示拒绝
func (m *Manager) RequestPermission(tool tools.Tool, input json.RawMessage) bool {
	name := tool.Name()
	userFacing := tool.UserFacingName(input)
	log.Printf("[Perm] RequestPermission: tool=%s, userFacing=%s", name, userFacing)

	// 构建输入摘要
	inputSummary := make(map[string]string)
	var inputMap map[string]interface{}
	if err := json.Unmarshal(input, &inputMap); err == nil {
		for k, v := range inputMap {
			s := fmt.Sprintf("%v", v)
			if len(s) > 80 {
				s = s[:80] + "..."
			}
			inputSummary[k] = s
		}
	}

	// Web 模式：通过回调函数将权限请求转发到前端
	if m.permissionRequestFn != nil {
		log.Printf("[Perm] 使用 Web 模式权限回调")
		response, err := m.permissionRequestFn(name, userFacing, inputSummary)
		log.Printf("[Perm] Web 权限回调返回: response=%q, err=%v", response, err)
		if err != nil {
			return false
		}
		response = strings.TrimSpace(strings.ToLower(response))
		switch response {
		case "y", "yes", "":
			return true
		case "a", "always":
			m.sessionAllow[name] = true
			return true
		default:
			return false
		}
	}

	log.Printf("[Perm] 使用终端模式权限请求")

	// 终端模式：显示权限请求框
	fmt.Printf("\n╭─ 🔒 权限请求 ─────────────────────────────╮\n")
	fmt.Printf("│ 工具: %-38s │\n", userFacing)

	for k, v := range inputSummary {
		if len(v) > 50 {
			v = v[:50] + "..."
		}
		fmt.Printf("│ %s: %-36s │\n", k, v)
	}

	fmt.Printf("╰───────────────────────────────────────────╯\n")

	response := m.readUserInput("允许执行? [y]是 / [n]否 / [a]始终允许: ")

	switch response {
	case "y", "yes", "":
		return true
	case "a", "always":
		m.sessionAllow[name] = true
		return true
	default:
		return false
	}
}
