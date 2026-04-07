package server

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/anthropics/arsuf-code/internal/tools"
)

// ============================================================================
// 文件浏览 API — 沙箱文件查看与下载
// ============================================================================

// FileEntry 文件/目录条目
type FileEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`    // 相对于 cwd 的路径
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size"`
	ModTime string `json:"modTime"` // ISO 8601 格式
}

// FileListResponse 文件列表响应
type FileListResponse struct {
	Path    string      `json:"path"`    // 当前目录（相对路径）
	Parent  string      `json:"parent"`  // 父目录（相对路径），根目录为空
	Entries []FileEntry `json:"entries"`
}

// FileContentResponse 文件内容响应
type FileContentResponse struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	Content  string `json:"content"`
	Size     int64  `json:"size"`
	IsBinary bool   `json:"isBinary"`
	Language string `json:"language"` // 语法高亮语言提示
}

// safePath 安全解析路径，防止路径穿越攻击
// 返回绝对路径和相对路径，如果路径不安全则返回错误
func safePath(cwd, reqPath string) (absPath, relPath string, err error) {
	// 清理路径
	if reqPath == "" || reqPath == "." || reqPath == "/" {
		return cwd, ".", nil
	}

	// 去除前导斜杠，确保是相对路径
	reqPath = strings.TrimPrefix(reqPath, "/")

	// 拼接并清理
	absPath = filepath.Clean(filepath.Join(cwd, reqPath))

	// 确保在 cwd 内
	if !strings.HasPrefix(absPath, cwd) {
		return "", "", fmt.Errorf("路径不在工作目录内")
	}

	relPath, _ = filepath.Rel(cwd, absPath)
	return absPath, relPath, nil
}

// getSandboxCwd 获取沙箱工作目录（优先使用沙箱根目录，回退到 cwd）
func getSandboxCwd() string {
	if root := tools.GetSandboxRoot(); root != "" {
		return root
	}
	cwd, _ := os.Getwd()
	return cwd
}

