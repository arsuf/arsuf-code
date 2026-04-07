package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/anthropics/arsuf-code/internal/feature"
	"github.com/anthropics/arsuf-code/internal/sandbox"
)

// BashTool Bash 命令执行工具 — 对应 TS 版 BashTool
type BashTool struct {
	Sandbox *sandbox.OSSandbox // OS 级沙箱（可选）
}

type bashInput struct {
	Command                  string `json:"command"`
	Timeout                  int    `json:"timeout,omitempty"`                     // 秒
	DangerouslyDisableSandbox bool   `json:"dangerouslyDisableSandbox,omitempty"` // 禁用沙箱
}

func (t *BashTool) Name() string { return "Bash" }

func (t *BashTool) Description() string {
	return `执行 shell 命令。每次调用都在新的 shell 中运行。
工作目录在调用之间保持不变。
长时间运行的命令应在后台运行（使用 &）。
不要运行需要用户交互的命令（如 vim、nano 等）。`
}

func (t *BashTool) InputSchema() map[string]interface{} {
	props := map[string]interface{}{
		"command": map[string]interface{}{
			"type":        "string",
			"description": "要执行的 shell 命令",
		},
		"timeout": map[string]interface{}{
			"type":        "integer",
			"description": "超时时间（秒），默认 120",
		},
	}

	// 如果 OS 沙箱启用，添加 dangerouslyDisableSandbox 参数
	if t.Sandbox != nil && t.Sandbox.IsEnabled() {
		props["dangerouslyDisableSandbox"] = map[string]interface{}{
			"type":        "boolean",
			"description": "禁用 OS 沙箱（需要用户确认）",
		}
	}

	return map[string]interface{}{
		"type":       "object",
		"properties": props,
		"required":   []string{"command"},
	}
}

func (t *BashTool) Call(ctx context.Context, input json.RawMessage) (*Result, error) {
	var in bashInput
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, fmt.Errorf("解析输入失败: %w", err)
	}

	cmdPreview := in.Command
	if len(cmdPreview) > 120 {
		cmdPreview = cmdPreview[:120] + "..."
	}
	log.Printf("[Bash] 开始执行: %s", cmdPreview)

	timeout := 120
	if in.Timeout > 0 {
		timeout = in.Timeout
	}
	log.Printf("[Bash] 超时设置: %ds", timeout)

	timeoutCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	// 查找可用的 shell
	shell := findShell()
	log.Printf("[Bash] Shell: %s", shell)

	// 命令沙箱检查（Feature Flag 控制）
	if feature.Enabled(feature.FlagCommandSandbox) {
		checkResult := sandbox.CheckCommand(in.Command)
		log.Printf("[Bash] 命令沙箱检查: %s (reason: %s)", checkResult.Decision, checkResult.Reason)
		if checkResult.Decision == sandbox.Deny {
			return &Result{
				Output:  fmt.Sprintf("命令被沙箱拒绝: %s", checkResult.Reason),
				IsError: true,
			}, nil
		}
	}

	// OS 级沙箱包装
	var cmd *exec.Cmd
	if t.Sandbox != nil && t.Sandbox.IsEnabled() && !in.DangerouslyDisableSandbox {
		log.Printf("[Bash] OS 沙箱已启用，包装命令...")
		binary, args, err := t.Sandbox.WrapCommand(in.Command, shell)
		if err != nil {
			log.Printf("[Bash] 沙箱包装失败: %v", err)
			return &Result{
				Output:  fmt.Sprintf("沙箱包装失败: %v", err),
				IsError: true,
			}, nil
		}
		log.Printf("[Bash] 沙箱命令: %s (args: %d)", binary, len(args))
		cmd = exec.CommandContext(timeoutCtx, binary, args...)
	} else {
		log.Printf("[Bash] 直接执行（无沙箱）")
		cmd = exec.CommandContext(timeoutCtx, shell, "-c", in.Command)
	}
	cmd.Dir = getCwd()
	cmd.Env = append(os.Environ(), "GIT_EDITOR=true", "CLAUDECODE=1")

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	log.Printf("[Bash] cmd.Run() 开始...")
	startTime := time.Now()
	err := cmd.Run()
	elapsed := time.Since(startTime)
	log.Printf("[Bash] cmd.Run() 结束, 耗时: %v, err: %v", elapsed, err)

	var output strings.Builder
	if stdout.Len() > 0 {
		output.WriteString(stdout.String())
	}
	if stderr.Len() > 0 {
		if output.Len() > 0 {
			output.WriteString("\n")
		}
		output.WriteString("STDERR:\n")
		output.WriteString(stderr.String())
	}

	log.Printf("[Bash] stdout: %d bytes, stderr: %d bytes", stdout.Len(), stderr.Len())

	if err != nil {
		exitCode := -1
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		}
		if timeoutCtx.Err() != nil {
			log.Printf("[Bash] ⚠️ 命令超时 (%ds)", timeout)
		}
		log.Printf("[Bash] 命令失败, exit code: %d", exitCode)
		return &Result{
			Output:  fmt.Sprintf("Exit code: %d\n%s", exitCode, output.String()),
			IsError: true,
		}, nil
	}

	result := output.String()
	if result == "" {
		result = "(无输出)"
	}

	// 截断过长输出
	const maxOutput = 100000
	if len(result) > maxOutput {
		log.Printf("[Bash] 输出过长 (%d bytes)，截断到 %d", len(result), maxOutput)
		result = result[:maxOutput] + "\n... (输出已截断)"
	}

	log.Printf("[Bash] ✅ 执行成功, 输出: %d bytes", len(result))
	return &Result{Output: result}, nil
}

func (t *BashTool) IsReadOnly(input json.RawMessage) bool    { return false }
func (t *BashTool) IsConcurrencySafe(input json.RawMessage) bool { return false }
func (t *BashTool) NeedsPermission(input json.RawMessage) bool  { return true }
func (t *BashTool) UserFacingName(input json.RawMessage) string { return "Bash" }

// findShell 查找可用的 shell
func findShell() string {
	// 优先使用环境变量
	if shell := os.Getenv("CLAUDE_CODE_SHELL"); shell != "" {
		return shell
	}
	if shell := os.Getenv("SHELL"); shell != "" {
		return shell
	}
	// 回退到常见 shell
	for _, sh := range []string{"/bin/zsh", "/bin/bash", "/bin/sh"} {
		if _, err := os.Stat(sh); err == nil {
			return sh
		}
	}
	return "/bin/sh"
}

// getCwd 获取当前工作目录
func getCwd() string {
	dir, err := os.Getwd()
	if err != nil {
		return "."
	}
	return dir
}
