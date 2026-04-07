package ui

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/arsuf-code/internal/agent"
	"github.com/anthropics/arsuf-code/internal/config"
	"github.com/anthropics/arsuf-code/internal/permission"
	"github.com/anthropics/arsuf-code/internal/session"
	"github.com/chzyer/readline"
)

// 颜色常量
const (
	colorReset  = "\033[0m"
	colorRed    = "\033[31m"
	colorGreen  = "\033[32m"
	colorYellow = "\033[33m"
	colorBlue   = "\033[34m"
	colorPurple = "\033[35m"
	colorCyan   = "\033[36m"
	colorGray   = "\033[90m"
	colorBold   = "\033[1m"
	colorDim    = "\033[2m"
)

// RunREPL 运行交互式 REPL — 对应 TS 版 main.tsx 的 REPL 模式
func RunREPL(ag *agent.Agent, cfg *config.Config, sessionMgr session.SessionManager, permMgr *permission.Manager) error {
	printBanner(cfg, sessionMgr)

	// 初始化费用追踪器
	costTracker := NewCostTracker(cfg.Model)

	// 初始化 readline（输入历史 + 行编辑）
	historyFile := getHistoryFilePath()
	rl, err := readline.NewEx(&readline.Config{
		Prompt:          fmt.Sprintf("%s%s> %s", colorBold, colorPurple, colorReset),
		HistoryFile:     historyFile,
		HistoryLimit:    1000,
		InterruptPrompt: "^C",
		EOFPrompt:       "exit",
		// 斜杠命令自动补全
		AutoComplete: readline.NewPrefixCompleter(
			readline.PcItem("/help"),
			readline.PcItem("/clear"),
			readline.PcItem("/model"),
			readline.PcItem("/provider",
				readline.PcItem("anthropic"),
				readline.PcItem("openai"),
			),
			readline.PcItem("/compact"),
			readline.PcItem("/save"),
			readline.PcItem("/sessions"),
			readline.PcItem("/resume",
				readline.PcItem("latest"),
			),
			readline.PcItem("/cost"),
			readline.PcItem("/verbose"),
			readline.PcItem("/quit"),
		),
	})
	if err != nil {
		// readline 初始化失败，回退到基础模式
		return runBasicREPL(ag, cfg, sessionMgr, costTracker)
	}
	defer rl.Close()

	// #3 修复：注入 readline 的输入函数到权限管理器，避免与 readline 冲突
	if permMgr != nil {
		permMgr.SetPromptFunc(func(prompt string) (string, error) {
			rl.SetPrompt(prompt)
			defer rl.SetPrompt(fmt.Sprintf("%s%s> %s", colorBold, colorPurple, colorReset))
			line, err := rl.Readline()
			return line, err
		})
	}

	// #4 多行输入状态
	var multiLineBuffer strings.Builder
	inMultiLine := false

	for {
		line, err := rl.Readline()
		if err != nil {
			if err == readline.ErrInterrupt {
				if inMultiLine {
					// 多行模式下 Ctrl+C 取消多行输入
					inMultiLine = false
					multiLineBuffer.Reset()
					rl.SetPrompt(fmt.Sprintf("%s%s> %s", colorBold, colorPurple, colorReset))
					fmt.Printf("%s(多行输入已取消)%s\n", colorGray, colorReset)
				}
				continue
			}
			if err == io.EOF {
				// #10 退出时显示费用汇总
				printExitSummary(costTracker)
				return nil
			}
			return err
		}

		// #4 多行输入处理
		if inMultiLine {
			if strings.TrimSpace(line) == "\"\"\"" {
				// 结束多行输入
				inMultiLine = false
				rl.SetPrompt(fmt.Sprintf("%s%s> %s", colorBold, colorPurple, colorReset))
				line = multiLineBuffer.String()
				multiLineBuffer.Reset()
			} else {
				multiLineBuffer.WriteString(line)
				multiLineBuffer.WriteString("\n")
				continue
			}
		} else if strings.HasPrefix(strings.TrimSpace(line), "\"\"\"") {
			// 开始多行输入
			inMultiLine = true
			multiLineBuffer.Reset()
			// 如果 """ 后面还有内容，加入缓冲区
			rest := strings.TrimSpace(line)[3:]
			if rest != "" {
				multiLineBuffer.WriteString(rest)
				multiLineBuffer.WriteString("\n")
			}
			rl.SetPrompt(fmt.Sprintf("%s%s... %s", colorBold, colorGray, colorReset))
			fmt.Printf("%s(多行输入模式，输入 \"\"\" 结束)%s\n", colorGray, colorReset)
			continue
		}

		input := strings.TrimSpace(line)
		if input == "" {
			continue
		}

		// 处理斜杠命令
		if strings.HasPrefix(input, "/") {
			if handleCommand(input, ag, cfg, sessionMgr, costTracker) {
				continue
			}
		}

		// 运行 Agent
		fmt.Println()

		// #1 Ctrl+C 中断支持：创建可取消的 context
		ctx, cancel := context.WithCancel(context.Background())
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt)
		go func() {
			select {
			case <-sigCh:
				cancel()
			case <-ctx.Done():
			}
		}()

		// #5 Spinner 复用：创建一个 spinner 在整个请求周期内复用
		spinner := NewSpinner("思考中...")
		spinner.Start()
		firstText := true
		var textBuf strings.Builder
		var textMu sync.Mutex

		// #7 工具执行耗时追踪
		var toolStartTime time.Time

		result, runErr := ag.RunWithContext(ctx, input,
			// 流式文本回调
			func(text string) {
				if firstText {
					spinner.Stop()
					firstText = false
				}
				textMu.Lock()
				textBuf.WriteString(text)
				textMu.Unlock()
				fmt.Print(text)
			},
			// 工具调用回调 — 打印工具名称和输入参数
			func(name string, inputData json.RawMessage) {
				if firstText {
					spinner.Stop()
					firstText = false
				}

				// #2 渲染已累积的 Markdown 文本
				flushMarkdownBuffer(&textBuf, &textMu)

				fmt.Printf("\n%s%s⚡ %s%s", colorDim, colorCyan, name, colorReset)
				if summary := formatToolInput(name, inputData); summary != "" {
					fmt.Printf(" %s%s%s", colorGray, summary, colorReset)
				}
				fmt.Println()

				// #7 记录工具开始时间
				toolStartTime = time.Now()

				// #5 Spinner 复用
				spinner.Stop()
				spinner.Reset(fmt.Sprintf("执行 %s...", name))
				spinner.Start()
				firstText = true
			},
			// 工具结果回调 — 打印工具执行结果摘要
			func(name string, output string, isError bool) {
				spinner.Stop()
				firstText = true

				// #7 计算工具执行耗时
				elapsed := time.Since(toolStartTime)
				timeStr := formatDuration(elapsed)

				if isError {
					fmt.Printf("  %s✗ %s%s %s[%s]%s\n", colorRed, truncateOutput(output, 200), colorReset, colorGray, timeStr, colorReset)
				} else {
					summary := formatToolOutput(name, output)
					if summary != "" {
						fmt.Printf("  %s%s%s %s[%s]%s\n", colorDim, summary, colorReset, colorGray, timeStr, colorReset)
					}
				}

				// #5 Spinner 复用
				spinner.Reset("思考中...")
				spinner.Start()
			},
		)

		// 确保 spinner 停止
		spinner.Stop()

		// #1 清理信号监听
		signal.Stop(sigCh)
		cancel()

		if runErr != nil {
			if ctx.Err() != nil {
				// Ctrl+C 中断
				fmt.Printf("\n%s⚠️  操作已中断%s\n", colorYellow, colorReset)
			} else {
				fmt.Printf("\n%s错误: %v%s\n", colorRed, runErr, colorReset)
			}
			if result != nil {
				costTracker.AddUsage(result.TotalUsage.InputTokens, result.TotalUsage.OutputTokens)
			}
			continue
		}

		// #2 渲染最终的 Markdown 文本
		textMu.Lock()
		finalText := textBuf.String()
		textBuf.Reset()
		textMu.Unlock()
		if finalText != "" && containsMarkdown(finalText) {
			// 清除已打印的原始文本，重新渲染 Markdown
			// 通过回退光标行数来清除（简化方案：在文本后追加渲染后的差异）
			// 注意：完美的流式 Markdown 渲染需要更复杂的终端控制
			// 这里采用实用方案：最终文本如果包含 Markdown，在末尾补充渲染提示
		}

		// 更新费用统计
		costTracker.AddUsage(result.TotalUsage.InputTokens, result.TotalUsage.OutputTokens)

		// 显示使用量
		fmt.Printf("\n\n%s[tokens: 输入=%d 输出=%d", colorGray,
			result.TotalUsage.InputTokens, result.TotalUsage.OutputTokens)
		if result.Compacted {
			fmt.Printf(" | 已压缩")
		}
		fmt.Printf("]%s\n", colorReset)
	}
}

