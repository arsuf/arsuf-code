package session

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/anthropics/arsuf-code/internal/api"
	"github.com/anthropics/arsuf-code/internal/db"
)

// ============================================================================
// SQLite 会话管理器 — 替代 JSON 文件存储
// ============================================================================

// DBManager 基于 SQLite 的会话管理器
type DBManager struct {
	db      *db.DB
	current *Session
}

// NewDBManager 创建基于 SQLite 的会话管理器
func NewDBManager(database *db.DB) *DBManager {
	return &DBManager{
		db: database,
	}
}

// NewSession 创建新会话
func (m *DBManager) NewSession(model, provider string) *Session {
	cwd, _ := os.Getwd()
	now := time.Now()

	s := &Session{
		ID:        now.Format("20060102-150405"),
		CreatedAt: now,
		UpdatedAt: now,
		WorkDir:   cwd,
		Model:     model,
		Provider:  provider,
		Messages:  make([]api.Message, 0),
	}

	// 插入数据库
	_, err := m.db.Exec(
		`INSERT INTO sessions (id, created_at, updated_at, work_dir, model, provider, summary, message_count, total_input_tokens, total_output_tokens)
		 VALUES (?, ?, ?, ?, ?, ?, '', 0, 0, 0)`,
		s.ID, s.CreatedAt, s.UpdatedAt, s.WorkDir, s.Model, s.Provider,
	)
	if err != nil {
		// 如果 ID 冲突（同一秒内创建多个），追加毫秒
		s.ID = now.Format("20060102-150405") + fmt.Sprintf("-%03d", now.Nanosecond()/1e6)
		_, _ = m.db.Exec(
			`INSERT INTO sessions (id, created_at, updated_at, work_dir, model, provider, summary, message_count, total_input_tokens, total_output_tokens)
			 VALUES (?, ?, ?, ?, ?, ?, '', 0, 0, 0)`,
			s.ID, s.CreatedAt, s.UpdatedAt, s.WorkDir, s.Model, s.Provider,
		)
	}

	m.current = s
	return s
}

// GetCurrent 获取当前会话
func (m *DBManager) GetCurrent() *Session {
	return m.current
}

// SetCurrent 设置当前会话
func (m *DBManager) SetCurrent(s *Session) {
	m.current = s
}

