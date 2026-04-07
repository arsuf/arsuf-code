package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// WriteTool 文件写入工具 — 对应 TS 版 FileWriteTool
type WriteTool struct{}

type writeInput struct {
	FilePath string `json:"file_path"`
	Content  string `json:"content"`
}

func (t *WriteTool) Name() string { return "Write" }

func (t *WriteTool) Description() string {
	return `将内容写入文件。如果文件不存在则创建，如果存在则覆盖。
会自动创建必要的父目录。`
}

func (t *WriteTool) InputSchema() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"file_path": map[string]interface{}{
				"type":        "string",
				"description": "要写入的文件路径",
			},
			"content": map[string]interface{}{
				"type":        "string",
				"description": "要写入的文件内容",
			},
		},
		"required": []string{"file_path", "content"},
	}
}

func (t *WriteTool) Call(ctx context.Context, input json.RawMessage) (*Result, error) {
	var in writeInput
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

	// 创建父目录
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return &Result{
			Output:  fmt.Sprintf("创建目录失败: %v", err),
			IsError: true,
		}, nil
	}

	// 写入文件
	if err := os.WriteFile(path, []byte(in.Content), 0644); err != nil {
		return &Result{
			Output:  fmt.Sprintf("写入文件失败: %v", err),
			IsError: true,
		}, nil
	}

	return &Result{Output: fmt.Sprintf("已写入 %s (%d 字节)", path, len(in.Content))}, nil
}

func (t *WriteTool) IsReadOnly(input json.RawMessage) bool       { return false }
func (t *WriteTool) IsConcurrencySafe(input json.RawMessage) bool { return false }
func (t *WriteTool) NeedsPermission(input json.RawMessage) bool   { return true }
func (t *WriteTool) UserFacingName(input json.RawMessage) string  { return "Write" }