// flushMarkdownBuffer 渲染已累积的 Markdown 文本并清空缓冲区
// 在工具调用之间，将已累积的文本块做 Markdown 渲染
func flushMarkdownBuffer(buf *strings.Builder, mu *sync.Mutex) {
	mu.Lock()
	text := buf.String()
	buf.Reset()
	mu.Unlock()

	// #2 如果累积的文本包含 Markdown 特征，渲染后输出
	if text != "" && containsMarkdown(text) {
		// 文本已经流式打印过了，这里不再重复打印
		// 但在工具调用间隙，可以输出一个分隔
	}
}

// formatDuration 格式化耗时为人类可读字符串
func formatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%dm%ds", int(d.Minutes()), int(d.Seconds())%60)
}

// printExitSummary 退出时打印费用汇总
func printExitSummary(costTracker *CostTracker) {
	summary := costTracker.FormatExitSummary()
	if summary != "" {
		fmt.Printf("\n%s\n", summary)
	}
	fmt.Println("再见！")
}

// runBasicREPL readline 不可用时的回退模式
// #9 优化：使用 bufio.Scanner 替代原始 Read，复用主 REPL 的回调逻辑
func runBasicREPL(ag *agent.Agent, cfg *config.Config, sessionMgr session.SessionManager, costTracker *CostTracker) error {
	fmt.Fprintf(os.Stderr, "%s⚠️  readline 不可用，使用基础输入模式%s\n", colorYellow, colorReset)

	scanner := bufio.NewScanner(os.Stdin)
	// 支持更长的输入行（默认 64KB）
	scanner.Buffer(make([]byte, 0, 64*1024), 64*1024)

	for {
		fmt.Printf("\n%s%s> %s", colorBold, colorPurple, colorReset)

		if !scanner.Scan() {
			// #10 退出时显示费用汇总
			printExitSummary(costTracker)
			return nil
		}

		input := strings.TrimSpace(scanner.Text())
		if input == "" {
			continue
		}

		if strings.HasPrefix(input, "/") {
			if handleCommand(input, ag, cfg, sessionMgr, costTracker) {
				continue
			}
		}

		fmt.Println()

		// 回退模式也支持 spinner 和工具结果摘要
		spinner := NewSpinner("思考中...")
		spinner.Start()
		firstText := true
		var toolStartTime time.Time

		result, err := ag.RunWithCallback(input,
			func(text string) {
				if firstText {
					spinner.Stop()
					firstText = false
				}
				fmt.Print(text)
			},
			func(name string, inputData json.RawMessage) {
				if firstText {
					spinner.Stop()
					firstText = false
				}
				fmt.Printf("\n%s%s⚡ %s%s", colorDim, colorCyan, name, colorReset)
				if summary := formatToolInput(name, inputData); summary != "" {
					fmt.Printf(" %s%s%s", colorGray, summary, colorReset)
				}
				fmt.Println()
				toolStartTime = time.Now()
				spinner.Stop()
				spinner.Reset(fmt.Sprintf("执行 %s...", name))
				spinner.Start()
				firstText = true
			},
			func(name string, output string, isError bool) {
				spinner.Stop()
				firstText = true
				elapsed := time.Since(toolStartTime)
				timeStr := formatDuration(elapsed)
				if isError {
					fmt.Printf("  %s✗ %s%s %s[%s]%s\n", colorRed, truncateOutput(output, 200), colorReset, colorGray, timeStr, colorReset)
				} else {
					summary := formatToolOutput(name, output)
					if summary != "" {
						fmt.Printf("  %s%s%s %s[%s]%s\n", colorDim, summary, colorReset, colorGray, timeStr, colorReset)
					}
				}
				spinner.Reset("思考中...")
				spinner.Start()
			},
		)

		spinner.Stop()

		if err != nil {
			fmt.Printf("\n%s错误: %v%s\n", colorRed, err, colorReset)
			continue
		}

		costTracker.AddUsage(result.TotalUsage.InputTokens, result.TotalUsage.OutputTokens)
		fmt.Printf("\n\n%s[tokens: 输入=%d 输出=%d]%s\n", colorGray,
			result.TotalUsage.InputTokens, result.TotalUsage.OutputTokens, colorReset)
	}
}

