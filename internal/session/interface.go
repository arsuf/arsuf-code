package session

import "github.com/anthropics/arsuf-code/internal/api"

// SessionManager 会话管理器接口
// Manager（JSON 文件）和 DBManager（SQLite）都实现此接口
type SessionManager interface {
	// NewSession 创建新会话
	NewSession(model, provider string) *Session
	// GetCurrent 获取当前会话
	GetCurrent() *Session
	// SetCurrent 设置当前会话
	SetCurrent(s *Session)
	// UpdateMessages 更新当前会话的消息和 token 使用量
	UpdateMessages(messages []api.Message, usage api.Usage)
	// Save 保存当前会话
	Save() error
	// Load 加载指定会话
	Load(sessionID string) (*Session, error)
	// Resume 恢复指定会话（加载并设为当前）
	Resume(sessionID string) (*Session, error)
	// ResumeLatest 恢复最近的会话
	ResumeLatest() (*Session, error)
	// List 列出所有会话（按更新时间倒序）
	List() ([]SessionInfo, error)
	// Delete 删除指定会话
	Delete(sessionID string) error
	// Rename 重命名会话（修改 Summary）
	Rename(sessionID string, newName string) error
	// AutoSave 自动保存
	AutoSave()
}
