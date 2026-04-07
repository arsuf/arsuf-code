package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/anthropics/arsuf-code/internal/api"
	appctx "github.com/anthropics/arsuf-code/internal/context"
	"github.com/anthropics/arsuf-code/internal/hooks"
	"github.com/anthropics/arsuf-code/internal/permission"
	"github.com/anthropics/arsuf-code/internal/prompt"
	"github.com/anthropics/arsuf-code/internal/session"
	"github.com/anthropics/arsuf-code/internal/tools"
)

// ============================================================================
// Agent 配置和类型
// ============================================================================

// Config Agent 配置
type Config struct {
	Client      *api.Client
	Tools       *tools.Registry
	Permissions *permission.Manager
	MaxTurns    int
	Verbose     bool
	Provider    string // 当前 provider 名称（anthropic/openai/gemini/deepseek）

	// Phase 3: 上下文管理 & 会话持久化
	CompactManager *appctx.CompactManager
	SessionManager session.SessionManager

	// Phase 6: Hook 系统
	HookManager *hooks.Manager
}

// Agent 核心 Agent — 对应 TS 版 query.ts 的 queryLoop
type Agent struct {
	config   Config
	messages []api.Message
}

// New 创建新的 Agent
func New(cfg Config) *Agent {
	return &Agent{
		config:   cfg,
		messages: make([]api.Message, 0),
	}
}

// RunResult 运行结果
type RunResult struct {
	Messages   []api.Message
	StopReason string
	TotalUsage api.Usage
	Compacted  bool   // 是否执行了压缩
	CompactMsg string // 压缩信息
}

// FinalText 获取最终文本输出
func (r *RunResult) FinalText() string {
	// 从最后一条 assistant 消息中提取文本
	for i := len(r.Messages) - 1; i >= 0; i-- {
		msg := r.Messages[i]
		if msg.Role == "assistant" {
			var texts []string
			for _, block := range msg.Content {
				if block.Type == "text" {
					texts = append(texts, block.Text)
				}
			}
			if len(texts) > 0 {
				return strings.Join(texts, "\n")
			}
		}
	}
	return ""
}

// ToJSON 转为 JSON 输出
func (r *RunResult) ToJSON() string {
	data, _ := json.MarshalIndent(r, "", "  ")
	return string(data)
}

// ============================================================================
// 系统提示词构建 — 对应 TS 版 context.ts
// ============================================================================

func (a *Agent) buildSystemPrompt() string {
	var parts []string

	// 根据 provider 动态生成身份描述
	identity := a.getIdentityPrompt()
	parts = append(parts, identity+`你是一个强大的编程助手，精通多种编程语言、框架和最佳实践。

你的核心能力：
- 读取和分析代码文件
- 编写和编辑代码
- 执行 shell 命令
- 搜索代码库

重要规则：
- 始终使用工具来完成任务，不要猜测文件内容
- 编辑文件前先读取文件内容
- 一次只做一件事，确认成功后再继续
- 如果命令失败，分析错误并尝试修复
- 使用 Bash 工具执行命令时，不要运行需要用户交互的命令`)

	// 添加日期
	parts = append(parts, fmt.Sprintf("\n今天的日期是 %s。", time.Now().Format("2006-01-02")))

	// 添加 Git 状态
	if gitStatus := getGitStatus(); gitStatus != "" {
		parts = append(parts, "\n"+gitStatus)
	}

	// 添加工作目录
	cwd, _ := os.Getwd()
	parts = append(parts, fmt.Sprintf("\n当前工作目录: %s", cwd))

	// 添加沙箱限制提示
	if sandboxRoot := tools.GetSandboxRoot(); sandboxRoot != "" {
		parts = append(parts, fmt.Sprintf("\n⚠️ 沙箱限制: 所有文件操作必须在沙箱目录 %s 内进行，不能访问沙箱外的文件。请使用相对路径或沙箱内的绝对路径。", sandboxRoot))
	}

	// 添加项目指令（CLAUDE.md / ARSUF.md / .cursorrules 等）
	if contextContent := prompt.LoadContextContent(); contextContent != "" {
		parts = append(parts, "\n"+contextContent)
	}

	return strings.Join(parts, "\n")
}