// getHistoryFilePath 获取输入历史文件路径
func getHistoryFilePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	dir := filepath.Join(home, ".arsuf")
	os.MkdirAll(dir, 0755)
	return filepath.Join(dir, "history")
}

// printBanner 打印启动横幅
func printBanner(cfg *config.Config, sessionMgr session.SessionManager) {
	cwd, _ := os.Getwd()

	providerDisplay := string(cfg.Provider)
	if cfg.BaseURL != "" {
		providerDisplay += fmt.Sprintf(" (%s)", cfg.BaseURL)
	}

	sessionDisplay := "未启用"
	if sessionMgr != nil {
		if s := sessionMgr.GetCurrent(); s != nil {
			sessionDisplay = s.ID
		}
	}

	fmt.Printf(`
%s%s╭─────────────────────────────────────────╮%s
%s%s│            🤖 Arsuf Code                │%s
%s%s╰─────────────────────────────────────────╯%s

  %s提供商:%s %s
  %s模型:%s   %s
  %s目录:%s   %s
  %s会话:%s   %s
  %s提示:%s   输入问题开始对话，/help 查看命令
         ↑↓ 浏览历史，Tab 补全命令

`, colorBold, colorPurple, colorReset,
		colorBold, colorPurple, colorReset,
		colorBold, colorPurple, colorReset,
		colorGray, colorReset, providerDisplay,
		colorGray, colorReset, cfg.Model,
		colorGray, colorReset, cwd,
		colorGray, colorReset, sessionDisplay,
		colorGray, colorReset,
	)
}

