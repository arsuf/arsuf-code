package context

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/anthropics/arsuf-code/internal/api"
)

// ============================================================================
// 上下文压缩管理器 — 对应 TS 版 services/compact/
// 三层渐进式压缩：
//   1. Microcompact — 旧 tool_result 摘要化
//   2. Tool Result Budget — 限制单条工具结果大小
//   3. Auto Compact — token 超限时 LLM 摘要压缩
// ============================================================================

// CompactConfig 压缩配置
type CompactConfig struct {
	// MaxContextTokens 上下文 token 上限，超过此值触发 Auto Compact
	// 默认 100000（100K），可根据模型调整
	MaxContextTokens int

	// ToolResultMaxLen 单条工具结果最大字符数
	// 超过此值会被截断，默认 30000
	ToolResultMaxLen int

	// MicrocompactThreshold 消息数量阈值
	// 超过此数量的旧消息中的 tool_result 会被摘要化，默认 6
	MicrocompactThreshold int

	// Client API 客户端，用于 Auto Compact 时调用 LLM 生成摘要
	Client *api.Client

	// Verbose 是否输出压缩日志
	Verbose bool
}

// DefaultCompactConfig 返回默认压缩配置
func DefaultCompactConfig() CompactConfig {
	return CompactConfig{
		MaxContextTokens:      100000,
		ToolResultMaxLen:      30000,
		MicrocompactThreshold: 6,
	}
}

// CompactManager 上下文压缩管理器
type CompactManager struct {
	config CompactConfig

	// lastInputTokens 上一次 API 调用返回的 input_tokens
	lastInputTokens int
}

// NewCompactManager 创建压缩管理器
func NewCompactManager(cfg CompactConfig) *CompactManager {
	return &CompactManager{
		config: cfg,
	}
}

// UpdateTokenCount 更新 token 计数（每次 API 调用后更新）
func (cm *CompactManager) UpdateTokenCount(inputTokens int) {
	cm.lastInputTokens = inputTokens
}

// GetLastInputTokens 获取上一次的 input token 数
func (cm *CompactManager) GetLastInputTokens() int {
	return cm.lastInputTokens
}

// NeedsCompact 判断是否需要压缩
func (cm *CompactManager) NeedsCompact() bool {
	return cm.lastInputTokens > cm.config.MaxContextTokens
}

// CompactResult 压缩结果
type CompactResult struct {
	// Messages 压缩后的消息列表
	Messages []api.Message

	// Strategy 使用的压缩策略
	Strategy string

	// TokensBefore 压缩前的 token 数
	TokensBefore int

	// Summary 如果使用了 Auto Compact，这是生成的摘要
	Summary string
}

// ============================================================================
// 第1层：Microcompact — 旧 tool_result 摘要化
// 对应 TS 版 microcompactMessages()
// ============================================================================

// Microcompact 将旧的 tool_result 替换为简短摘要
// 保留最近 threshold 条消息不动，只压缩更早的消息
func (cm *CompactManager) Microcompact(messages []api.Message) []api.Message {
	if len(messages) <= cm.config.MicrocompactThreshold {
		return messages
	}

	// 复制消息列表
	result := make([]api.Message, len(messages))
	copy(result, messages)

	// 只处理 threshold 之前的消息
	cutoff := len(messages) - cm.config.MicrocompactThreshold

	compactedCount := 0
	for i := 0; i < cutoff; i++ {
		msg := &result[i]
		if msg.Role != "user" {
			continue
		}

		newContent := make([]api.ContentBlock, 0, len(msg.Content))
		for _, block := range msg.Content {
			if block.Type == "tool_result" {
				// 将 tool_result 替换为简短摘要
				summary := microcompactToolResult(block)
				newContent = append(newContent, api.ContentBlock{
					Type:      "tool_result",
					ToolUseID: block.ToolUseID,
					Content:   summary,
					IsError:   block.IsError,
				})
				compactedCount++
			} else {
				newContent = append(newContent, block)
			}
		}
		msg.Content = newContent
	}

	if cm.config.Verbose && compactedCount > 0 {
		fmt.Printf("  [microcompact] 压缩了 %d 条旧 tool_result\n", compactedCount)
	}

	return result
}

// microcompactToolResult 将单条 tool_result 压缩为简短摘要
func microcompactToolResult(block api.ContentBlock) string {
	content := ""
	switch v := block.Content.(type) {
	case string:
		content = v
	default:
		data, _ := json.Marshal(v)
		content = string(data)
	}

	if len(content) <= 200 {
		return content // 短内容不压缩
	}

	// 生成摘要：保留前 100 字符 + 后 50 字符
	prefix := content[:100]
	suffix := content[len(content)-50:]
	return fmt.Sprintf("%s\n... [已压缩，原始 %d 字符] ...\n%s", prefix, len(content), suffix)
}