// getGitStatus 获取 Git 状态信息
func getGitStatus() string {
	// 检查是否是 git 仓库
	cmd := exec.Command("git", "rev-parse", "--is-inside-work-tree")
	if err := cmd.Run(); err != nil {
		return ""
	}

	var parts []string

	// 获取分支
	if out, err := exec.Command("git", "branch", "--show-current").Output(); err == nil {
		branch := strings.TrimSpace(string(out))
		if branch != "" {
			parts = append(parts, fmt.Sprintf("Git 分支: %s", branch))
		}
	}

	// 获取状态
	if out, err := exec.Command("git", "--no-optional-locks", "status", "--short").Output(); err == nil {
		status := strings.TrimSpace(string(out))
		if status == "" {
			status = "(clean)"
		}
		if len(status) > 2000 {
			status = status[:2000] + "\n... (已截断)"
		}
		parts = append(parts, fmt.Sprintf("Git 状态:\n%s", status))
	}

	// 获取最近提交
	if out, err := exec.Command("git", "--no-optional-locks", "log", "--oneline", "-n", "5").Output(); err == nil {
		log := strings.TrimSpace(string(out))
		if log != "" {
			parts = append(parts, fmt.Sprintf("最近提交:\n%s", log))
		}
	}

	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "\n\n")
}

// ============================================================================
// Agent Loop 核心 — 对应 TS 版 query.ts 的 while(true) 循环
// ============================================================================

// Run 运行 Agent（非交互模式）
func (a *Agent) Run(prompt string) (*RunResult, error) {
	return a.RunWithContext(context.Background(), prompt, func(text string) {
		// 非交互模式默认不输出流式文本
	}, nil, nil)
}

// RunWithCallback 运行 Agent（带流式回调，向后兼容）
// onText: 流式文本回调
// onToolUse: 工具调用开始回调（打印工具名称和输入参数）
// onToolResult: 工具执行完成回调（打印工具输出结果）
func (a *Agent) RunWithCallback(prompt string, onText func(string), onToolUse func(name string, input json.RawMessage), onToolResult func(name string, result string, isError bool)) (*RunResult, error) {
	return a.RunWithContext(context.Background(), prompt, onText, onToolUse, onToolResult)
}