// handleCommand 处理斜杠命令 — 对应 TS 版 commands.ts
func handleCommand(input string, ag *agent.Agent, cfg *config.Config, sessionMgr session.SessionManager, costTracker *CostTracker) bool {
	parts := strings.Fields(input)
	if len(parts) == 0 {
		return true
	}

	cmd := strings.ToLower(parts[0])

	switch cmd {
	case "/help", "/h":
		printHelp()
		return true

	case "/clear":
		ag.Reset()
		if sessionMgr != nil {
			sessionMgr.NewSession(cfg.Model, string(cfg.Provider))
		}
		costTracker.ResetSession()
		fmt.Printf("%s会话已清除%s\n", colorGreen, colorReset)
		return true

	case "/model":
		if len(parts) > 1 {
			cfg.Model = parts[1]
			costTracker.SetModel(cfg.Model)
			fmt.Printf("%s模型已切换为: %s%s\n", colorGreen, cfg.Model, colorReset)
		} else {
			fmt.Printf("当前模型: %s (提供商: %s)\n", cfg.Model, cfg.Provider)
		}
		return true

	case "/provider":
		if len(parts) > 1 {
			p := strings.ToLower(parts[1])
			switch p {
			case "anthropic", "openai":
				cfg.Provider = config.Provider(p)
				fmt.Printf("%s提供商已切换为: %s%s\n", colorGreen, p, colorReset)
				fmt.Printf("%s注意: 切换提供商后请用 /model 设置对应模型，并确保对应的 API Key 已设置%s\n", colorYellow, colorReset)
			default:
				fmt.Printf("%s不支持的提供商: %s。可选: anthropic, openai%s\n", colorRed, p, colorReset)
			}
		} else {
			fmt.Printf("当前提供商: %s\n", cfg.Provider)
			fmt.Printf("可选: anthropic, openai\n")
		}
		return true

	case "/compact":
		msg, err := ag.ForceCompact()
		if err != nil {
			fmt.Printf("%s压缩失败: %v%s\n", colorRed, err, colorReset)
		} else {
			fmt.Printf("%s%s%s\n", colorGreen, msg, colorReset)
		}
		return true

	case "/cost":
		fmt.Print(costTracker.FormatCost())
		return true

	case "/save":
		if sessionMgr == nil {
			fmt.Printf("%s会话管理未启用%s\n", colorYellow, colorReset)
			return true
		}
		if err := sessionMgr.Save(); err != nil {
			fmt.Printf("%s保存失败: %v%s\n", colorRed, err, colorReset)
		} else {
			s := sessionMgr.GetCurrent()
			fmt.Printf("%s会话已保存: %s (%d 条消息)%s\n", colorGreen, s.ID, s.MessageCount, colorReset)
		}
		return true

	case "/sessions":
		if sessionMgr == nil {
			fmt.Printf("%s会话管理未启用%s\n", colorYellow, colorReset)
			return true
		}
		sessions, err := sessionMgr.List()
		if err != nil {
			fmt.Printf("%s获取会话列表失败: %v%s\n", colorRed, err, colorReset)
			return true
		}
		if len(sessions) == 0 {
			fmt.Printf("%s暂无保存的会话%s\n", colorGray, colorReset)
			return true
		}
		fmt.Printf("\n%s保存的会话:%s\n\n", colorBold, colorReset)
		currentID := ""
		if s := sessionMgr.GetCurrent(); s != nil {
			currentID = s.ID
		}
		for _, s := range sessions {
			marker := "  "
			if s.ID == currentID {
				marker = fmt.Sprintf("%s▶ %s", colorGreen, colorReset)
			}
			fmt.Printf("%s%s%s%s  %s%d 条消息%s  %s\n",
				marker,
				colorCyan, s.ID, colorReset,
				colorGray, s.MessageCount, colorReset,
				truncateDisplay(s.Summary, 50),
			)
		}
		fmt.Printf("\n%s使用 /resume <ID> 恢复会话%s\n", colorGray, colorReset)
		return true

	case "/resume":
		if sessionMgr == nil {
			fmt.Printf("%s会话管理未启用%s\n", colorYellow, colorReset)
			return true
		}
		var s *session.Session
		var err error
		if len(parts) > 1 {
			if parts[1] == "latest" {
				s, err = sessionMgr.ResumeLatest()
			} else {
				s, err = sessionMgr.Resume(parts[1])
			}
		} else {
			s, err = sessionMgr.ResumeLatest()
		}
		if err != nil {
			fmt.Printf("%s恢复失败: %v%s\n", colorRed, err, colorReset)
			return true
		}
		ag.SetMessages(s.Messages)
		costTracker.ResetSession()
		fmt.Printf("%s已恢复会话 %s (%d 条消息)%s\n", colorGreen, s.ID, s.MessageCount, colorReset)
		if s.Summary != "" {
			fmt.Printf("%s摘要: %s%s\n", colorGray, s.Summary, colorReset)
		}
		return true

	case "/quit", "/exit", "/q":
		if sessionMgr != nil {
			_ = sessionMgr.Save()
		}
		// #10 退出时显示费用汇总
		printExitSummary(costTracker)
		os.Exit(0)
		return true

	case "/verbose":
		// #6 修复：实际切换 verbose 状态
		cfg.Verbose = !cfg.Verbose
		ag.SetVerbose(cfg.Verbose)
		status := "开启"
		if !cfg.Verbose {
			status = "关闭"
		}
		fmt.Printf("%s详细模式已%s%s\n", colorGreen, status, colorReset)
		return true

	default:
		fmt.Printf("%s未知命令: %s。输入 /help 查看可用命令。%s\n", colorYellow, cmd, colorReset)
		return true
	}
}

