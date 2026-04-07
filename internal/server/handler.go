package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/arsuf-code/internal/tools"
	"golang.org/x/net/websocket"
)

// ============================================================================
// WebSocket 消息协议
// ============================================================================

// ClientMessage 客户端发送的消息
type ClientMessage struct {
	Type    string `json:"type"`    // "message" | "cancel" | "clear" | "resume" | "permission_response"
	Content string `json:"content"` // 消息内容或命令 / 权限响应 "y" | "n" | "a"
}

// ServerEvent 服务端发送的事件
type ServerEvent struct {
	Type      string      `json:"type"`                // 事件类型
	Content   string      `json:"content,omitempty"`   // 文本内容
	Tool      string      `json:"tool,omitempty"`      // 工具名称
	Summary   string      `json:"summary,omitempty"`   // 摘要
	IsError   bool        `json:"isError,omitempty"`   // 是否错误
	Elapsed   string      `json:"elapsed,omitempty"`   // 耗时
	Tokens    *TokenInfo  `json:"tokens,omitempty"`    // token 信息
	Data      interface{} `json:"data,omitempty"`      // 附加数据
}

// PermissionRequestData 权限请求数据
type PermissionRequestData struct {
	ToolName       string            `json:"toolName"`
	UserFacingName string            `json:"userFacingName"`
	InputSummary   map[string]string `json:"inputSummary"`
}

// TokenInfo token 使用信息
type TokenInfo struct {
	InputTokens  int     `json:"inputTokens"`
	OutputTokens int     `json:"outputTokens"`
	Cost         float64 `json:"cost,omitempty"`
	Compacted    bool    `json:"compacted,omitempty"`
}

// 事件类型常量
const (
	EventText              = "text"               // 流式文本
	EventToolStart         = "tool_start"          // 工具开始执行
	EventToolResult        = "tool_result"         // 工具执行结果
	EventDone              = "done"                // 回合完成
	EventError             = "error"               // 错误
	EventStatus            = "status"              // 状态更新
	EventCleared           = "cleared"             // 会话已清除
	EventPermissionRequest = "permission_request"  // 权限请求（等待前端响应）
)

// ============================================================================
// WebSocket 连接管理
// ============================================================================

// wsConn 封装 WebSocket 连接，支持取消操作和权限请求
type wsConn struct {
	ws       *websocket.Conn
	mu       sync.Mutex
	cancelFn context.CancelFunc // 当前正在执行的操作的取消函数
	permCh   chan string         // 权限响应 channel
}

// send 线程安全地发送事件
func (c *wsConn) send(event ServerEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// 跳过高频的流式文本事件，避免日志刷屏
	if event.Type != EventText {
		log.Printf("[WS] 发送事件: type=%s tool=%s", event.Type, event.Tool)
	}
	_ = websocket.JSON.Send(c.ws, event)
}

// setCancel 设置当前操作的取消函数
func (c *wsConn) setCancel(fn context.CancelFunc) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cancelFn = fn
}

// cancel 取消当前正在执行的操作
func (c *wsConn) cancel() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancelFn != nil {
		c.cancelFn()
		c.cancelFn = nil
	}
	// 如果有等待中的权限请求，也发送拒绝
	select {
	case c.permCh <- "n":
	default:
	}
}

// drainPermCh 清空权限响应 channel 中的残留数据
func (c *wsConn) drainPermCh() {
	for {
		select {
		case old := <-c.permCh:
			log.Printf("[WS] 清除 permCh 残留数据: %s", old)
		default:
			return
		}
	}
}

// sendPermissionResponse 发送权限响应
func (c *wsConn) sendPermissionResponse(response string) {
	select {
	case c.permCh <- response:
	default:
	}
}

// ============================================================================
// WebSocket 处理器
// ============================================================================

// handleWebSocket 处理 WebSocket 连接
func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	wsHandler := websocket.Handler(func(ws *websocket.Conn) {
		defer ws.Close()

		conn := &wsConn{
			ws:     ws,
			permCh: make(chan string, 1),
		}

		// 发送欢迎消息
		conn.send(ServerEvent{
			Type:    EventStatus,
			Content: "已连接到 Arsuf Code",
		})

		// 消息循环
		// 注意：handleUserMessage 必须异步执行，否则消息循环会被阻塞，
		// 导致无法接收 permission_response / cancel 等消息（死锁）。
		for {
			var msg ClientMessage
			if err := websocket.JSON.Receive(ws, &msg); err != nil {
				return // 连接关闭
			}

			switch msg.Type {
			case "message":
				log.Printf("[WS] 收到用户消息: %s", msg.Content[:min(len(msg.Content), 80)])
				go s.handleUserMessage(conn, msg.Content) // 异步执行，避免阻塞消息循环
			case "cancel":
				log.Printf("[WS] 收到取消请求")
				conn.cancel()
		case "clear":
				log.Printf("[WS] 收到清除请求")
				conn.cancel()
				s.handleClear(conn)
			case "resume":
				log.Printf("[WS] 收到恢复会话请求: %s", msg.Content)
				s.handleResume(conn, msg.Content)
			case "permission_response":
				log.Printf("[WS] 收到权限响应: %s", msg.Content)
				conn.sendPermissionResponse(msg.Content)
			}
		}
	})

	wsHandler.ServeHTTP(w, r)
}