// RunWithContext 运行 Agent（带 context 支持取消 + 流式回调）
// ctx 用于支持 Ctrl+C 中断正在执行的 API 调用和工具
func (a *Agent) RunWithContext(ctx context.Context, prompt string, onText func(string), onToolUse func(name string, input json.RawMessage), onToolResult func(name string, result string, isError bool)) (*RunResult, error) {
	// 添加用户消息
	a.messages = append(a.messages, api.Message{
		Role: "user",
		Content: []api.ContentBlock{
			{Type: "text", Text: prompt},
		},
	})

	systemPrompt := a.buildSystemPrompt()
	totalUsage := api.Usage{}
	turnCount := 0
	compacted := false
	compactMsg := ""

	// ===== Agent Loop: while(true) =====
	for {
		// 检查 context 是否已取消（Ctrl+C）
		select {
		case <-ctx.Done():
			a.autoSaveSession(totalUsage)
			return &RunResult{
				Messages:   a.messages,
				StopReason: "interrupted",
				TotalUsage: totalUsage,
				Compacted:  compacted,
				CompactMsg: compactMsg,
			}, ctx.Err()
		default:
		}

		turnCount++

		// 检查最大轮次
		if a.config.MaxTurns > 0 && turnCount > a.config.MaxTurns {
			// 自动保存会话
			a.autoSaveSession(totalUsage)
			return &RunResult{
				Messages:   a.messages,
				StopReason: "max_turns",
				TotalUsage: totalUsage,
				Compacted:  compacted,
				CompactMsg: compactMsg,
			}, nil
		}

		// ===== 上下文压缩检查（每轮 API 调用前） =====
		if a.config.CompactManager != nil && a.config.CompactManager.NeedsCompact() {
			newMessages, result, err := a.config.CompactManager.CompactIfNeeded(ctx, a.messages, systemPrompt)
			if err == nil && result != nil {
				a.messages = newMessages
				compacted = true
				compactMsg = fmt.Sprintf("策略: %s, 压缩前 token: %d", result.Strategy, result.TokensBefore)
				if a.config.Verbose {
					fmt.Fprintf(os.Stderr, "📦 上下文已压缩 (%s)\n", compactMsg)
				}
			}
		}

		// 构建 API 请求
		req := api.CreateRequest{
			Model:     a.config.Client.GetModel(),
			MaxTokens: 16384,
			System:    systemPrompt,
			Messages:  a.messages,
			Tools:     a.config.Tools.ToAPIDefs(),
		}

		// 收集本轮响应
		var textParts []string
		var toolCalls []tools.ToolCall
		var stopReason string
		var usage api.Usage

		// ===== 错误恢复状态机 =====
		recovery := NewErrorRecovery()

		// 流式调用 API（带错误恢复）
	APIRetry:
		err := a.config.Client.CreateMessageStream(ctx, req, api.StreamCallbacks{
			OnText: func(text string) {
				textParts = append(textParts, text)
				if onText != nil {
					onText(text)
				}
			},
			OnToolUse: func(id, name string, input json.RawMessage) {
				toolCalls = append(toolCalls, tools.ToolCall{
					ID:    id,
					Name:  name,
					Input: input,
				})
				if onToolUse != nil {
					onToolUse(name, input)
				}
			},
			OnStop: func(reason string) {
				stopReason = reason
			},
			OnUsage: func(u api.Usage) {
				usage = u
				totalUsage.InputTokens += u.InputTokens
				totalUsage.OutputTokens += u.OutputTokens

				// 更新压缩管理器的 token 计数
				if a.config.CompactManager != nil {
					a.config.CompactManager.UpdateTokenCount(u.InputTokens)
				}
			},
			OnError: func(err error) {
				fmt.Fprintf(os.Stderr, "API 错误: %v\n", err)
			},
		})

		if err != nil {
			// 错误恢复
			errType := ClassifyError(err)
			decision := recovery.Decide(errType)

			switch decision.Action {
			case ActionRetry:
				if a.config.Verbose {
					fmt.Fprintf(os.Stderr, "🔄 %s\n", decision.Message)
				}
				if decision.Delay > 0 {
					time.Sleep(decision.Delay)
				}
				// 重置响应收集器
				textParts = nil
				toolCalls = nil
				stopReason = ""
				goto APIRetry

			case ActionCompact:
				if a.config.CompactManager != nil {
					if a.config.Verbose {
						fmt.Fprintf(os.Stderr, "📦 %s\n", decision.Message)
					}
					newMessages, result, compactErr := a.config.CompactManager.ForceCompact(ctx, a.messages, systemPrompt)
					if compactErr == nil && result != nil {
						a.messages = newMessages
						compacted = true
						compactMsg = fmt.Sprintf("策略: %s, 压缩前 token: %d", result.Strategy, result.TokensBefore)
						req.Messages = a.messages
						// 重置响应收集器
						textParts = nil
						toolCalls = nil
						stopReason = ""
						goto APIRetry
					}
				}
				return nil, fmt.Errorf("API 调用失败 (上下文过长，压缩失败): %w", err)

			case ActionInjectMessage:
				// max_output_tokens 恢复：注入恢复消息继续
				if a.config.Verbose {
					fmt.Fprintf(os.Stderr, "🔄 %s\n", decision.Message)
				}
				// 注入恢复消息作为用户消息
				a.messages = append(a.messages, api.Message{
					Role: "user",
					Content: []api.ContentBlock{
						{Type: "text", Text: decision.Message},
					},
				})
				continue // 继续 Agent Loop

			default: // ActionFail
				return nil, fmt.Errorf("API 调用失败: %s — %w", decision.Message, err)
			}
		}

		// 构建 assistant 消息
		var assistantContent []api.ContentBlock
		fullText := strings.Join(textParts, "")
		if fullText != "" {
			assistantContent = append(assistantContent, api.ContentBlock{
				Type: "text",
				Text: fullText,
			})
		}
		for _, tc := range toolCalls {
			assistantContent = append(assistantContent, api.ContentBlock{
				Type:  "tool_use",
				ID:    tc.ID,
				Name:  tc.Name,
				Input: tc.Input,
			})
		}

		a.messages = append(a.messages, api.Message{
			Role:    "assistant",
			Content: assistantContent,
		})

		// ===== 终止判断 =====
		// 如果没有工具调用（end_turn），循环结束
		if stopReason == "end_turn" || len(toolCalls) == 0 {
			// 自动保存会话
			a.autoSaveSession(totalUsage)
			return &RunResult{
				Messages:   a.messages,
				StopReason: stopReason,
				TotalUsage: totalUsage,
				Compacted:  compacted,
				CompactMsg: compactMsg,
			}, nil
		}

		// ===== 工具执行 =====
		var toolResults []api.ContentBlock

		for _, tc := range toolCalls {
			// 检查 context 是否已取消
			select {
			case <-ctx.Done():
				a.autoSaveSession(totalUsage)
				return &RunResult{
					Messages:   a.messages,
					StopReason: "interrupted",
					TotalUsage: totalUsage,
					Compacted:  compacted,
					CompactMsg: compactMsg,
				}, ctx.Err()
			default:
			}

			tool, ok := a.config.Tools.Get(tc.Name)
			if !ok {
				toolResults = append(toolResults, api.ContentBlock{
					Type:      "tool_result",
					ToolUseID: tc.ID,
					Content:   fmt.Sprintf("未知工具: %s", tc.Name),
					IsError:   true,
				})
				continue
			}

			// 权限检查
			log.Printf("[Agent] 权限检查: tool=%s", tc.Name)
			decision := a.config.Permissions.Check(tool, tc.Input)
			log.Printf("[Agent] 权限结果: %v", decision)
			switch decision {
			case permission.Deny:
				log.Printf("[Agent] 权限拒绝: %s", tc.Name)
				toolResults = append(toolResults, api.ContentBlock{
					Type:      "tool_result",
					ToolUseID: tc.ID,
					Content:   "权限被拒绝: 该工具已被禁止使用",
					IsError:   true,
				})
				continue
			case permission.Ask:
				log.Printf("[Agent] 请求用户授权: %s", tc.Name)
				if !a.config.Permissions.RequestPermission(tool, tc.Input) {
					log.Printf("[Agent] 用户拒绝授权: %s", tc.Name)
					toolResults = append(toolResults, api.ContentBlock{
						Type:      "tool_result",
						ToolUseID: tc.ID,
						Content:   "用户拒绝了该操作",
						IsError:   true,
					})
					continue
				}
				log.Printf("[Agent] 用户已授权: %s", tc.Name)
			}

			// ===== PreToolUse Hook =====
			if a.config.HookManager != nil {
				var inputData interface{}
				_ = json.Unmarshal(tc.Input, &inputData)
				hookResults := a.config.HookManager.RunPreToolUse(ctx, tc.Name, inputData)
				blocked := false
				for _, hr := range hookResults {
					if hr.Blocked {
						toolResults = append(toolResults, api.ContentBlock{
							Type:      "tool_result",
							ToolUseID: tc.ID,
							Content:   fmt.Sprintf("Hook 阻止了操作: %s", hr.Message),
							IsError:   true,
						})
						blocked = true
						break
					}
				}
				if blocked {
					continue
				}
			}

			// 执行工具
			log.Printf("[Agent] 开始执行工具: %s", tool.UserFacingName(tc.Input))
			if a.config.Verbose {
				fmt.Fprintf(os.Stderr, "🔧 执行工具: %s\n", tool.UserFacingName(tc.Input))
			}

			toolStart := time.Now()
			result, err := tool.Call(ctx, tc.Input)
			toolElapsed := time.Since(toolStart)
			log.Printf("[Agent] 工具执行完成: %s, 耗时: %v, err: %v", tc.Name, toolElapsed, err)
			if err != nil {
				errMsg := fmt.Sprintf("工具执行错误: %v", err)
				toolResults = append(toolResults, api.ContentBlock{
					Type:      "tool_result",
					ToolUseID: tc.ID,
					Content:   errMsg,
					IsError:   true,
				})
				if onToolResult != nil {
					onToolResult(tc.Name, errMsg, true)
				}
			} else {
				toolResults = append(toolResults, api.ContentBlock{
					Type:      "tool_result",
					ToolUseID: tc.ID,
					Content:   result.Output,
					IsError:   result.IsError,
				})
				if onToolResult != nil {
					onToolResult(tc.Name, result.Output, result.IsError)
				}

				// ===== PostToolUse Hook =====
				if a.config.HookManager != nil {
					var inputData interface{}
					_ = json.Unmarshal(tc.Input, &inputData)
					a.config.HookManager.RunPostToolUse(ctx, tc.Name, inputData, result.Output)
				}
			}
		}

		// 添加工具结果消息
		a.messages = append(a.messages, api.Message{
			Role:    "user",
			Content: toolResults,
		})

		// 继续循环（下一轮 API 调用）
		_ = usage
	}
}

