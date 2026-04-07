package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ListDirTool 目录列表工具 — 列出目录中的文件和子目录
type ListDirTool struct{}

type listDirInput struct {
	Path      string `json:"path"`
	Recursive bool   `json:"recursive,omitempty"`
	MaxDepth  int    `json:"max_depth,omitempty"`
}

func (t *ListDirTool) Name() string { return "ListDir" }

func (t *ListDirTool) Description() string {
	return `列出目录中的文件和子目录。
返回目录内容列表，包含文件名、类型（文件/目录）和大小。
默认只列出一层，设置 recursive=true 可递归列出。
不需要权限即可使用，适合快速浏览项目结构。`
}

func (t *ListDirTool) InputSchema() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"path": map[string]interface{}{
				"type":        "string",
				"description": "要列出的目录路径（绝对路径或相对路径）",
			},
			"recursive": map[string]interface{}{
				"type":        "boolean",
				"description": "是否递归列出子目录（默认 false）",
			},
			"max_depth": map[string]interface{}{
				"type":        "integer",
				"description": "递归最大深度（默认 3，仅 recursive=true 时有效）",
			},
		},
		"required": []string{"path"},
	}
}

func (t *ListDirTool) Call(ctx context.Context, input json.RawMessage) (*Result, error) {
	var in listDirInput
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, fmt.Errorf("解析输入失败: %w", err)
	}

	dirPath, err := validateSandboxPath(in.Path)
	if err != nil {
		return &Result{
			Output:  err.Error(),
			IsError: true,
		}, nil
	}

	// 检查路径是否存在
	info, err := os.Stat(dirPath)
	if err != nil {
		if os.IsNotExist(err) {
			return &Result{
				Output:  fmt.Sprintf("目录不存在: %s", dirPath),
				IsError: true,
			}, nil
		}
		return &Result{
			Output:  fmt.Sprintf("访问目录失败: %v", err),
			IsError: true,
		}, nil
	}

	if !info.IsDir() {
		return &Result{
			Output:  fmt.Sprintf("路径不是目录: %s", dirPath),
			IsError: true,
		}, nil
	}

	maxDepth := 3
	if in.MaxDepth > 0 {
		maxDepth = in.MaxDepth
	}
	if maxDepth > 10 {
		maxDepth = 10
	}

	var sb strings.Builder
	var fileCount, dirCount int

	if in.Recursive {
		fileCount, dirCount = listDirRecursive(&sb, dirPath, dirPath, 0, maxDepth)
	} else {
		fileCount, dirCount = listDirFlat(&sb, dirPath)
	}

	// 添加统计信息
	header := fmt.Sprintf("目录: %s (%d 个文件, %d 个子目录)\n\n", dirPath, fileCount, dirCount)

	output := header + sb.String()

	// 截断过长输出
	const maxOutput = 100000
	if len(output) > maxOutput {
		output = output[:maxOutput] + "\n... (输出已截断，请缩小搜索范围)"
	}

	return &Result{Output: output}, nil
}

func (t *ListDirTool) IsReadOnly(input json.RawMessage) bool       { return true }
func (t *ListDirTool) IsConcurrencySafe(input json.RawMessage) bool { return true }
func (t *ListDirTool) NeedsPermission(input json.RawMessage) bool   { return false }
func (t *ListDirTool) UserFacingName(input json.RawMessage) string  { return "ListDir" }

// dirEntry 目录条目（用于排序）
type dirEntry struct {
	Name  string
	IsDir bool
	Size  int64
	Mode  os.FileMode
	Time  time.Time
}

// listDirFlat 列出目录的直接子项
func listDirFlat(sb *strings.Builder, dirPath string) (fileCount, dirCount int) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		sb.WriteString(fmt.Sprintf("读取目录失败: %v\n", err))
		return 0, 0
	}

	// 收集并排序：目录在前，文件在后
	var dirs, files []dirEntry
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		entry := dirEntry{
			Name:  e.Name(),
			IsDir: e.IsDir(),
			Size:  info.Size(),
			Mode:  info.Mode(),
			Time:  info.ModTime(),
		}
		if e.IsDir() {
			dirs = append(dirs, entry)
		} else {
			files = append(files, entry)
		}
	}

	// 按名称排序
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Name < dirs[j].Name })
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })

	// 输出目录
	for _, d := range dirs {
		sb.WriteString(fmt.Sprintf("📁 %s/\n", d.Name))
	}

	// 输出文件
	for _, f := range files {
		sb.WriteString(fmt.Sprintf("   %s (%s)\n", f.Name, formatSize(f.Size)))
	}

	return len(files), len(dirs)
}

// listDirRecursive 递归列出目录（树形结构）
func listDirRecursive(sb *strings.Builder, basePath, currentPath string, depth, maxDepth int) (fileCount, dirCount int) {
	if depth > maxDepth {
		return 0, 0
	}

	entries, err := os.ReadDir(currentPath)
	if err != nil {
		return 0, 0
	}

	// 过滤隐藏文件和常见忽略目录
	var filtered []os.DirEntry
	for _, e := range entries {
		name := e.Name()
		// 跳过隐藏文件（除了 .gitignore 等配置文件）
		if strings.HasPrefix(name, ".") && depth > 0 {
			continue
		}
		// 跳过常见的大型目录
		if e.IsDir() && isIgnoredDir(name) {
			continue
		}
		filtered = append(filtered, e)
	}

	// 分离目录和文件
	var dirs, files []os.DirEntry
	for _, e := range filtered {
		if e.IsDir() {
			dirs = append(dirs, e)
		} else {
			files = append(files, e)
		}
	}

	// 排序
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Name() < dirs[j].Name() })
	sort.Slice(files, func(i, j int) bool { return files[i].Name() < files[j].Name() })

	indent := strings.Repeat("  ", depth)

	// 输出目录（递归）
	for _, d := range dirs {
		sb.WriteString(fmt.Sprintf("%s📁 %s/\n", indent, d.Name()))
		dirCount++
		subPath := filepath.Join(currentPath, d.Name())
		fc, dc := listDirRecursive(sb, basePath, subPath, depth+1, maxDepth)
		fileCount += fc
		dirCount += dc
	}

	// 输出文件
	for _, f := range files {
		info, err := f.Info()
		if err != nil {
			continue
		}
		sb.WriteString(fmt.Sprintf("%s   %s (%s)\n", indent, f.Name(), formatSize(info.Size())))
		fileCount++
	}

	return fileCount, dirCount
}

// isIgnoredDir 检查是否是应忽略的目录
func isIgnoredDir(name string) bool {
	ignored := map[string]bool{
		"node_modules": true,
		".git":         true,
		".svn":         true,
		".hg":          true,
		"__pycache__":  true,
		".venv":        true,
		"venv":         true,
		".tox":         true,
		"dist":         true,
		"build":        true,
		".next":        true,
		".nuxt":        true,
		"vendor":       true,
		".cache":       true,
		".idea":        true,
		".vscode":      true,
		"target":       true,
	}
	return ignored[name]
}

// formatSize 格式化文件大小
func formatSize(size int64) string {
	const (
		KB = 1024
		MB = 1024 * KB
		GB = 1024 * MB
	)
	switch {
	case size >= GB:
		return fmt.Sprintf("%.1f GB", float64(size)/float64(GB))
	case size >= MB:
		return fmt.Sprintf("%.1f MB", float64(size)/float64(MB))
	case size >= KB:
		return fmt.Sprintf("%.1f KB", float64(size)/float64(KB))
	default:
		return fmt.Sprintf("%d B", size)
	}
}