// handleUserMessage 处理用户消息
func (s *Server) handleUserMessage(conn *wsConn, content string) {
	if content == "" {
		return
	}

	// 创建可取消的 context
	ctx, cancel := context.WithCancel(context.Background())
	conn.setCancel(cancel)
	defer func() {
		cancel()
		conn.setCancel(nil)
	}()

	// 设置权限请求回调：通过 WebSocket 转发到前端
	s.config.PermMgr.SetPermissionRequestFunc(func(toolName, userFacingName string, inputSummary map[string]string) (string, error) {
		log.Printf("[WS] 发送权限请求: tool=%s, userFacing=%s", toolName, userFacingName)
		// 清空 channel 中可能残留的旧响应（避免读到过期的 cancel "n"）
		conn.drainPermCh()
		// 发送权限请求事件到前端
		conn.send(ServerEvent{
			Type: EventPermissionRequest,
			Data: PermissionRequestData{
				ToolName:       toolName,
				UserFacingName: userFacingName,
				InputSummary:   inputSummary,
			},
		})

		// 等待前端响应（阻塞直到收到响应或 context 取消）
		log.Printf("[WS] 等待前端权限响应...")
		select {
		case response := <-conn.permCh:
			log.Printf("[WS] 收到权限响应: %s", response)
			return response, nil
		case <-ctx.Done():
			log.Printf("[WS] 权限等待被取消")
			return "n", ctx.Err()
		}
	})

	// 工具耗时追踪
	var toolStartTime time.Time

	// 发送状态：思考中
	conn.send(ServerEvent{
		Type:    EventStatus,
		Content: "思考中...",
	})

	result, err := s.config.Agent.RunWithContext(ctx, content,
		// 流式文本回调
		func(text string) {
			conn.send(ServerEvent{
				Type:    EventText,
				Content: text,
			})
		},
		// 工具调用回调
		func(name string, inputData json.RawMessage) {
			toolStartTime = time.Now()
			summary := formatToolInputForWeb(name, inputData)
			log.Printf("[WS] 工具开始: %s - %s", name, summary)
			conn.send(ServerEvent{
				Type:    EventToolStart,
				Tool:    name,
				Summary: summary,
			})
		},
		// 工具结果回调
		func(name string, output string, isError bool) {
			elapsed := time.Since(toolStartTime)
			log.Printf("[WS] 工具结束: %s, 耗时: %v, 错误: %v, 输出: %d bytes", name, elapsed, isError, len(output))
			summary := output
			if len([]rune(summary)) > 500 {
				summary = string([]rune(summary)[:500]) + "..."
			}
			conn.send(ServerEvent{
				Type:    EventToolResult,
				Tool:    name,
				Summary: summary,
				IsError: isError,
				Elapsed: formatDuration(elapsed),
			})
		},
	)

	// 清除权限请求回调（避免影响其他连接）
	s.config.PermMgr.SetPermissionRequestFunc(nil)

	if err != nil {
		if ctx.Err() != nil {
			conn.send(ServerEvent{
				Type:    EventError,
				Content: "操作已中断",
			})
		} else {
			conn.send(ServerEvent{
				Type:    EventError,
				Content: fmt.Sprintf("错误: %v", err),
			})
		}
		conn.send(ServerEvent{Type: EventDone})
		return
	}

	// 更新费用统计
	s.costTracker.AddUsage(result.TotalUsage.InputTokens, result.TotalUsage.OutputTokens)

	// 计算费用
	var cost float64
	if pricing, ok := s.costTracker.GetPricing(); ok {
		cost = float64(result.TotalUsage.InputTokens)/1_000_000*pricing.InputPerMillion +
			float64(result.TotalUsage.OutputTokens)/1_000_000*pricing.OutputPerMillion
	}

	// 发送完成事件
	conn.send(ServerEvent{
		Type: EventDone,
		Tokens: &TokenInfo{
			InputTokens:  result.TotalUsage.InputTokens,
			OutputTokens: result.TotalUsage.OutputTokens,
			Cost:         cost,
			Compacted:    result.Compacted,
		},
	})
}

// handleClear 处理清除会话
func (s *Server) handleClear(conn *wsConn) {
	s.config.Agent.Reset()
	if s.config.SessionMgr != nil {
		s.config.SessionMgr.NewSession(s.config.AppConfig.Model, string(s.config.AppConfig.Provider))
	}
	s.costTracker.ResetSession()

	conn.send(ServerEvent{
		Type:    EventCleared,
		Content: "会话已清除",
	})
}

