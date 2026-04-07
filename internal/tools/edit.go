package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// EditTool 文件编辑工具 — 对应 TS 版 FileEditTool（搜索替换模式）
type EditTool struct{}

type editInput struct {
	FilePath  string `json:"file_path"`
	OldString string `json:"old_string"`
	NewString string `json:"new_string"`
}

func (t *EditTool) Name() string { return "Edit" }

func (t *EditTool) Description() string {
	return `通过搜索替换编辑文件。old_string 必须精确匹配文件中的内容（包括空白和缩进）。
一次只替换一处。如果需要多处替换，请多次调用。`
}

func (t *EditTool) InputSchema() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"file_path": map[string]interface{}{
				"type":        "string",
				"description": "要编辑的文件路径",
			},
			"old_string": map[string]interface{}{
				"type":        "string",
				"description": "要替换的原始文本（必须精确匹配）",
			},
			"new_string": map[string]interface{}{
				"type":        "string",
				"description": "替换后的新文本",
			},
		},
		"required": []string{"file_path", "old_string", "new_string"},
	}
}

func (t *EditTool) Call(ctx context.Context, input json.RawMessage) (*Result, error) {
	var in editInput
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

	// 读取文件
	data, err := os.ReadFile(path)
	if err != nil {
		return &Result{
			Output:  fmt.Sprintf("读取文件失败: %v", err),
			IsError: true,
		}, nil
	}

	content := string(data)

	// 检查 old_string 是否存在
	count := strings.Count(content, in.OldString)
	if count == 0 {
		return &Result{
			Output:  "old_string 在文件中未找到。请确保精确匹配（包括空白和缩进）。",
			IsError: true,
		}, nil
	}
	if count > 1 {
		return &Result{
			Output:  fmt.Sprintf("old_string 在文件中匹配了 %d 处。请提供更多上下文以唯一标识要替换的位置。", count),
			IsError: true,
		}, nil
	}

	// 执行替换
	newContent := strings.Replace(content, in.OldString, in.NewString, 1)

	// 写回文件
	if err := os.WriteFile(path, []byte(newContent), 0644); err != nil {
		return &Result{
			Output:  fmt.Sprintf("写入文件失败: %v", err),
			IsError: true,
		}, nil
	}

	return &Result{Output: fmt.Sprintf("已编辑 %s", path)}, nil
}

func (t *EditTool) IsReadOnly(input json.RawMessage) bool       { return false }
func (t *EditTool) IsConcurrencySafe(input json.RawMessage) bool { return false }
func (t *EditTool) NeedsPermission(input json.RawMessage) bool   { return true }
func (t *EditTool) UserFacingName(input json.RawMessage) string  { return "Edit" }
