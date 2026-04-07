package feature

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// ============================================================================
// Feature Flag 系统 — 对应 TS 版 bun:bundle feature() + GrowthBook
// ============================================================================
//
// Go 没有编译时 feature() 宏，采用运行时 Feature Flag 方案：
// 1. 环境变量覆盖（最高优先级）
// 2. 配置文件 ~/.arsuf/features.json
// 3. 代码内默认值（最低优先级）

// Flag 功能标志
type Flag struct {
	Name         string      `json:"name"`
	DefaultValue interface{} `json:"default"`
	Description  string      `json:"description,omitempty"`
}

// Manager Feature Flag 管理器
type Manager struct {
	mu       sync.RWMutex
	flags    map[string]interface{} // 注册的默认值
	overrides map[string]interface{} // 配置文件/环境变量覆盖
}

var (
	globalManager *Manager
	once          sync.Once
)

// Global 获取全局 Feature Flag 管理器（单例）
func Global() *Manager {
	once.Do(func() {
		globalManager = NewManager()
		globalManager.RegisterDefaults()
		globalManager.LoadOverrides()
	})
	return globalManager
}

// NewManager 创建 Feature Flag 管理器
func NewManager() *Manager {
	return &Manager{
		flags:     make(map[string]interface{}),
		overrides: make(map[string]interface{}),
	}
}

// ============================================================================
// 内置 Feature Flag 定义
// ============================================================================

// 内置功能标志名称常量
const (
	FlagAutoCompact       = "auto_compact"        // 自动上下文压缩
	FlagHookSystem        = "hook_system"          // Hook 系统
	FlagOSSandbox         = "os_sandbox"           // OS 级沙箱
	FlagCommandSandbox    = "command_sandbox"      // 命令白名单/黑名单
	FlagSubAgent          = "sub_agent"            // 子 Agent
	FlagWebSearch         = "web_search"           // 网页搜索
	FlagWebFetch          = "web_fetch"            // 网页抓取
	FlagMarkdownRender    = "markdown_render"      // Markdown 渲染
	FlagCostTracking      = "cost_tracking"        // 费用统计
	FlagSessionPersist    = "session_persist"      // 会话持久化
	FlagErrorRecovery     = "error_recovery"       // 错误恢复
	FlagStreamingToolExec = "streaming_tool_exec"  // 流式工具执行
	FlagVerboseLogging    = "verbose_logging"      // 详细日志
)

// RegisterDefaults 注册所有内置默认值
func (m *Manager) RegisterDefaults() {
	m.Register(FlagAutoCompact, true, "自动上下文压缩")
	m.Register(FlagHookSystem, true, "Hook 生命周期系统")
	m.Register(FlagOSSandbox, false, "OS 级沙箱隔离（macOS sandbox-exec / Linux bubblewrap）")
	m.Register(FlagCommandSandbox, true, "命令白名单/黑名单检查")
	m.Register(FlagSubAgent, true, "子 Agent 工具")
	m.Register(FlagWebSearch, true, "网页搜索工具")
	m.Register(FlagWebFetch, true, "网页抓取工具")
	m.Register(FlagMarkdownRender, true, "Markdown 终端渲染")
	m.Register(FlagCostTracking, true, "费用统计")
	m.Register(FlagSessionPersist, true, "会话持久化")
	m.Register(FlagErrorRecovery, true, "API 错误恢复状态机")
	m.Register(FlagStreamingToolExec, false, "流式工具执行（实验性）")
	m.Register(FlagVerboseLogging, false, "详细调试日志")
}

// ============================================================================
// 核心 API
// ============================================================================

// Register 注册功能标志及其默认值
func (m *Manager) Register(name string, defaultValue interface{}, description string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.flags[name] = defaultValue
}

// Enabled 检查功能是否启用（bool 类型标志）
func (m *Manager) Enabled(name string) bool {
	val := m.Get(name)
	if b, ok := val.(bool); ok {
		return b
	}
	return false
}