// handleResume 处理恢复会话
func (s *Server) handleResume(conn *wsConn, sessionID string) {
	if s.config.SessionMgr == nil {
		conn.send(ServerEvent{
			Type:    EventError,
			Content: "会话管理器不可用",
		})
		return
	}

	sess, err := s.config.SessionMgr.Resume(sessionID)
	if err != nil {
		conn.send(ServerEvent{
			Type:    EventError,
			Content: fmt.Sprintf("恢复会话失败: %v", err),
		})
		return
	}

	// 恢复 Agent 的消息历史
	s.config.Agent.SetMessages(sess.Messages)

	// 恢复沙箱工作目录：切换到原始会话的工作目录（如果仍然存在）
	if sess.WorkDir != "" {
		if info, statErr := os.Stat(sess.WorkDir); statErr == nil && info.IsDir() {
			if chErr := os.Chdir(sess.WorkDir); chErr == nil {
				tools.SetSandboxRoot(sess.WorkDir)
				log.Printf("[WS] 已切换沙箱目录到: %s", sess.WorkDir)
			} else {
				log.Printf("[WS] 切换沙箱目录失败: %v", chErr)
			}
		} else {
			log.Printf("[WS] 原始沙箱目录不存在: %s，使用当前目录", sess.WorkDir)
		}
	}

	// 恢复费用统计
	s.costTracker.ResetSession()

	// 获取当前沙箱目录路径（用于前端更新）
	cwd := tools.GetSandboxRoot()
	if cwd == "" {
		cwd, _ = os.Getwd()
	}

	conn.send(ServerEvent{
		Type:    EventStatus,
		Content: fmt.Sprintf("已恢复会话: %s", sess.Summary),
		Data: map[string]string{
			"cwd": cwd,
		},
	})
}

// formatDuration 格式化耗时
func formatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%dm%ds", int(d.Minutes()), int(d.Seconds())%60)
}

// formatToolInputForWeb 格式化工具输入摘要（Web 版）
func formatToolInputForWeb(name string, inputData json.RawMessage) string {
	var data map[string]interface{}
	if err := json.Unmarshal(inputData, &data); err != nil {
		return ""
	}

	switch name {
	case "Read":
		if fp, ok := data["file_path"].(string); ok {
			return fp
		}
	case "Write":
		if fp, ok := data["file_path"].(string); ok {
			info := fp
			if content, ok := data["content"].(string); ok {
				lines := len(strings.Split(content, "\n"))
				info += fmt.Sprintf(" (%d 行, %d 字节)", lines, len(content))
			}
			return info
		}
	case "Edit":
		if fp, ok := data["file_path"].(string); ok {
			info := fp
			var parts []string
			if old, ok := data["old_string"].(string); ok && old != "" {
				oldSummary := old
				if len([]rune(oldSummary)) > 60 {
					oldSummary = string([]rune(oldSummary)[:60]) + "..."
				}
				// 将换行替换为可视化符号
				oldSummary = strings.ReplaceAll(oldSummary, "\n", "↵")
				parts = append(parts, fmt.Sprintf("old: %q", oldSummary))
			}
			if newStr, ok := data["new_string"].(string); ok && newStr != "" {
				newSummary := newStr
				if len([]rune(newSummary)) > 60 {
					newSummary = string([]rune(newSummary)[:60]) + "..."
				}
				newSummary = strings.ReplaceAll(newSummary, "\n", "↵")
				parts = append(parts, fmt.Sprintf("new: %q", newSummary))
			}
			if len(parts) > 0 {
				info += "\n" + strings.Join(parts, " → ")
			}
			return info
		}
	case "Bash":
		if cmd, ok := data["command"].(string); ok {
			if len([]rune(cmd)) > 150 {
				return string([]rune(cmd)[:150]) + "..."
			}
			return cmd
		}
	case "Grep":
		if pattern, ok := data["pattern"].(string); ok {
			s := fmt.Sprintf("pattern=%q", pattern)
			if path, ok := data["path"].(string); ok {
				s += " in " + path
			}
			return s
		}
	case "Glob":
		if pattern, ok := data["pattern"].(string); ok {
			s := pattern
			if path, ok := data["path"].(string); ok {
				s += " in " + path
			}
			return s
		}
	case "ListDir":
		if path, ok := data["path"].(string); ok {
			return path
		}
	case "WebSearch":
		if query, ok := data["query"].(string); ok {
			return query
		}
	case "WebFetch":
		if url, ok := data["url"].(string); ok {
			return url
		}
	case "Agent":
		if desc, ok := data["description"].(string); ok {
			return desc
		}
	}

	return ""
}
