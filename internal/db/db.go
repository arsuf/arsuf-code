package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// DB 数据库连接封装
type DB struct {
	*sql.DB
	path string
}

// Open 打开或创建 SQLite 数据库
// dbPath 为空时使用默认路径 ~/.arsuf/arsuf.db
func Open(dbPath string) (*DB, error) {
	if dbPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("获取用户目录失败: %w", err)
		}
		dir := filepath.Join(home, ".arsuf")
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, fmt.Errorf("创建数据目录失败: %w", err)
		}
		dbPath = filepath.Join(dir, "arsuf.db")
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("连接数据库失败: %w", err)
	}

	// 设置 SQLite 性能优化参数
	pragmas := []string{
		"PRAGMA journal_mode = WAL",
		"PRAGMA synchronous = NORMAL",
		"PRAGMA cache_size = -8000",
		"PRAGMA foreign_keys = ON",
		"PRAGMA busy_timeout = 5000",
	}
	for _, pragma := range pragmas {
		if _, err := db.Exec(pragma); err != nil {
			// pragma 失败不阻塞
			fmt.Fprintf(os.Stderr, "⚠️  SQLite pragma 设置失败: %s: %v\n", pragma, err)
		}
	}

	d := &DB{DB: db, path: dbPath}

	// 自动执行迁移
	if err := d.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("数据库迁移失败: %w", err)
	}

	return d, nil
}

// Path 返回数据库文件路径
func (d *DB) Path() string {
	return d.path
}

// migrate 执行数据库迁移
func (d *DB) migrate() error {
	// 创建迁移版本表
	_, err := d.Exec(`
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			applied_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)
	`)
	if err != nil {
		return fmt.Errorf("创建迁移表失败: %w", err)
	}

	// 获取当前版本
	var currentVersion int
	row := d.QueryRow("SELECT COALESCE(MAX(version), 0) FROM schema_migrations")
	if err := row.Scan(&currentVersion); err != nil {
		return fmt.Errorf("获取迁移版本失败: %w", err)
	}

	// 执行迁移
	for _, m := range migrations {
		if m.version > currentVersion {
			if _, err := d.Exec(m.sql); err != nil {
				return fmt.Errorf("迁移 v%d 失败: %w", m.version, err)
			}
			if _, err := d.Exec("INSERT INTO schema_migrations (version) VALUES (?)", m.version); err != nil {
				return fmt.Errorf("记录迁移版本 v%d 失败: %w", m.version, err)
			}
		}
	}

	return nil
}

// migration 数据库迁移定义
type migration struct {
	version int
	sql     string
}

// migrations 所有迁移（按版本号递增）
var migrations = []migration{
	{
		version: 1,
		sql: `
			-- 会话表
			CREATE TABLE IF NOT EXISTS sessions (
				id TEXT PRIMARY KEY,
				created_at DATETIME NOT NULL,
				updated_at DATETIME NOT NULL,
				work_dir TEXT NOT NULL DEFAULT '',
				model TEXT NOT NULL DEFAULT '',
				provider TEXT NOT NULL DEFAULT '',
				summary TEXT NOT NULL DEFAULT '',
				message_count INTEGER NOT NULL DEFAULT 0,
				total_input_tokens INTEGER NOT NULL DEFAULT 0,
				total_output_tokens INTEGER NOT NULL DEFAULT 0
			);

			-- 消息表
			CREATE TABLE IF NOT EXISTS messages (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				session_id TEXT NOT NULL,
				role TEXT NOT NULL,
				content_json TEXT NOT NULL,
				created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				FOREIGN KEY (session_id) REFERENCES sessions(id) ON DELETE CASCADE
			);

			-- 索引
			CREATE INDEX IF NOT EXISTS idx_messages_session_id ON messages(session_id);
			CREATE INDEX IF NOT EXISTS idx_sessions_updated_at ON sessions(updated_at DESC);
		`,
	},
	{
		version: 2,
		sql: `
			-- 文件变更历史表
			CREATE TABLE IF NOT EXISTS file_changes (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				session_id TEXT NOT NULL,
				file_path TEXT NOT NULL,
				content TEXT NOT NULL,
				version TEXT NOT NULL DEFAULT 'initial',
				created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				FOREIGN KEY (session_id) REFERENCES sessions(id) ON DELETE CASCADE
			);

			CREATE INDEX IF NOT EXISTS idx_file_changes_session ON file_changes(session_id);
			CREATE INDEX IF NOT EXISTS idx_file_changes_path ON file_changes(file_path);
		`,
	},
}