// handleFileList 列出目录内容
// GET /api/files?path=<relative_path>
func (s *Server) handleFileList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	cwd := getSandboxCwd()
	reqPath := r.URL.Query().Get("path")

	absPath, relPath, err := safePath(cwd, reqPath)
	if err != nil {
		http.Error(w, `{"error":"路径不合法"}`, http.StatusBadRequest)
		return
	}

	// 读取目录
	entries, err := os.ReadDir(absPath)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"读取目录失败: %s"}`, err.Error()), http.StatusNotFound)
		return
	}

	var fileEntries []FileEntry
	for _, entry := range entries {
		// 跳过隐藏文件（以 . 开头），但保留 .env 等常见配置
		name := entry.Name()
		if strings.HasPrefix(name, ".") && name != ".env" && name != ".gitignore" && name != ".dockerignore" {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			continue
		}

		entryRelPath := relPath
		if entryRelPath == "." {
			entryRelPath = name
		} else {
			entryRelPath = filepath.Join(relPath, name)
		}

		fileEntries = append(fileEntries, FileEntry{
			Name:    name,
			Path:    entryRelPath,
			IsDir:   entry.IsDir(),
			Size:    info.Size(),
			ModTime: info.ModTime().Format("2006-01-02 15:04:05"),
		})
	}

	// 排序：目录在前，文件在后，各自按名称排序
	sort.Slice(fileEntries, func(i, j int) bool {
		if fileEntries[i].IsDir != fileEntries[j].IsDir {
			return fileEntries[i].IsDir
		}
		return strings.ToLower(fileEntries[i].Name) < strings.ToLower(fileEntries[j].Name)
	})

	// 计算父目录
	parent := ""
	if relPath != "." {
		parent = filepath.Dir(relPath)
		if parent == "." {
			parent = ""
		}
	}

	resp := FileListResponse{
		Path:    relPath,
		Parent:  parent,
		Entries: fileEntries,
	}

	_ = json.NewEncoder(w).Encode(resp)
}

// handleFileRead 读取文件内容
// GET /api/files/read?path=<relative_path>
func (s *Server) handleFileRead(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	cwd := getSandboxCwd()
	reqPath := r.URL.Query().Get("path")

	if reqPath == "" {
		http.Error(w, `{"error":"缺少 path 参数"}`, http.StatusBadRequest)
		return
	}

	absPath, relPath, err := safePath(cwd, reqPath)
	if err != nil {
		http.Error(w, `{"error":"路径不合法"}`, http.StatusBadRequest)
		return
	}

	// 检查文件信息
	info, err := os.Stat(absPath)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"文件不存在: %s"}`, err.Error()), http.StatusNotFound)
		return
	}

	if info.IsDir() {
		http.Error(w, `{"error":"不能读取目录"}`, http.StatusBadRequest)
		return
	}

	// 限制文件大小（最大 2MB 用于预览）
	const maxPreviewSize = 2 * 1024 * 1024
	if info.Size() > maxPreviewSize {
		resp := FileContentResponse{
			Path:     relPath,
			Name:     filepath.Base(absPath),
			Content:  fmt.Sprintf("文件过大 (%s)，请下载查看", formatFileSize(info.Size())),
			Size:     info.Size(),
			IsBinary: true,
			Language: "",
		}
		_ = json.NewEncoder(w).Encode(resp)
		return
	}

	// 读取文件
	data, err := os.ReadFile(absPath)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"读取文件失败: %s"}`, err.Error()), http.StatusInternalServerError)
		return
	}

	// 检测是否为二进制文件
	isBinary := isBinaryContent(data)

	content := ""
	if isBinary {
		content = fmt.Sprintf("二进制文件 (%s)", formatFileSize(info.Size()))
	} else {
		content = string(data)
	}

	resp := FileContentResponse{
		Path:     relPath,
		Name:     filepath.Base(absPath),
		Content:  content,
		Size:     info.Size(),
		IsBinary: isBinary,
		Language: detectLanguage(filepath.Base(absPath)),
	}

	_ = json.NewEncoder(w).Encode(resp)
}

// handleFileDownload 下载文件
// GET /api/files/download?path=<relative_path>
func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")

	cwd := getSandboxCwd()
	reqPath := r.URL.Query().Get("path")

	if reqPath == "" {
		http.Error(w, "缺少 path 参数", http.StatusBadRequest)
		return
	}

	absPath, _, err := safePath(cwd, reqPath)
	if err != nil {
		http.Error(w, "路径不合法", http.StatusBadRequest)
		return
	}

	// 检查文件
	info, err := os.Stat(absPath)
	if err != nil {
		http.Error(w, "文件不存在", http.StatusNotFound)
		return
	}

	if info.IsDir() {
		http.Error(w, "不能下载目录", http.StatusBadRequest)
		return
	}

	// 打开文件
	f, err := os.Open(absPath)
	if err != nil {
		http.Error(w, "打开文件失败", http.StatusInternalServerError)
		return
	}
	defer f.Close()

	// 设置下载头
	fileName := filepath.Base(absPath)
	contentType := mime.TypeByExtension(filepath.Ext(absPath))
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))

	io.Copy(w, f)
}

// ============================================================================
// 辅助函数
// ============================================================================

// isBinaryContent 检测内容是否为二进制
func isBinaryContent(data []byte) bool {
	// 检查前 8KB
	checkLen := len(data)
	if checkLen > 8192 {
		checkLen = 8192
	}
	for i := 0; i < checkLen; i++ {
		if data[i] == 0 {
			return true
		}
	}
	return false
}

// formatFileSize 格式化文件大小
func formatFileSize(size int64) string {
	const (
		KB = 1024
		MB = KB * 1024
		GB = MB * 1024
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

// detectLanguage 根据文件扩展名检测语言
func detectLanguage(filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	langMap := map[string]string{
		".go":    "go",
		".py":    "python",
		".js":    "javascript",
		".ts":    "typescript",
		".tsx":   "typescript",
		".jsx":   "javascript",
		".rs":    "rust",
		".c":     "c",
		".cpp":   "cpp",
		".h":     "c",
		".hpp":   "cpp",
		".java":  "java",
		".rb":    "ruby",
		".php":   "php",
		".sh":    "bash",
		".bash":  "bash",
		".zsh":   "bash",
		".html":  "html",
		".css":   "css",
		".scss":  "css",
		".json":  "json",
		".yaml":  "yaml",
		".yml":   "yaml",
		".toml":  "toml",
		".xml":   "xml",
		".sql":   "sql",
		".md":    "markdown",
		".txt":   "text",
		".log":   "text",
		".conf":  "text",
		".cfg":   "text",
		".ini":   "text",
		".env":   "text",
		".dockerfile": "dockerfile",
		".proto": "protobuf",
		".swift": "swift",
		".kt":    "kotlin",
		".r":     "r",
		".lua":   "lua",
		".vim":   "vim",
		".el":    "lisp",
	}

	// 特殊文件名
	nameMap := map[string]string{
		"Makefile":    "makefile",
		"Dockerfile":  "dockerfile",
		"Jenkinsfile": "groovy",
		"Vagrantfile": "ruby",
		"Gemfile":     "ruby",
		"Rakefile":    "ruby",
		"CMakeLists.txt": "cmake",
	}

	if lang, ok := nameMap[filename]; ok {
		return lang
	}
	if lang, ok := langMap[ext]; ok {
		return lang
	}
	return ""
}