// ============================================================================
// 第2层：Tool Result Budget — 限制单条工具结果大小
// 对应 TS 版 applyToolResultBudget()
// ============================================================================

// ApplyToolResultBudget 限制所有 tool_result 的大小
func (cm *CompactManager) ApplyToolResultBudget(messages []api.Message) []api.Message {
	maxLen := cm.config.ToolResultMaxLen
	if maxLen <= 0 {
		return messages
	}

	result := make([]api.Message, len(messages))
	copy(result, messages)

	truncatedCount := 0
	for i := range result {
		msg := &result[i]
		if msg.Role != "user" {
			continue
		}

		newContent := make([]api.ContentBlock, 0, len(msg.Content))
		for _, block := range msg.Content {
			if block.Type == "tool_result" {
				block = truncateToolResult(block, maxLen)
				if block.IsError {
					truncatedCount++
				}
			}
			newContent = append(newContent, block)
		}
		msg.Content = newContent
	}

	if cm.config.Verbose && truncatedCount > 0 {
		fmt.Printf("  [budget] 截断了 %d 条超长 tool_result\n", truncatedCount)
	}

	return result
}

// truncateToolResult 截断超长的 tool_result
func truncateToolResult(block api.ContentBlock, maxLen int) api.ContentBlock {
	content := ""
	switch v := block.Content.(type) {
	case string:
		content = v
	default:
		return block // 非字符串内容不处理
	}

	if len(content) <= maxLen {
		return block
	}

	// 保留头部和尾部
	headLen := maxLen * 2 / 3
	tailLen := maxLen / 3
	truncated := content[:headLen] +
		fmt.Sprintf("\n\n... [内容已截断: 原始 %d 字符，保留前 %d + 后 %d 字符] ...\n\n", len(content), headLen, tailLen) +
		content[len(content)-tailLen:]

	block.Content = truncated
	return block
}

// ============================================================================
// 第3层：Auto Compact — LLM 摘要压缩
// 对应 TS 版 autoCompactIfNeeded()
// ============================================================================

// AutoCompact 使用 LLM 对整个对话历史生成摘要，然后替换为摘要
func (cm *CompactManager) AutoCompact(ctx context.Context, messages []api.Message, systemPrompt string) (*CompactResult, error) {
	if cm.config.Client == nil {
		return nil, fmt.Errorf("Auto Compact 需要 API Client")
	}

	// 构建摘要请求
	summaryPrompt := buildSummaryPrompt(messages)

	// 调用 LLM 生成摘要
	var summaryParts []string
	err := cm.config.Client.CreateMessageStream(ctx, api.CreateRequest{
		Model:     cm.config.Client.GetModel(),
		MaxTokens: 4096,
		System:    "你是一个对话摘要助手。请将以下对话历史压缩为简洁的摘要，保留关键信息：已完成的操作、重要的文件路径、代码变更、用户的意图和偏好。摘要应该让后续对话能够无缝继续。",
		Messages: []api.Message{
			{
				Role: "user",
				Content: []api.ContentBlock{
					{Type: "text", Text: summaryPrompt},
				},
			},
		},
	}, api.StreamCallbacks{
		OnText: func(text string) {
			summaryParts = append(summaryParts, text)
		},
		OnError: func(err error) {
			fmt.Printf("  [auto-compact] 摘要生成错误: %v\n", err)
		},
	})

	if err != nil {
		return nil, fmt.Errorf("Auto Compact 摘要生成失败: %w", err)
	}

	summary := strings.Join(summaryParts, "")

	// 构建压缩后的消息：一条摘要 + 保留最近的用户消息
	compactedMessages := []api.Message{
		{
			Role: "user",
			Content: []api.ContentBlock{
				{
					Type: "text",
					Text: fmt.Sprintf("[对话历史摘要]\n%s\n\n请基于以上摘要继续对话。", summary),
				},
			},
		},
		{
			Role: "assistant",
			Content: []api.ContentBlock{
				{
					Type: "text",
					Text: "好的，我已了解之前的对话内容。请继续。",
				},
			},
		},
	}

	// 保留最近 2 轮对话（4 条消息）
	recentCount := 4
	if recentCount > len(messages) {
		recentCount = len(messages)
	}
	recentMessages := messages[len(messages)-recentCount:]
	compactedMessages = append(compactedMessages, recentMessages...)

	return &CompactResult{
		Messages:     compactedMessages,
		Strategy:     "auto_compact",
		TokensBefore: cm.lastInputTokens,
		Summary:      summary,
	}, nil
}