// Get 获取功能标志值（支持任意类型）
func (m *Manager) Get(name string) interface{} {
	m.mu.RLock()
	defer m.mu.RUnlock()

	// 优先级 1: 环境变量覆盖
	envKey := "ARSUF_FEATURE_" + strings.ToUpper(strings.ReplaceAll(name, ".", "_"))
	if envVal := os.Getenv(envKey); envVal != "" {
		return parseEnvValue(envVal)
	}

	// 优先级 2: 配置文件覆盖
	if val, ok := m.overrides[name]; ok {
		return val
	}

	// 优先级 3: 默认值
	if val, ok := m.flags[name]; ok {
		return val
	}

	return nil
}

// GetString 获取字符串类型标志值
func (m *Manager) GetString(name string, defaultVal string) string {
	val := m.Get(name)
	if s, ok := val.(string); ok {
		return s
	}
	return defaultVal
}

// GetInt 获取整数类型标志值
func (m *Manager) GetInt(name string, defaultVal int) int {
	val := m.Get(name)
	switch v := val.(type) {
	case int:
		return v
	case float64:
		return int(v)
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return int(i)
		}
	}
	return defaultVal
}

// Set 运行时设置覆盖值
func (m *Manager) Set(name string, value interface{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.overrides[name] = value
}

// Reset 重置覆盖值（恢复默认）
func (m *Manager) Reset(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.overrides, name)
}

// All 获取所有标志及其当前值
func (m *Manager) All() map[string]interface{} {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make(map[string]interface{})
	for name := range m.flags {
		result[name] = m.Get(name)
	}
	return result
}

// ============================================================================
// 配置加载
// ============================================================================

// LoadOverrides 从配置文件加载覆盖值
func (m *Manager) LoadOverrides() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}

	configPath := filepath.Join(home, ".arsuf", "features.json")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return // 文件不存在不是错误
	}

	var overrides map[string]interface{}
	if err := json.Unmarshal(data, &overrides); err != nil {
		fmt.Fprintf(os.Stderr, "⚠️  features.json 解析失败: %v\n", err)
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	for k, v := range overrides {
		m.overrides[k] = v
	}
}

// SaveOverrides 保存覆盖值到配置文件
func (m *Manager) SaveOverrides() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	dir := filepath.Join(home, ".arsuf")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	m.mu.RLock()
	data, err := json.MarshalIndent(m.overrides, "", "  ")
	m.mu.RUnlock()
	if err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(dir, "features.json"), data, 0644)
}

// ============================================================================
// 便捷全局函数
// ============================================================================

// Enabled 全局便捷函数：检查功能是否启用
func Enabled(name string) bool {
	return Global().Enabled(name)
}

// Get 全局便捷函数：获取功能标志值
func Get(name string) interface{} {
	return Global().Get(name)
}

// Set 全局便捷函数：设置覆盖值
func Set(name string, value interface{}) {
	Global().Set(name, value)
}

// ============================================================================
// 辅助函数
// ============================================================================

// parseEnvValue 解析环境变量值
func parseEnvValue(s string) interface{} {
	lower := strings.ToLower(s)
	switch lower {
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	}

	// 尝试解析为 JSON
	var val interface{}
	if err := json.Unmarshal([]byte(s), &val); err == nil {
		return val
	}

	return s
}

// FormatFlags 格式化所有标志为可读字符串（用于 /features 命令）
func FormatFlags() string {
	mgr := Global()
	mgr.mu.RLock()
	defer mgr.mu.RUnlock()

	var lines []string
	lines = append(lines, "Feature Flags:")
	lines = append(lines, "")

	for name := range mgr.flags {
		val := mgr.Get(name)
		status := "❌"
		if b, ok := val.(bool); ok && b {
			status = "✅"
		}

		// 检查是否被覆盖
		source := "default"
		envKey := "ARSUF_FEATURE_" + strings.ToUpper(strings.ReplaceAll(name, ".", "_"))
		if os.Getenv(envKey) != "" {
			source = "env"
		} else if _, ok := mgr.overrides[name]; ok {
			source = "config"
		}

		lines = append(lines, fmt.Sprintf("  %s %-25s = %-6v  (%s)", status, name, val, source))
	}

	return strings.Join(lines, "\n")
}