// autoSaveSession 自动保存会话
func (a *Agent) autoSaveSession(usage api.Usage) {
	if a.config.SessionManager != nil {
		a.config.SessionManager.UpdateMessages(a.messages, usage)
		a.config.SessionManager.AutoSave()
	}
}

// ForceCompact 强制执行上下文压缩（用于 /compact 命令）
func (a *Agent) ForceCompact() (string, error) {
	if a.config.CompactManager == nil {
		return "", fmt.Errorf("上下文压缩未启用")
	}

	ctx := context.Background()
	systemPrompt := a.buildSystemPrompt()

	newMessages, result, err := a.config.CompactManager.ForceCompact(ctx, a.messages, systemPrompt)
	if err != nil {
		return "", err
	}

	oldCount := len(a.messages)
	a.messages = newMessages

	return fmt.Sprintf("压缩完成: %d → %d 条消息 (策略: %s)", oldCount, len(newMessages), result.Strategy), nil
}

// GetMessages 获取当前消息列表（用于会话管理）
func (a *Agent) GetMessages() []api.Message {
	return a.messages
}

// SetMessages 设置消息列表（用于会话恢复）
func (a *Agent) SetMessages(messages []api.Message) {
	a.messages = messages
}

// SetClient 替换 API 客户端（用于运行时切换模型）
func (a *Agent) SetClient(client *api.Client) {
	a.config.Client = client
}