// buildSummaryPrompt 构建摘要请求的提示词
func buildSummaryPrompt(messages []api.Message) string {
	var sb strings.Builder
	sb.WriteString("以下是需要摘要的对话历史：\n\n")

	for _, msg := range messages {
		role := msg.Role
		if role == "assistant" {
			role = "助手"
		} else {
			role = "用户"
		}

		for _, block := range msg.Content {
			switch block.Type {
			case "text":
				if block.Text != "" {
					sb.WriteString(fmt.Sprintf("【%s】%s\n\n", role, truncateForSummary(block.Text, 500)))
				}
			case "tool_use":
				sb.WriteString(fmt.Sprintf("【%s 调用工具】%s\n", role, block.Name))
			case "tool_result":
				content := ""
				switch v := block.Content.(type) {
				case string:
					content = v
				}
				if block.IsError {
					sb.WriteString(fmt.Sprintf("【工具错误】%s\n", truncateForSummary(content, 200)))
				} else {
					sb.WriteString(fmt.Sprintf("【工具结果】%s\n", truncateForSummary(content, 200)))
				}
			}
		}
	}

	sb.WriteString("\n请生成简洁的摘要，包含：\n1. 用户的主要目标和意图\n2. 已完成的关键操作\n3. 重要的文件路径和代码变更\n4. 当前的工作状态\n5. 需要注意的问题或约束")

	return sb.String()
}

// truncateForSummary 截断文本用于摘要
func truncateForSummary(text string, maxLen int) string {
	if len(text) <= maxLen {
		return text
	}
	return text[:maxLen] + "..."
}

// ============================================================================
// 渐进式压缩入口 — 按顺序执行三层压缩
// ============================================================================

// CompactIfNeeded 检查并执行必要的压缩
// 返回压缩后的消息列表和压缩结果（如果执行了压缩）
func (cm *CompactManager) CompactIfNeeded(ctx context.Context, messages []api.Message, systemPrompt string) ([]api.Message, *CompactResult, error) {
	if !cm.NeedsCompact() {
		return messages, nil, nil
	}

	if cm.config.Verbose {
		fmt.Printf("  [compact] 上下文 token 数 (%d) 超过阈值 (%d)，开始压缩...\n",
			cm.lastInputTokens, cm.config.MaxContextTokens)
	}

	// 第1层：Microcompact
	messages = cm.Microcompact(messages)

	// 第2层：Tool Result Budget
	messages = cm.ApplyToolResultBudget(messages)

	// 估算压缩后的 token 数（粗略估算：4 字符 ≈ 1 token）
	estimatedTokens := estimateTokens(messages)

	// 如果前两层压缩后仍然超限，执行第3层 Auto Compact
	if estimatedTokens > cm.config.MaxContextTokens {
		if cm.config.Verbose {
			fmt.Printf("  [compact] 前两层压缩后估算 token 数 (%d) 仍超限，执行 Auto Compact...\n", estimatedTokens)
		}

		result, err := cm.AutoCompact(ctx, messages, systemPrompt)
		if err != nil {
			// Auto Compact 失败时，仍然返回前两层压缩的结果
			if cm.config.Verbose {
				fmt.Printf("  [compact] Auto Compact 失败: %v，使用前两层压缩结果\n", err)
			}
			return messages, &CompactResult{
				Messages:     messages,
				Strategy:     "microcompact+budget",
				TokensBefore: cm.lastInputTokens,
			}, nil
		}

		if cm.config.Verbose {
			fmt.Printf("  [compact] Auto Compact 完成，消息数: %d → %d\n", len(messages), len(result.Messages))
		}
		return result.Messages, result, nil
	}

	return messages, &CompactResult{
		Messages:     messages,
		Strategy:     "microcompact+budget",
		TokensBefore: cm.lastInputTokens,
	}, nil
}

// ForceCompact 强制执行完整压缩（用于 /compact 命令）
func (cm *CompactManager) ForceCompact(ctx context.Context, messages []api.Message, systemPrompt string) ([]api.Message, *CompactResult, error) {
	// 先执行前两层
	messages = cm.Microcompact(messages)
	messages = cm.ApplyToolResultBudget(messages)

	// 强制执行 Auto Compact
	result, err := cm.AutoCompact(ctx, messages, systemPrompt)
	if err != nil {
		return messages, nil, err
	}

	return result.Messages, result, nil
}

// estimateTokens 粗略估算消息列表的 token 数
func estimateTokens(messages []api.Message) int {
	totalChars := 0
	for _, msg := range messages {
		for _, block := range msg.Content {
			switch block.Type {
			case "text":
				totalChars += len(block.Text)
			case "tool_use":
				totalChars += len(block.Name) + len(block.Input)
			case "tool_result":
				switch v := block.Content.(type) {
				case string:
					totalChars += len(v)
				default:
					data, _ := json.Marshal(v)
					totalChars += len(data)
				}
			}
		}
	}
	// 粗略估算：4 字符 ≈ 1 token（中文约 2 字符 ≈ 1 token，取平均）
	return totalChars / 3
}
