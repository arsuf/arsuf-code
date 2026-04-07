package agent

import (
	"fmt"
	"strings"
	"time"
)

// ============================================================================
// 错误恢复状态机 — 对应 TS 版 query.ts 的 7 种 transition reason
// ============================================================================

// ErrorType API 错误类型
type ErrorType string

const (
	ErrorPromptTooLong  ErrorType = "prompt_too_long"
	ErrorMaxOutputTokens ErrorType = "max_output_tokens"
	ErrorRateLimit      ErrorType = "rate_limit"
	ErrorServerError    ErrorType = "server_error"
	ErrorAuth           ErrorType = "auth_error"
	ErrorNetwork        ErrorType = "network_error"
	ErrorUnknown        ErrorType = "unknown"
)

// RecoveryAction 恢复动作
type RecoveryAction string

const (
	ActionRetry         RecoveryAction = "retry"          // 直接重试
	ActionCompact       RecoveryAction = "compact"        // 压缩上下文后重试
	ActionInjectMessage RecoveryAction = "inject_message" // 注入恢复消息后继续
	ActionFail          RecoveryAction = "fail"           // 不可恢复，终止
)

// RecoveryDecision 恢复决策
type RecoveryDecision struct {
	Action  RecoveryAction
	Message string // 注入的恢复消息（ActionInjectMessage 时使用）
	Delay   time.Duration // 重试延迟（ActionRetry 时使用）
}

// ErrorRecovery 错误恢复状态机
type ErrorRecovery struct {
	maxOutputTokensRetries int // max_output_tokens 恢复次数
	rateLimitRetries       int // rate_limit 重试次数
	serverErrorRetries     int // server_error 重试次数
	compactAttempted       bool // 是否已尝试压缩
}

// NewErrorRecovery 创建错误恢复状态机
func NewErrorRecovery() *ErrorRecovery {
	return &ErrorRecovery{}
}

const (
	maxOutputTokensRecoveryLimit = 3  // max_output_tokens 最大恢复次数
	rateLimitRetryLimit          = 3  // rate_limit 最大重试次数
	serverErrorRetryLimit        = 2  // server_error 最大重试次数
)

// ClassifyError 分类 API 错误
func ClassifyError(err error) ErrorType {
	if err == nil {
		return ErrorUnknown
	}

	msg := strings.ToLower(err.Error())

	// prompt_too_long
	if strings.Contains(msg, "prompt is too long") ||
		strings.Contains(msg, "prompt_too_long") ||
		strings.Contains(msg, "context length exceeded") ||
		strings.Contains(msg, "maximum context length") {
		return ErrorPromptTooLong
	}

	// max_output_tokens
	if strings.Contains(msg, "max_output_tokens") ||
		strings.Contains(msg, "max_tokens") ||
		strings.Contains(msg, "maximum output") {
		return ErrorMaxOutputTokens
	}

	// rate_limit
	if strings.Contains(msg, "rate limit") ||
		strings.Contains(msg, "429") ||
		strings.Contains(msg, "too many requests") ||
		strings.Contains(msg, "quota exceeded") {
		return ErrorRateLimit
	}

	// auth_error
	if strings.Contains(msg, "401") ||
		strings.Contains(msg, "403") ||
		strings.Contains(msg, "unauthorized") ||
		strings.Contains(msg, "forbidden") ||
		strings.Contains(msg, "invalid api key") ||
		strings.Contains(msg, "authentication") {
		return ErrorAuth
	}

	// server_error
	if strings.Contains(msg, "500") ||
		strings.Contains(msg, "502") ||
		strings.Contains(msg, "503") ||
		strings.Contains(msg, "overloaded") ||
		strings.Contains(msg, "internal server error") ||
		strings.Contains(msg, "service unavailable") {
		return ErrorServerError
	}

	// network_error
	if strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "no such host") ||
		strings.Contains(msg, "network") ||
		strings.Contains(msg, "eof") {
		return ErrorNetwork
	}

	return ErrorUnknown
}

// Decide 根据错误类型决定恢复策略
func (r *ErrorRecovery) Decide(errType ErrorType) RecoveryDecision {
	switch errType {
	case ErrorPromptTooLong:
		if !r.compactAttempted {
			r.compactAttempted = true
			return RecoveryDecision{
				Action:  ActionCompact,
				Message: "上下文过长，正在压缩...",
			}
		}
		return RecoveryDecision{
			Action:  ActionFail,
			Message: "上下文过长且压缩后仍然超限，请使用 /clear 清除对话或 /compact 手动压缩",
		}

	case ErrorMaxOutputTokens:
		r.maxOutputTokensRetries++
		if r.maxOutputTokensRetries <= maxOutputTokensRecoveryLimit {
			return RecoveryDecision{
				Action: ActionInjectMessage,
				Message: "Output token limit hit. Resume directly — no apology, no recap. " +
					"Pick up mid-thought if that is where the cut happened. " +
					"Break remaining work into smaller pieces.",
			}
		}
		return RecoveryDecision{
			Action:  ActionFail,
			Message: fmt.Sprintf("输出 token 超限，已重试 %d 次仍未完成", maxOutputTokensRecoveryLimit),
		}

	case ErrorRateLimit:
		r.rateLimitRetries++
		if r.rateLimitRetries <= rateLimitRetryLimit {
			delay := time.Duration(r.rateLimitRetries*10) * time.Second
			return RecoveryDecision{
				Action:  ActionRetry,
				Message: fmt.Sprintf("触发速率限制，%s 后重试 (%d/%d)...", delay, r.rateLimitRetries, rateLimitRetryLimit),
				Delay:   delay,
			}
		}
		return RecoveryDecision{
			Action:  ActionFail,
			Message: "速率限制，已达最大重试次数",
		}

	case ErrorServerError:
		r.serverErrorRetries++
		if r.serverErrorRetries <= serverErrorRetryLimit {
			delay := time.Duration(r.serverErrorRetries*5) * time.Second
			return RecoveryDecision{
				Action:  ActionRetry,
				Message: fmt.Sprintf("服务器错误，%s 后重试 (%d/%d)...", delay, r.serverErrorRetries, serverErrorRetryLimit),
				Delay:   delay,
			}
		}
		return RecoveryDecision{
			Action:  ActionFail,
			Message: "服务器错误，已达最大重试次数",
		}

	case ErrorNetwork:
		r.serverErrorRetries++
		if r.serverErrorRetries <= serverErrorRetryLimit {
			delay := time.Duration(r.serverErrorRetries*3) * time.Second
			return RecoveryDecision{
				Action:  ActionRetry,
				Message: fmt.Sprintf("网络错误，%s 后重试 (%d/%d)...", delay, r.serverErrorRetries, serverErrorRetryLimit),
				Delay:   delay,
			}
		}
		return RecoveryDecision{
			Action:  ActionFail,
			Message: "网络错误，已达最大重试次数",
		}

	case ErrorAuth:
		return RecoveryDecision{
			Action:  ActionFail,
			Message: "认证失败，请检查 API Key 是否正确",
		}

	default:
		return RecoveryDecision{
			Action:  ActionFail,
			Message: "未知错误",
		}
	}
}

// Reset 重置恢复状态（新一轮对话时调用）
func (r *ErrorRecovery) Reset() {
	r.maxOutputTokensRetries = 0
	r.rateLimitRetries = 0
	r.serverErrorRetries = 0
	r.compactAttempted = false
}
