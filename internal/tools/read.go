package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// ============================================================================
// 沙箱路径限制 — 所有文件工具共享
// ============================================================================

var (
	sandboxRoot   string     // 沙箱根目录（空字符串表示不限制）
	sandboxRootMu sync.RWMutex
)

// SetSandboxRoot 设置沙箱根目录，所有文件工具的路径操作都将限制在此目录内
// 会自动解析符号链接，确保路径比较时使用真实路径（macOS 上 /var → /private/var）
func SetSandboxRoot(root string) {
	sandboxRootMu.Lock()
	defer sandboxRootMu.Unlock()
	if root != "" {
		if resolved, err := filepath.EvalSymlinks(root); err == nil {
			root = resolved
		}
	}
	sandboxRoot = root
}

// GetSandboxRoot 获取沙箱根目录
func GetSandboxRoot() string {
	sandboxRootMu.RLock()
	defer sandboxRootMu.RUnlock()
	return sandboxRoot
}

// ReadTool 文件读取工具 — 对应 TS 版 FileReadTool
type ReadTool struct{}

type readInput struct {
	FilePath string `json:"file_path"`
	Offset   int    `json:"offset,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}

func (t *ReadTool) Name() string { return "Read" }

func (t *ReadTool) Description() string {
	return `读取文件内容。输出带行号的文件内容。
可以通过 offset 和 limit 参数读取文件的特定部分。`
}

func (t *ReadTool) InputSchema() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"file_path": map[string]interface{}{
				"type":        "string",
				"description": "要读取的文件路径（绝对路径或相对路径）",
			},
			"offset": map[string]interface{}{
				"type":        "integer",
				"description": "起始行号（从 1 开始）",
			},
			"limit": map[string]interface{}{
				"type":        "integer",
				"description": "读取的行数",
			},
		},
		"required": []string{"file_path"},
	}
}

func (t *ReadTool) Call(ctx context.Context, input json.RawMessage) (*Result, error) {
	var in readInput
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, fmt.Errorf("解析输入失败: %w", err)
	}

	path, err := validateSandboxPath(in.FilePath)
	if err != nil {
		return &Result{
			Output:  err.Error(),
			IsError: true,
		}, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return &Result{
			Output:  fmt.Sprintf("读取文件失败: %v", err),
			IsError: true,
		}, nil
	}

	lines := strings.Split(string(data), "\n")

	// 应用 offset 和 limit
	start := 0
	if in.Offset > 0 {
		start = in.Offset - 1 // 转为 0-based
	}
	if start >= len(lines) {
		return &Result{Output: "(文件末尾之后，无内容)"}, nil
	}

	end := len(lines)
	if in.Limit > 0 {
		end = start + in.Limit
		if end > len(lines) {
			end = len(lines)
		}
	}

	// 带行号输出
	var sb strings.Builder
	for i := start; i < end; i++ {
		sb.WriteString(strconv.Itoa(i+1))
		sb.WriteString("\t")
		sb.WriteString(lines[i])
		sb.WriteString("\n")
	}

	result := sb.String()
	if result == "" {
		result = "(空文件)"
	}

	return &Result{Output: result}, nil
}

func (t *ReadTool) IsReadOnly(input json.RawMessage) bool       { return true }
func (t *ReadTool) IsConcurrencySafe(input json.RawMessage) bool { return true }
func (t *ReadTool) NeedsPermission(input json.RawMessage) bool   { return false }
func (t *ReadTool) UserFacingName(input json.RawMessage) string  { return "Read" }

// resolvePath 解析文件路径
func resolvePath(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	// 展开 ~
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	// 相对路径基于 cwd
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return abs
}

// validateSandboxPath 验证路径是否在沙箱目录内
// 如果沙箱根目录未设置，则不做限制
// 返回清理后的绝对路径和错误信息
func validateSandboxPath(path string) (string, error) {
	resolved := resolvePath(path)
	root := GetSandboxRoot()
	if root == "" {
		return resolved, nil
	}

	// 解析符号链接，确保路径比较使用真实路径
	// macOS 上 /var → /private/var，不解析会导致路径不匹配
	cleanResolved := filepath.Clean(resolved)
	if evalResolved, err := filepath.EvalSymlinks(cleanResolved); err == nil {
		cleanResolved = evalResolved
	}
	cleanRoot := filepath.Clean(root)
	if evalRoot, err := filepath.EvalSymlinks(cleanRoot); err == nil {
		cleanRoot = evalRoot
	}

	if cleanResolved != cleanRoot && !strings.HasPrefix(cleanResolved, cleanRoot+string(filepath.Separator)) {
		return "", fmt.Errorf("路径 %s 超出沙箱范围 (%s)，禁止访问", path, root)
	}

	return cleanResolved, nil
}
