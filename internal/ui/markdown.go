package ui

import (
	"os"
	"strings"
	"sync"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/styles"
)

// ============================================================================
// Markdown 渲染器 — 使用 glamour 库渲染终端 Markdown
// ============================================================================

var (
	mdRenderer     *glamour.TermRenderer
	mdRendererOnce sync.Once
)

// getMarkdownRenderer 获取或创建 Markdown 渲染器（单例）
func getMarkdownRenderer() *glamour.TermRenderer {
	mdRendererOnce.Do(func() {
		// 检测终端背景色，自动选择主题
		style := styles.DarkStyleConfig
		if isLightTerminal() {
			style = styles.LightStyleConfig
		}

		// 设置代码块样式：不使用边框，减少缩进
		style.CodeBlock.Margin = uintPtr(0)

		r, err := glamour.NewTermRenderer(
			glamour.WithStyles(style),
			glamour.WithWordWrap(0), // 不自动换行，让终端自己处理
		)
		if err != nil {
			// 创建失败时使用默认渲染器
			r, _ = glamour.NewTermRenderer(
				glamour.WithAutoStyle(),
				glamour.WithWordWrap(0),
			)
		}
		mdRenderer = r
	})
	return mdRenderer
}

// RenderMarkdown 渲染 Markdown 文本为终端格式
func RenderMarkdown(text string) string {
	// 如果文本不包含 Markdown 特征，直接返回
	if !containsMarkdown(text) {
		return text
	}

	renderer := getMarkdownRenderer()
	if renderer == nil {
		return text
	}

	rendered, err := renderer.Render(text)
	if err != nil {
		return text
	}

	// glamour 会在末尾添加多余的换行，清理一下
	rendered = strings.TrimRight(rendered, "\n")

	return rendered
}

// containsMarkdown 检测文本是否包含 Markdown 格式
// 简单启发式检测，避免对纯文本进行不必要的渲染
func containsMarkdown(text string) bool {
	// 检查常见 Markdown 标记
	markers := []string{
		"```",    // 代码块
		"# ",     // 标题
		"## ",    // 标题
		"### ",   // 标题
		"**",     // 粗体
		"- ",     // 无序列表
		"* ",     // 无序列表
		"1. ",    // 有序列表
		"| ",     // 表格
		"> ",     // 引用
		"[",      // 链接
	}

	for _, marker := range markers {
		if strings.Contains(text, marker) {
			return true
		}
	}

	return false
}

// isLightTerminal 检测终端是否使用浅色背景
func isLightTerminal() bool {
	// 通过 COLORFGBG 环境变量检测（某些终端设置）
	colorfgbg := os.Getenv("COLORFGBG")
	if colorfgbg != "" {
		parts := strings.Split(colorfgbg, ";")
		if len(parts) >= 2 {
			bg := parts[len(parts)-1]
			// 背景色值大于 8 通常表示浅色
			if bg == "15" || bg == "7" {
				return true
			}
		}
	}

	// 检查 macOS Terminal.app 的 TERM_PROGRAM
	if os.Getenv("TERM_PROGRAM") == "Apple_Terminal" {
		// Apple Terminal 默认浅色背景
		return false // 但现在大多数人用深色，保守返回 false
	}

	return false
}

// uintPtr 辅助函数：返回 uint 指针
func uintPtr(v uint) *uint {
	return &v
}
