package prompt

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// ============================================================================
// Context Paths — 自动加载项目级指令文件
// ============================================================================
//
// 类似 Claude Code 的 CLAUDE.md 和 Cursor 的 .cursorrules，
// 自动扫描工作目录和用户目录中的指令文件，作为 system prompt 的一部分。

// DefaultContextPaths 默认扫描的指令文件路径
// 支持文件和目录（以 / 结尾的会递归扫描目录下所有文件）
var DefaultContextPaths = []string{
	// Arsuf 自有格式
	"ARSUF.md",
	"ARSUF.local.md",
	".arsuf/rules.md",
	".arsuf/rules/",
	// Claude Code 兼容
	"CLAUDE.md",
	"CLAUDE.local.md",
	// Cursor 兼容
	".cursorrules",
	".cursor/rules/",
	// GitHub Copilot 兼容
	".github/copilot-instructions.md",
}

// UserContextPaths 用户级指令文件路径（相对于 ~/.arsuf/）
var UserContextPaths = []string{
	"rules.md",
	"rules/",
}

var (
	contextOnce    sync.Once
	contextContent string
)

// LoadContextContent 加载所有上下文指令内容
// 优先级：用户级（~/.arsuf/）→ 项目级（工作目录）
// 结果会被缓存，只加载一次
func LoadContextContent() string {
	contextOnce.Do(func() {
		var parts []string

		// 1. 加载用户级指令（~/.arsuf/rules.md 等）
		if userContent := loadUserContext(); userContent != "" {
			parts = append(parts, userContent)
		}

		// 2. 加载项目级指令（工作目录下的 CLAUDE.md 等）
		if projectContent := loadProjectContext(); projectContent != "" {
			parts = append(parts, projectContent)
		}

		if len(parts) > 0 {
			contextContent = strings.Join(parts, "\n\n")
		}
	})
	return contextContent
}

// ResetContextCache 重置缓存（用于测试或工作目录切换）
func ResetContextCache() {
	contextOnce = sync.Once{}
	contextContent = ""
}

// loadUserContext 加载用户级指令
func loadUserContext() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	arsufDir := filepath.Join(home, ".arsuf")
	return loadContextFromDir(arsufDir, UserContextPaths)
}

// loadProjectContext 加载项目级指令
func loadProjectContext() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}

	return loadContextFromDir(cwd, DefaultContextPaths)
}

// loadContextFromDir 从指定目录加载指令文件
func loadContextFromDir(baseDir string, paths []string) string {
	var results []string
	processed := make(map[string]bool) // 避免重复加载

	for _, p := range paths {
		fullPath := filepath.Join(baseDir, p)

		if strings.HasSuffix(p, "/") {
			// 目录：递归扫描
			dirResults := loadContextFromDirectory(fullPath, processed)
			results = append(results, dirResults...)
		} else {
			// 文件：直接读取
			if content := loadSingleFile(fullPath, processed); content != "" {
				results = append(results, content)
			}
		}
	}

	return strings.Join(results, "\n\n")
}

// loadContextFromDirectory 递归加载目录下的所有文件
func loadContextFromDirectory(dirPath string, processed map[string]bool) []string {
	var results []string

	_ = filepath.WalkDir(dirPath, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // 跳过错误
		}
		if d.IsDir() {
			return nil
		}
		// 只加载文本文件
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".md" && ext != ".txt" && ext != "" {
			return nil
		}
		if content := loadSingleFile(path, processed); content != "" {
			results = append(results, content)
		}
		return nil
	})

	return results
}

// loadSingleFile 加载单个文件
func loadSingleFile(path string, processed map[string]bool) string {
	// 获取绝对路径用于去重
	absPath, err := filepath.Abs(path)
	if err != nil {
		absPath = path
	}
	lowerPath := strings.ToLower(absPath)

	if processed[lowerPath] {
		return ""
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return "" // 文件不存在不是错误
	}

	text := strings.TrimSpace(string(content))
	if text == "" {
		return ""
	}

	// 限制单个文件大小（最大 50KB）
	if len(text) > 50*1024 {
		text = text[:50*1024] + "\n... (已截断，文件过大)"
	}

	processed[lowerPath] = true

	// 获取相对路径用于标注来源
	relPath := path
	if cwd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(cwd, absPath); err == nil {
			relPath = rel
		}
	}

	return fmt.Sprintf("# 项目指令 (来自 %s)\n%s", relPath, text)
}