// SetProvider 设置当前 provider 名称
func (a *Agent) SetProvider(provider string) {
	a.config.Provider = provider
}

// getIdentityPrompt 根据 provider 返回对应的身份描述
func (a *Agent) getIdentityPrompt() string {
	switch a.config.Provider {
	case "gemini", "google":
		return "你是一个由 Google 提供的 AI 助手。"
	case "deepseek":
		return "你是一个由 DeepSeek 提供的 AI 助手。"
	case "openai":
		return "你是一个由 OpenAI 提供的 AI 助手。"
	default:
		return "你是 Claude，一个由 Anthropic 创建的 AI 助手。"
	}
}

// Reset 重置消息历史
func (a *Agent) Reset() {
	a.messages = make([]api.Message, 0)
}

// AddUserMessage 添加用户消息（用于 REPL 模式）
func (a *Agent) AddUserMessage(text string) {
	a.messages = append(a.messages, api.Message{
		Role: "user",
		Content: []api.ContentBlock{
			{Type: "text", Text: text},
		},
	})
}

// SetVerbose 设置详细输出模式
func (a *Agent) SetVerbose(verbose bool) {
	a.config.Verbose = verbose
}

// ============================================================================
// SubAgentRunner — 子 Agent 运行器（实现 tools.SubAgentRunner 接口）
// ============================================================================

// SubAgentRunnerImpl 子 Agent 运行器实现
// 通过持有父 Agent 的配置来创建独立的子 Agent
type SubAgentRunnerImpl struct {
	ParentConfig Config
}

// NewSubAgentRunner 创建子 Agent 运行器
func NewSubAgentRunner(parentConfig Config) *SubAgentRunnerImpl {
	return &SubAgentRunnerImpl{ParentConfig: parentConfig}
}

// RunSubAgent 创建并运行一个子 Agent
func (r *SubAgentRunnerImpl) RunSubAgent(ctx context.Context, prompt string, maxTurns int) (output string, inputTokens, outputTokens int, err error) {
	// 创建子 Agent — 共享 API Client 和工具，但独立消息历史
	subAgent := New(Config{
		Client:      r.ParentConfig.Client,
		Tools:       r.ParentConfig.Tools,
		Permissions:  r.ParentConfig.Permissions,
		MaxTurns:    maxTurns,
		Verbose:     r.ParentConfig.Verbose,
		// 子 Agent 不使用上下文压缩和会话持久化
		CompactManager: nil,
		SessionManager: nil,
	})

	// 运行子 Agent（静默模式，不输出流式文本）
	result, err := subAgent.Run(prompt)
	if err != nil {
		return "", 0, 0, err
	}

	finalText := result.FinalText()
	if finalText == "" {
		finalText = "(子 Agent 完成但未返回输出)"
	}

	return finalText, result.TotalUsage.InputTokens, result.TotalUsage.OutputTokens, nil
}
