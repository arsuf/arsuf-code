package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

// GrepTool 代码搜索工具 — 对应 TS 版 GrepTool（基于 ripgrep）
type GrepTool struct{}

type grepInput struct {
	Pattern   string `json:"pattern"`
	Path      string `json:"path,omitempty"`
	Include   string `json:"include,omitempty"`
	UseRegex  bool   `json:"use_regex,omitempty"`
}

func (t *GrepTool) Name() string { return "Grep" }

func (t *GrepTool) Description() string {
	return `在文件中搜索文本或正则表达式模式。
默认使用 ripgrep (rg)，回退到 grep。
返回匹配的文件名和行内容。`
}

func (t *GrepTool) InputSchema() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"pattern": map[string]interface{}{
				"type":        "string",
				"description": "搜索模式（字符串或正则表达式）",
			},
			"path": map[string]interface{}{
				"type":        "string",
				"description": "搜索路径（默认当前目录）",
			},
			"include": map[string]interface{}{
				"type":        "string",
				"description": "文件名过滤（如 *.go）",
			},
		},
		"required": []string{"pattern"},
	}
}

func (t *GrepTool) Call(ctx context.Context, input json.RawMessage) (*Result, error) {
	var in grepInput
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, fmt.Errorf("解析输入失败: %w", err)
	}

	searchPath := "."
	if in.Path != "" {
		searchPath = resolvePath(in.Path)
	}

	// 沙箱路径检查
	if _, err := validateSandboxPath(searchPath); err != nil {
		return &Result{
			Output:  err.Error(),
			IsError: true,
		}, nil
	}

	// 尝试使用 ripgrep
	args := buildRgArgs(in, searchPath)
	rgPath, err := exec.LookPath("rg")
	if err != nil {
		// 回退到 grep
		return t.fallbackGrep(ctx, in, searchPath)
	}

	cmd := exec.CommandContext(ctx, rgPath, args...)
	cmd.Dir = getCwd()

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err = cmd.Run()
	output := stdout.String()

	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			if exitErr.ExitCode() == 1 {
				// rg 返回 1 表示无匹配
				return &Result{Output: "未找到匹配项"}, nil
			}
		}
		return &Result{
			Output:  fmt.Sprintf("搜索失败: %v\n%s", err, stderr.String()),
			IsError: true,
		}, nil
	}

	if output == "" {
		return &Result{Output: "未找到匹配项"}, nil
	}

	// 截断过长输出
	const maxOutput = 50000
	if len(output) > maxOutput {
		lines := strings.Split(output, "\n")
		truncated := strings.Join(lines[:min(len(lines), 200)], "\n")
		output = truncated + "\n... (结果已截断，请缩小搜索范围)"
	}

	return &Result{Output: output}, nil
}

func buildRgArgs(in grepInput, searchPath string) []string {
	args := []string{
		"--line-number",
		"--no-heading",
		"--color=never",
		"--max-count=50",
	}

	if in.Include != "" {
		args = append(args, "--glob", in.Include)
	}

	if !in.UseRegex {
		args = append(args, "--fixed-strings")
	}

	args = append(args, in.Pattern, searchPath)
	return args
}

func (t *GrepTool) fallbackGrep(ctx context.Context, in grepInput, searchPath string) (*Result, error) {
	args := []string{"-rn"}
	if !in.UseRegex {
		args = append(args, "-F")
	}
	if in.Include != "" {
		args = append(args, "--include", in.Include)
	}
	args = append(args, in.Pattern, searchPath)

	cmd := exec.CommandContext(ctx, "grep", args...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout

	err := cmd.Run()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			return &Result{Output: "未找到匹配项"}, nil
		}
		return &Result{Output: fmt.Sprintf("搜索失败: %v", err), IsError: true}, nil
	}

	return &Result{Output: stdout.String()}, nil
}

func (t *GrepTool) IsReadOnly(input json.RawMessage) bool       { return true }
func (t *GrepTool) IsConcurrencySafe(input json.RawMessage) bool { return true }
func (t *GrepTool) NeedsPermission(input json.RawMessage) bool   { return false }
func (t *GrepTool) UserFacingName(input json.RawMessage) string  { return "Grep" }

// ============================================================================
// GlobTool 文件搜索工具
// ============================================================================

// GlobTool 文件名搜索工具 — 对应 TS 版 GlobTool
type GlobTool struct{}

type globInput struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path,omitempty"`
}

func (t *GlobTool) Name() string { return "Glob" }

func (t *GlobTool) Description() string {
	return `按文件名模式搜索文件。使用 glob 模式匹配文件路径。
返回匹配的文件列表。`
}

func (t *GlobTool) InputSchema() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"pattern": map[string]interface{}{
				"type":        "string",
				"description": "glob 模式（如 **/*.go）",
			},
			"path": map[string]interface{}{
				"type":        "string",
				"description": "搜索根路径（默认当前目录）",
			},
		},
		"required": []string{"pattern"},
	}
}

func (t *GlobTool) Call(ctx context.Context, input json.RawMessage) (*Result, error) {
	var in globInput
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, fmt.Errorf("解析输入失败: %w", err)
	}

	searchPath := getCwd()
	if in.Path != "" {
		searchPath = resolvePath(in.Path)
	}

	// 沙箱路径检查
	if _, err := validateSandboxPath(searchPath); err != nil {
		return &Result{
			Output:  err.Error(),
			IsError: true,
		}, nil
	}

	// 使用 find 命令实现 glob
	args := []string{searchPath, "-name", in.Pattern, "-type", "f"}
	cmd := exec.CommandContext(ctx, "find", args...)

	var stdout bytes.Buffer
	cmd.Stdout = &stdout

	if err := cmd.Run(); err != nil {
		// find 可能因权限问题部分失败，仍然返回结果
		if stdout.Len() == 0 {
			return &Result{Output: "未找到匹配文件"}, nil
		}
	}

	output := strings.TrimSpace(stdout.String())
	if output == "" {
		return &Result{Output: "未找到匹配文件"}, nil
	}

	// 统计文件数
	files := strings.Split(output, "\n")
	header := fmt.Sprintf("找到 %d 个文件:\n", len(files))

	return &Result{Output: header + output}, nil
}

func (t *GlobTool) IsReadOnly(input json.RawMessage) bool       { return true }
func (t *GlobTool) IsConcurrencySafe(input json.RawMessage) bool { return true }
func (t *GlobTool) NeedsPermission(input json.RawMessage) bool   { return false }
func (t *GlobTool) UserFacingName(input json.RawMessage) string  { return "Glob" }

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
