package ui

import (
	"fmt"
	"strings"
	"sync"
)

// ============================================================================
// 费用统计 — 按模型计算 token 费用
// ============================================================================

// modelPricing 模型定价（每百万 token 的美元价格）
type modelPricing struct {
	InputPerMillion  float64
	OutputPerMillion float64
}

// 已知模型定价表（2026 年价格）
var knownPricing = map[string]modelPricing{
	// Anthropic
	"claude-sonnet-4-20250514":    {InputPerMillion: 3.0, OutputPerMillion: 15.0},
	"claude-opus-4-20250514":      {InputPerMillion: 15.0, OutputPerMillion: 75.0},
	"claude-haiku-3-5-20241022":   {InputPerMillion: 0.8, OutputPerMillion: 4.0},
	"claude-3-5-sonnet-20241022":  {InputPerMillion: 3.0, OutputPerMillion: 15.0},
	// OpenAI
	"gpt-4o":      {InputPerMillion: 2.5, OutputPerMillion: 10.0},
	"gpt-4o-mini": {InputPerMillion: 0.15, OutputPerMillion: 0.6},
	"gpt-4-turbo": {InputPerMillion: 10.0, OutputPerMillion: 30.0},
	"o1":          {InputPerMillion: 15.0, OutputPerMillion: 60.0},
	"o1-mini":     {InputPerMillion: 3.0, OutputPerMillion: 12.0},
	// DeepSeek
	"deepseek-chat":     {InputPerMillion: 0.27, OutputPerMillion: 1.10},
	"deepseek-reasoner": {InputPerMillion: 0.55, OutputPerMillion: 2.19},
}

// CostTracker 费用追踪器
type CostTracker struct {
	mu           sync.Mutex
	model        string
	totalInput   int
	totalOutput  int
	sessionInput int
	sessionOutput int
}

// NewCostTracker 创建费用追踪器
func NewCostTracker(model string) *CostTracker {
	return &CostTracker{model: model}
}

// SetModel 设置当前模型
func (ct *CostTracker) SetModel(model string) {
	ct.mu.Lock()
	defer ct.mu.Unlock()
	ct.model = model
}

// AddUsage 添加 token 使用量
func (ct *CostTracker) AddUsage(inputTokens, outputTokens int) {
	ct.mu.Lock()
	defer ct.mu.Unlock()
	ct.totalInput += inputTokens
	ct.totalOutput += outputTokens
	ct.sessionInput += inputTokens
	ct.sessionOutput += outputTokens
}

// ResetSession 重置会话统计（保留总计）
func (ct *CostTracker) ResetSession() {
	ct.mu.Lock()
	defer ct.mu.Unlock()
	ct.sessionInput = 0
	ct.sessionOutput = 0
}

// GetPricing 获取当前模型的定价
func (ct *CostTracker) GetPricing() (modelPricing, bool) {
	ct.mu.Lock()
	model := ct.model
	ct.mu.Unlock()

	// 精确匹配
	if p, ok := knownPricing[model]; ok {
		return p, true
	}

	// 模糊匹配（模型名可能包含版本后缀）
	for name, p := range knownPricing {
		if strings.HasPrefix(model, name) || strings.HasPrefix(name, model) {
			return p, true
		}
	}

	return modelPricing{}, false
}

// FormatCost 格式化费用显示
func (ct *CostTracker) FormatCost() string {
	ct.mu.Lock()
	model := ct.model
	totalIn := ct.totalInput
	totalOut := ct.totalOutput
	sessIn := ct.sessionInput
	sessOut := ct.sessionOutput
	ct.mu.Unlock()

	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("\n%s费用统计%s\n\n", colorBold, colorReset))
	sb.WriteString(fmt.Sprintf("  %s模型:%s  %s\n", colorGray, colorReset, model))
	sb.WriteString(fmt.Sprintf("\n  %s本次会话:%s\n", colorBold, colorReset))
	sb.WriteString(fmt.Sprintf("    输入 tokens:  %s%d%s\n", colorCyan, sessIn, colorReset))
	sb.WriteString(fmt.Sprintf("    输出 tokens:  %s%d%s\n", colorCyan, sessOut, colorReset))

	sb.WriteString(fmt.Sprintf("\n  %s累计总计:%s\n", colorBold, colorReset))
	sb.WriteString(fmt.Sprintf("    输入 tokens:  %s%d%s\n", colorCyan, totalIn, colorReset))
	sb.WriteString(fmt.Sprintf("    输出 tokens:  %s%d%s\n", colorCyan, totalOut, colorReset))

	// 计算费用
	pricing, hasPricing := ct.GetPricing()
	if hasPricing {
		sessCost := float64(sessIn)/1_000_000*pricing.InputPerMillion +
			float64(sessOut)/1_000_000*pricing.OutputPerMillion
		totalCost := float64(totalIn)/1_000_000*pricing.InputPerMillion +
			float64(totalOut)/1_000_000*pricing.OutputPerMillion

		sb.WriteString(fmt.Sprintf("\n  %s费用估算:%s\n", colorBold, colorReset))
		sb.WriteString(fmt.Sprintf("    本次会话:  %s$%.4f%s\n", colorGreen, sessCost, colorReset))
		sb.WriteString(fmt.Sprintf("    累计总计:  %s$%.4f%s\n", colorGreen, totalCost, colorReset))
		sb.WriteString(fmt.Sprintf("\n  %s定价: 输入 $%.2f/M tokens, 输出 $%.2f/M tokens%s\n",
			colorGray, pricing.InputPerMillion, pricing.OutputPerMillion, colorReset))
	} else {
		sb.WriteString(fmt.Sprintf("\n  %s(未知模型定价，无法估算费用)%s\n", colorGray, colorReset))
	}

	return sb.String()
}

// FormatExitSummary 格式化退出时的简洁费用汇总（一行）
func (ct *CostTracker) FormatExitSummary() string {
	ct.mu.Lock()
	sessIn := ct.sessionInput
	sessOut := ct.sessionOutput
	ct.mu.Unlock()

	// 没有任何使用量时不显示
	if sessIn == 0 && sessOut == 0 {
		return ""
	}

	summary := fmt.Sprintf("%s本次会话: 输入 %d tokens, 输出 %d tokens",
		colorGray, sessIn, sessOut)

	// 尝试计算费用
	pricing, hasPricing := ct.GetPricing()
	if hasPricing {
		cost := float64(sessIn)/1_000_000*pricing.InputPerMillion +
			float64(sessOut)/1_000_000*pricing.OutputPerMillion
		summary += fmt.Sprintf(", 费用 ~$%.4f", cost)
	}

	summary += colorReset
	return summary
}
