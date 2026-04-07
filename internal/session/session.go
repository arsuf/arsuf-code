package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/anthropics/arsuf-code/internal/api"
)

// ============================================================================
// 会话持久化 — 对应 TS 版 assistant/sessionHistory.ts
// 存储路径: ~/.arsuf/sessions/<session_id>.json
// ============================================================================

const (
	// SessionDir 会话存储目录名
	SessionDir = ".arsuf"
	// SessionSubDir 会话子目录
	SessionSubDir = "sessions"
)

// Session 会话数据
type Session struct {
	// ID 会话唯一标识（时间戳格式）
	ID string `json:"id"`

	// CreatedAt 创建时间
	CreatedAt time.Time `json:"created_at"`

	// UpdatedAt 最后更新时间
	UpdatedAt time.Time `json:"updated_at"`

	// WorkDir 工作目录
	WorkDir string `json:"work_dir"`

	// Model 使用的模型
	Model string `json:"model"`

	// Provider 使用的提供商
	Provider string `json:"provider"`

	// Messages 对话消息历史
	Messages []api.Message `json:"messages"`

	// TotalUsage 累计 token 使用量
	TotalUsage api.Usage `json:"total_usage"`

	// Summary 会话摘要（首条用户消息的前 100 字符）
	Summary string `json:"summary"`

	// MessageCount 消息总数
	MessageCount int `json:"message_count"`
}

// SessionInfo 会话列表信息（不含完整消息）
type SessionInfo struct {
	ID           string    `json:"id"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	WorkDir      string    `json:"work_dir"`
	Model        string    `json:"model"`
	Provider     string    `json:"provider"`
	Summary      string    `json:"summary"`
	MessageCount int       `json:"message_count"`
}

// Manager 会话管理器
type Manager struct {
	sessionsDir string
	current     *Session
}

// NewManager 创建会话管理器
func NewManager() (*Manager, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("获取用户目录失败: %w", err)
	}

	sessionsDir := filepath.Join(homeDir, SessionDir, SessionSubDir)
	if err := os.MkdirAll(sessionsDir, 0755); err != nil {
		return nil, fmt.Errorf("创建会话目录失败: %w", err)
	}

	return &Manager{
		sessionsDir: sessionsDir,
	}, nil
}

// NewSession 创建新会话
func (m *Manager) NewSession(model, provider string) *Session {
	cwd, _ := os.Getwd()
	now := time.Now()

	session := &Session{
		ID:        now.Format("20060102-150405"),
		CreatedAt: now,
		UpdatedAt: now,
		WorkDir:   cwd,
		Model:     model,
		Provider:  provider,
		Messages:  make([]api.Message, 0),
	}

	m.current = session
	return session
}

// GetCurrent 获取当前会话
func (m *Manager) GetCurrent() *Session {
	return m.current
}

// SetCurrent 设置当前会话
func (m *Manager) SetCurrent(s *Session) {
	m.current = s
}

// UpdateMessages 更新当前会话的消息
func (m *Manager) UpdateMessages(messages []api.Message, usage api.Usage) {
	if m.current == nil {
		return
	}

	m.current.Messages = messages
	m.current.TotalUsage.InputTokens += usage.InputTokens
	m.current.TotalUsage.OutputTokens += usage.OutputTokens
	m.current.UpdatedAt = time.Now()
	m.current.MessageCount = len(messages)

	// 更新摘要（取首条用户消息）
	if m.current.Summary == "" {
		for _, msg := range messages {
			if msg.Role == "user" {
				for _, block := range msg.Content {
					if block.Type == "text" && block.Text != "" {
						summary := block.Text
						if len(summary) > 100 {
							summary = summary[:100] + "..."
						}
						m.current.Summary = summary
						break
					}
				}
				break
			}
		}
	}
}

// Save 保存当前会话到磁盘
func (m *Manager) Save() error {
	if m.current == nil {
		return fmt.Errorf("没有活跃的会话")
	}

	return m.SaveSession(m.current)
}

// SaveSession 保存指定会话到磁盘
func (m *Manager) SaveSession(s *Session) error {
	filePath := filepath.Join(m.sessionsDir, s.ID+".json")

	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化会话失败: %w", err)
	}

	if err := os.WriteFile(filePath, data, 0644); err != nil {
		return fmt.Errorf("写入会话文件失败: %w", err)
	}

	return nil
}

// Load 加载指定会话
func (m *Manager) Load(sessionID string) (*Session, error) {
	filePath := filepath.Join(m.sessionsDir, sessionID+".json")

	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("读取会话文件失败: %w", err)
	}

	var session Session
	if err := json.Unmarshal(data, &session); err != nil {
		return nil, fmt.Errorf("解析会话文件失败: %w", err)
	}

	return &session, nil
}

// Resume 恢复指定会话（加载并设为当前）
func (m *Manager) Resume(sessionID string) (*Session, error) {
	session, err := m.Load(sessionID)
	if err != nil {
		return nil, err
	}

	m.current = session
	return session, nil
}

// ResumeLatest 恢复最近的会话
func (m *Manager) ResumeLatest() (*Session, error) {
	sessions, err := m.List()
	if err != nil {
		return nil, err
	}

	if len(sessions) == 0 {
		return nil, fmt.Errorf("没有可恢复的会话")
	}

	// 按更新时间排序，取最新的
	return m.Resume(sessions[0].ID)
}

// List 列出所有会话（按更新时间倒序）
func (m *Manager) List() ([]SessionInfo, error) {
	entries, err := os.ReadDir(m.sessionsDir)
	if err != nil {
		return nil, fmt.Errorf("读取会话目录失败: %w", err)
	}

	var sessions []SessionInfo

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}

		filePath := filepath.Join(m.sessionsDir, entry.Name())
		data, err := os.ReadFile(filePath)
		if err != nil {
			continue
		}

		var s Session
		if err := json.Unmarshal(data, &s); err != nil {
			continue
		}

		sessions = append(sessions, SessionInfo{
			ID:           s.ID,
			CreatedAt:    s.CreatedAt,
			UpdatedAt:    s.UpdatedAt,
			WorkDir:      s.WorkDir,
			Model:        s.Model,
			Provider:     s.Provider,
			Summary:      s.Summary,
			MessageCount: s.MessageCount,
		})
	}

	// 按更新时间倒序排列
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].UpdatedAt.After(sessions[j].UpdatedAt)
	})

	return sessions, nil
}

// Delete 删除指定会话
func (m *Manager) Delete(sessionID string) error {
	filePath := filepath.Join(m.sessionsDir, sessionID+".json")
	return os.Remove(filePath)
}

// Rename 重命名会话（修改 Summary）
func (m *Manager) Rename(sessionID string, newName string) error {
	s, err := m.Load(sessionID)
	if err != nil {
		return fmt.Errorf("会话不存在: %s", sessionID)
	}
	s.Summary = newName
	s.UpdatedAt = time.Now()
	if err := m.SaveSession(s); err != nil {
		return fmt.Errorf("保存会话失败: %w", err)
	}
	// 如果是当前会话，同步更新内存中的 Summary
	if m.current != nil && m.current.ID == sessionID {
		m.current.Summary = newName
	}
	return nil
}

// GetSessionsDir 获取会话存储目录
func (m *Manager) GetSessionsDir() string {
	return m.sessionsDir
}

// AutoSave 自动保存（每次对话轮次结束后调用）
func (m *Manager) AutoSave() {
	if m.current == nil {
		return
	}
	// 静默保存，忽略错误
	_ = m.Save()
}