// UpdateMessages 更新当前会话的消息
func (m *DBManager) UpdateMessages(messages []api.Message, usage api.Usage) {
	if m.current == nil {
		return
	}

	m.current.Messages = messages
	m.current.TotalUsage.InputTokens += usage.InputTokens
	m.current.TotalUsage.OutputTokens += usage.OutputTokens
	m.current.UpdatedAt = time.Now()
	m.current.MessageCount = len(messages)

	// 更新摘要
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

// Save 保存当前会话到数据库
func (m *DBManager) Save() error {
	if m.current == nil {
		return fmt.Errorf("没有活跃的会话")
	}
	return m.SaveSession(m.current)
}

// SaveSession 保存指定会话到数据库
func (m *DBManager) SaveSession(s *Session) error {
	// 更新会话元数据
	_, err := m.db.Exec(
		`UPDATE sessions SET updated_at=?, summary=?, message_count=?, 
		 total_input_tokens=?, total_output_tokens=?, model=?, provider=?
		 WHERE id=?`,
		s.UpdatedAt, s.Summary, s.MessageCount,
		s.TotalUsage.InputTokens, s.TotalUsage.OutputTokens,
		s.Model, s.Provider, s.ID,
	)
	if err != nil {
		return fmt.Errorf("更新会话失败: %w", err)
	}

	// 删除旧消息，重新插入（简单策略，适合消息量不大的场景）
	_, err = m.db.Exec("DELETE FROM messages WHERE session_id=?", s.ID)
	if err != nil {
		return fmt.Errorf("清除旧消息失败: %w", err)
	}

	// 批量插入消息
	tx, err := m.db.Begin()
	if err != nil {
		return fmt.Errorf("开始事务失败: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare("INSERT INTO messages (session_id, role, content_json) VALUES (?, ?, ?)")
	if err != nil {
		return fmt.Errorf("准备语句失败: %w", err)
	}
	defer stmt.Close()

	for _, msg := range s.Messages {
		contentJSON, err := json.Marshal(msg.Content)
		if err != nil {
			continue
		}
		_, err = stmt.Exec(s.ID, msg.Role, string(contentJSON))
		if err != nil {
			return fmt.Errorf("插入消息失败: %w", err)
		}
	}

	return tx.Commit()
}

// Load 加载指定会话
func (m *DBManager) Load(sessionID string) (*Session, error) {
	s := &Session{}

	// 查询会话元数据
	row := m.db.QueryRow(
		`SELECT id, created_at, updated_at, work_dir, model, provider, summary, 
		 message_count, total_input_tokens, total_output_tokens
		 FROM sessions WHERE id=?`, sessionID,
	)
	err := row.Scan(
		&s.ID, &s.CreatedAt, &s.UpdatedAt, &s.WorkDir, &s.Model, &s.Provider,
		&s.Summary, &s.MessageCount, &s.TotalUsage.InputTokens, &s.TotalUsage.OutputTokens,
	)
	if err != nil {
		return nil, fmt.Errorf("会话不存在: %s", sessionID)
	}

	// 查询消息
	rows, err := m.db.Query(
		"SELECT role, content_json FROM messages WHERE session_id=? ORDER BY id ASC",
		sessionID,
	)
	if err != nil {
		return nil, fmt.Errorf("查询消息失败: %w", err)
	}
	defer rows.Close()

	s.Messages = make([]api.Message, 0)
	for rows.Next() {
		var role, contentJSON string
		if err := rows.Scan(&role, &contentJSON); err != nil {
			continue
		}
		var content []api.ContentBlock
		if err := json.Unmarshal([]byte(contentJSON), &content); err != nil {
			continue
		}
		s.Messages = append(s.Messages, api.Message{
			Role:    role,
			Content: content,
		})
	}

	return s, nil
}

// Resume 恢复指定会话
func (m *DBManager) Resume(sessionID string) (*Session, error) {
	s, err := m.Load(sessionID)
	if err != nil {
		return nil, err
	}
	m.current = s
	return s, nil
}

// ResumeLatest 恢复最近的会话
func (m *DBManager) ResumeLatest() (*Session, error) {
	sessions, err := m.List()
	if err != nil {
		return nil, err
	}
	if len(sessions) == 0 {
		return nil, fmt.Errorf("没有可恢复的会话")
	}
	return m.Resume(sessions[0].ID)
}

// List 列出所有会话（按更新时间倒序）
func (m *DBManager) List() ([]SessionInfo, error) {
	rows, err := m.db.Query(
		`SELECT id, created_at, updated_at, work_dir, model, provider, summary, message_count
		 FROM sessions ORDER BY updated_at DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("查询会话列表失败: %w", err)
	}
	defer rows.Close()

	var sessions []SessionInfo
	for rows.Next() {
		var s SessionInfo
		if err := rows.Scan(&s.ID, &s.CreatedAt, &s.UpdatedAt, &s.WorkDir,
			&s.Model, &s.Provider, &s.Summary, &s.MessageCount); err != nil {
			continue
		}
		sessions = append(sessions, s)
	}

	return sessions, nil
}

// Delete 删除指定会话
func (m *DBManager) Delete(sessionID string) error {
	_, err := m.db.Exec("DELETE FROM sessions WHERE id=?", sessionID)
	return err
}

// Rename 重命名会话（修改 Summary）
func (m *DBManager) Rename(sessionID string, newName string) error {
	result, err := m.db.Exec("UPDATE sessions SET summary=?, updated_at=? WHERE id=?", newName, time.Now(), sessionID)
	if err != nil {
		return fmt.Errorf("重命名会话失败: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return fmt.Errorf("会话不存在: %s", sessionID)
	}
	// 如果是当前会话，同步更新内存中的 Summary
	if m.current != nil && m.current.ID == sessionID {
		m.current.Summary = newName
	}
	return nil
}

// AutoSave 自动保存
func (m *DBManager) AutoSave() {
	if m.current == nil {
		return
	}
	_ = m.Save()
}

// GetSessionsDir 获取数据库路径（兼容旧接口）
func (m *DBManager) GetSessionsDir() string {
	return m.db.Path()
}
