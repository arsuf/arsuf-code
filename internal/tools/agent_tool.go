package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ============================================================================
// AgentTool — 子 Agent 工具
// ============================================================================

// SubAgentRunner 子 Agent 运行器接口
// 通过接口注入避免 tools → agent 的循环依赖
type SubAgentRunner interface {
	// RunSubAgent 创建并运行一个子 Agent
	// prompt: 子 Agent 的任务描述
	// maxTurns: 最大轮次（0 表示使用默认值）
	// 返回子 Agent 的最终文本输出和 token 使用量
	RunSubAgent(ctx context.Context, prompt string, maxTurns int) (output string, inputTokens, outputTokens int, err error)
}

// AgentTool 子 Agent 工具 — 对应 TS 版 AgentTool
// 启动一个独立的子 Agent 来执行复杂任务
type AgentTool struct {
	Runner SubAgentRunner
}

type agentInput struct {
	Prompt      string `json:"prompt"`
	Description string `json:"description,omitempty"`
	MaxTurns    int    `json:"max_turns,omitempty"`
}

func (t *AgentTool) Name() string { return "Agent" }

func (t *AgentTool) Description() string {
	return `启动一个子 Agent 来执行复杂任务。子 Agent 拥有独立的对话上下文，可以使用所有可用工具。

适用场景：
- 需要多步骤探索的研究任务（搜索代码、分析架构）
- 需要独立上下文的并行任务
- 复杂的代码分析或重构任务

使用注意：
- 提供清晰完整的任务描述，子 Agent 看不到父对话的上下文
- 子 Agent 完成后会返回结果摘要
- 始终包含简短的 description（3-5 个词）描述任务
- 明确告诉子 Agent 是写代码还是做研究`
}

func (t *AgentTool) InputSchema() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"prompt": map[string]interface{}{
				"type":        "string",
				"description": "子 Agent 要执行的任务描述。要像给一个刚进入项目的同事说明任务一样——解释目标、已知信息和上下文。",
			},
			"description": map[string]interface{}{
				"type":        "string",
				"description": "任务的简短描述（3-5 个词），用于显示",
			},
			"max_turns": map[string]interface{}{
				"type":        "integer",
				"description": "子 Agent 的最大对话轮次（默认 10）",
			},
		},
		"required": []string{"prompt"},
	}
}

func (t *AgentTool) Call(ctx context.Context, input json.RawMessage) (*Result, error) {
	var in agentInput
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, fmt.Errorf("解析输入失败: %w", err)
	}

	if in.Prompt == "" {
		return &Result{
			Output:  "错误: prompt 不能为空",
			IsError: true,
		}, nil
	}

	if t.Runner == nil {
		return &Result{
			Output:  "错误: 子 Agent 运行器未配置",
			IsError: true,
		}, nil
	}

	maxTurns := in.MaxTurns
	if maxTurns <= 0 {
		maxTurns = 10 // 默认最大 10 轮
	}
	if maxTurns > 30 {
		maxTurns = 30 // 硬上限
	}

	desc := in.Description
	if desc == "" {
		desc = "子 Agent 任务"
	}

	startTime := time.Now()

	// 运行子 Agent
	output, inputTokens, outputTokens, err := t.Runner.RunSubAgent(ctx, in.Prompt, maxTurns)
	if err != nil {
		return &Result{
			Output:  fmt.Sprintf("子 Agent 执行失败: %v", err),
			IsError: true,
		}, nil
	}

	duration := time.Since(startTime)

	// 构建结果
	var sb strings.Builder
	sb.WriteString(output)
	sb.WriteString(fmt.Sprintf("\n\n<usage>\ndescription: %s\nduration: %s\ninput_tokens: %d\noutput_tokens: %d\n</usage>",
		desc,
		duration.Round(time.Millisecond),
		inputTokens,
		outputTokens,
	))

	return &Result{Output: sb.String()}, nil
}

func (t *AgentTool) IsReadOnly(input json.RawMessage) bool       { return true } // 权限委托给子工具
func (t *AgentTool) IsConcurrencySafe(input json.RawMessage) bool { return true }
func (t *AgentTool) NeedsPermission(input json.RawMessage) bool   { return false }
func (t *AgentTool) UserFacingName(input json.RawMessage) string  { return "Agent" }
