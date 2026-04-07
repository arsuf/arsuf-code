package hooks

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ============================================================================
// Hook 系统 — 对应 TS 版 utils/hooks/
// ============================================================================

// HookEvent 钩子事件类型
type HookEvent string

const (
	EventPreToolUse  HookEvent = "PreToolUse"
	EventPostToolUse HookEvent = "PostToolUse"
	EventStop        HookEvent = "Stop"
)

// HookType 钩子类型
type HookType string

const (
	HookTypeCommand HookType = "command" // 执行 shell 命令
)

// HookDef 钩子定义
type HookDef struct {
	Type          HookType `json:"type"`
	Command       string   `json:"command"`
	Timeout       int      `json:"timeout,omitempty"`        // 秒，默认 30
	StatusMessage string   `json:"status_message,omitempty"` // 执行时显示的消息
}

// HookMatcher 钩子匹配器
type HookMatcher struct {
	Matcher string    `json:"matcher,omitempty"` // 工具名匹配（支持 | 分隔多个）
	Hooks   []HookDef `json:"hooks"`
}

// HooksConfig 钩子配置
type HooksConfig struct {
	PreToolUse  []HookMatcher `json:"PreToolUse,omitempty"`
	PostToolUse []HookMatcher `json:"PostToolUse,omitempty"`
	Stop        []HookMatcher `json:"Stop,omitempty"`
}

// HookInput 传递给钩子命令的 JSON 输入
type HookInput struct {
	SessionID    string      `json:"session_id,omitempty"`
	HookEvent    HookEvent   `json:"hook_event_name"`
	ToolName     string      `json:"tool_name,omitempty"`
	ToolInput    interface{} `json:"tool_input,omitempty"`
	ToolResponse interface{} `json:"tool_response,omitempty"`
}

// HookOutput 钩子命令的 JSON 输出
type HookOutput struct {
	Continue      *bool  `json:"continue,omitempty"`       // false 表示阻止
	StopReason    string `json:"stopReason,omitempty"`     // 阻止原因
	SystemMessage string `json:"systemMessage,omitempty"`  // 显示给用户的消息
}

// HookResult 钩子执行结果
type HookResult struct {
	Command   string
	Succeeded bool
	Output    string
	Blocked   bool   // 是否阻止了操作
	Message   string // 阻止原因或系统消息
}

// Manager 钩子管理器
type Manager struct {
	config HooksConfig
}

// NewManager 创建钩子管理器
func NewManager() *Manager {
	return &Manager{}
}

// LoadFromFile 从文件加载钩子配置
func (m *Manager) LoadFromFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // 文件不存在不是错误
		}
		return fmt.Errorf("读取钩子配置失败: %w", err)
	}

	// 解析外层 JSON（可能包含 "hooks" 键）
	var wrapper struct {
		Hooks HooksConfig `json:"hooks"`
	}
	if err := json.Unmarshal(data, &wrapper); err != nil {
		// 尝试直接解析为 HooksConfig
		if err2 := json.Unmarshal(data, &m.config); err2 != nil {
			return fmt.Errorf("解析钩子配置失败: %w", err)
		}
		return nil
	}
	m.config = wrapper.Hooks
	return nil
}

// LoadDefault 加载默认配置路径
func (m *Manager) LoadDefault() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}

	// 尝试加载 ~/.arsuf/hooks.json
	configPath := filepath.Join(home, ".arsuf", "hooks.json")
	if err := m.LoadFromFile(configPath); err != nil {
		return err
	}

	// 也尝试加载项目级 .arsuf/hooks.json
	cwd, _ := os.Getwd()
	if cwd != "" {
		projectPath := filepath.Join(cwd, ".arsuf", "hooks.json")
		if projectPath != configPath {
			// 项目级配置合并（追加到用户级之后）
			projectMgr := &Manager{}
			if err := projectMgr.LoadFromFile(projectPath); err == nil {
				m.config.PreToolUse = append(m.config.PreToolUse, projectMgr.config.PreToolUse...)
				m.config.PostToolUse = append(m.config.PostToolUse, projectMgr.config.PostToolUse...)
				m.config.Stop = append(m.config.Stop, projectMgr.config.Stop...)
			}
		}
	}

	return nil
}