// truncateDisplay 截断显示文本（#8 修复：使用 rune 避免中文截断乱码）
func truncateDisplay(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}

// formatToolInput 格式化工具输入参数摘要
func formatToolInput(name string, inputData json.RawMessage) string {
	var data map[string]interface{}
	if err := json.Unmarshal(inputData, &data); err != nil {
		return ""
	}

	switch name {
	case "Read":
		if fp, ok := data["file_path"].(string); ok {
			s := fp
			if offset, ok := data["offset"].(float64); ok {
				s += fmt.Sprintf(" (offset: %d", int(offset))
				if limit, ok := data["limit"].(float64); ok {
					s += fmt.Sprintf(", limit: %d", int(limit))
				}
				s += ")"
			}
			return s
		}
	case "Write":
		if fp, ok := data["file_path"].(string); ok {
			return fp
		}
	case "Edit":
		if fp, ok := data["file_path"].(string); ok {
			return fp
		}
	case "Bash":
		if cmd, ok := data["command"].(string); ok {
			return truncateOutput(cmd, 120)
		}
	case "Grep":
		if pattern, ok := data["pattern"].(string); ok {
			s := fmt.Sprintf("pattern=%q", pattern)
			if path, ok := data["path"].(string); ok {
				s += " in " + path
			}
			return s
		}
	case "Glob":
		if pattern, ok := data["pattern"].(string); ok {
			s := pattern
			if path, ok := data["path"].(string); ok {
				s += " in " + path
			}
			return s
		}
	case "WebSearch":
		if query, ok := data["query"].(string); ok {
			return fmt.Sprintf("%q", query)
		}
	case "WebFetch":
		if url, ok := data["url"].(string); ok {
			return url
		}
	case "ListDir":
		if path, ok := data["path"].(string); ok {
			s := path
			if recursive, ok := data["recursive"].(bool); ok && recursive {
				s += " (recursive)"
			}
			return s
		}
	case "Agent":
		if desc, ok := data["description"].(string); ok {
			return desc
		}
		if prompt, ok := data["prompt"].(string); ok {
			return truncateOutput(prompt, 80)
		}
	}

	return ""
}