// HasHooks 检查是否有任何钩子配置
func (m *Manager) HasHooks() bool {
	return len(m.config.PreToolUse) > 0 ||
		len(m.config.PostToolUse) > 0 ||
		len(m.config.Stop) > 0
}

// RunPreToolUse 执行 PreToolUse 钩子
func (m *Manager) RunPreToolUse(ctx context.Context, toolName string, toolInput interface{}) []HookResult {
	return m.runHooks(ctx, EventPreToolUse, m.config.PreToolUse, toolName, &HookInput{
		HookEvent: EventPreToolUse,
		ToolName:  toolName,
		ToolInput: toolInput,
	})
}

// RunPostToolUse 执行 PostToolUse 钩子
func (m *Manager) RunPostToolUse(ctx context.Context, toolName string, toolInput, toolResponse interface{}) []HookResult {
	return m.runHooks(ctx, EventPostToolUse, m.config.PostToolUse, toolName, &HookInput{
		HookEvent:    EventPostToolUse,
		ToolName:     toolName,
		ToolInput:    toolInput,
		ToolResponse: toolResponse,
	})
}

// RunStop 执行 Stop 钩子
func (m *Manager) RunStop(ctx context.Context) []HookResult {
	return m.runHooks(ctx, EventStop, m.config.Stop, "", &HookInput{
		HookEvent: EventStop,
	})
}

// runHooks 执行匹配的钩子
func (m *Manager) runHooks(ctx context.Context, event HookEvent, matchers []HookMatcher, toolName string, input *HookInput) []HookResult {
	var results []HookResult

	for _, matcher := range matchers {
		// 检查匹配
		if !matchTool(matcher.Matcher, toolName) {
			continue
		}

		for _, hook := range matcher.Hooks {
			result := m.executeHook(ctx, hook, input)
			results = append(results, result)

			// 如果钩子阻止了操作，停止执行后续钩子
			if result.Blocked {
				return results
			}
		}
	}

	return results
}

// matchTool 检查工具名是否匹配
func matchTool(matcher, toolName string) bool {
	if matcher == "" {
		return true // 空匹配器匹配所有
	}

	// 支持 | 分隔多个工具名
	parts := strings.Split(matcher, "|")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "*" || strings.EqualFold(part, toolName) {
			return true
		}
	}

	return false
}

// executeHook 执行单个钩子
func (m *Manager) executeHook(ctx context.Context, hook HookDef, input *HookInput) HookResult {
	timeout := 30
	if hook.Timeout > 0 {
		timeout = hook.Timeout
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	// 序列化输入为 JSON
	inputJSON, _ := json.Marshal(input)

	// 执行命令，通过 stdin 传递输入
	cmd := exec.CommandContext(timeoutCtx, "sh", "-c", hook.Command)
	cmd.Stdin = strings.NewReader(string(inputJSON))

	output, err := cmd.CombinedOutput()
	outputStr := strings.TrimSpace(string(output))

	if err != nil {
		exitCode := -1
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		}

		// Exit code 2 = 阻止操作（与 TS 版一致）
		if exitCode == 2 {
			return HookResult{
				Command:   hook.Command,
				Succeeded: false,
				Output:    outputStr,
				Blocked:   true,
				Message:   outputStr,
			}
		}

		return HookResult{
			Command:   hook.Command,
			Succeeded: false,
			Output:    outputStr,
		}
	}

	// 尝试解析 JSON 输出
	var hookOutput HookOutput
	if err := json.Unmarshal([]byte(outputStr), &hookOutput); err == nil {
		blocked := hookOutput.Continue != nil && !*hookOutput.Continue
		message := hookOutput.SystemMessage
		if blocked && message == "" {
			message = hookOutput.StopReason
		}
		return HookResult{
			Command:   hook.Command,
			Succeeded: true,
			Output:    outputStr,
			Blocked:   blocked,
			Message:   message,
		}
	}

	return HookResult{
		Command:   hook.Command,
		Succeeded: true,
		Output:    outputStr,
	}
}