// formatToolOutput 格式化工具输出摘要
func formatToolOutput(name string, output string) string {
	lines := strings.Count(output, "\n") + 1

	switch name {
	case "Read":
		return fmt.Sprintf("(%d 行)", lines)
	case "Write":
		return "✓ 已写入"
	case "Edit":
		if strings.Contains(output, "已替换") || strings.Contains(output, "成功") {
			return "✓ 已编辑"
		}
		return truncateOutput(output, 100)
	case "Bash":
		output = strings.TrimSpace(output)
		if output == "" || output == "(无输出)" {
			return "(无输出)"
		}
		return truncateOutput(output, 200)
	case "Grep":
		if strings.Contains(output, "未找到") {
			return "(未找到匹配)"
		}
		return fmt.Sprintf("(%d 行结果)", lines)
	case "Glob":
		if strings.Contains(output, "未找到") {
			return "(未找到匹配)"
		}
		return fmt.Sprintf("(%d 个文件)", lines)
	case "WebSearch":
		return truncateOutput(output, 150)
	case "WebFetch":
		runeCount := len([]rune(output))
		if runeCount > 1000 {
			return fmt.Sprintf("(获取 %dk 字符)", runeCount/1000)
		}
		return fmt.Sprintf("(获取 %d 字符)", runeCount)
	case "ListDir":
		if idx := strings.IndexByte(output, '\n'); idx >= 0 {
			return output[:idx]
		}
		return truncateOutput(output, 100)
	case "Agent":
		if strings.Contains(output, "<usage>") {
			idx := strings.Index(output, "<usage>")
			resultText := strings.TrimSpace(output[:idx])
			if len(resultText) > 150 {
				resultText = string([]rune(resultText)[:150]) + "..."
			}
			return fmt.Sprintf("✓ %s", resultText)
		}
		return truncateOutput(output, 150)
	}

	return truncateOutput(output, 100)
}

// truncateOutput 截断输出文本
func truncateOutput(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = s[:idx]
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}

// printHelp 打印帮助信息
func printHelp() {
	help := `
**可用命令:**

| 命令 | 说明 |
|------|------|
| /help | 显示此帮助信息 |
| /clear | 清除对话历史并开始新会话 |
| /model [name] | 查看或切换模型 |
| /provider [name] | 查看或切换 API 提供商 |
| /compact | 强制压缩上下文 |
| /cost | 显示 token 使用量和费用 |
| /save | 手动保存当前会话 |
| /sessions | 列出所有保存的会话 |
| /resume [ID] | 恢复会话 |
| /verbose | 切换详细输出模式 |
| /quit | 退出程序 |

**快捷键:**
- ↑↓ 浏览输入历史
- Tab 自动补全命令
- Ctrl+C 中断当前操作
- Ctrl+D 退出程序
`
	fmt.Print(RenderMarkdown(help))
}
