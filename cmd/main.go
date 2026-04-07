package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"

	"github.com/anthropics/arsuf-code/internal/agent"
	"github.com/anthropics/arsuf-code/internal/api"
	"github.com/anthropics/arsuf-code/internal/config"
	appctx "github.com/anthropics/arsuf-code/internal/context"
	"github.com/anthropics/arsuf-code/internal/db"
	"github.com/anthropics/arsuf-code/internal/feature"
	"github.com/anthropics/arsuf-code/internal/hooks"
	"github.com/anthropics/arsuf-code/internal/logger"
	arsufmcp "github.com/anthropics/arsuf-code/internal/mcp"
	"github.com/anthropics/arsuf-code/internal/permission"
	"github.com/anthropics/arsuf-code/internal/sandbox"
	"github.com/anthropics/arsuf-code/internal/server"
	"github.com/anthropics/arsuf-code/internal/session"
	"github.com/anthropics/arsuf-code/internal/tools"
	"github.com/anthropics/arsuf-code/internal/ui"
	"github.com/spf13/cobra"
)

var (
	// CLI 标志
	flagPrompt       string
	flagModel        string
	flagProvider     string
	flagBaseURL      string
	flagMaxTurns     int
	flagVerbose      bool
	flagAllowedTools []string
	flagDenyTools    []string
	flagSkipPerms    bool
	flagOutputFormat string
	flagResume       string // Phase 3: 会话恢复
	flagMaxTokens    int    // Phase 3: 上下文 token 上限
	flagDisableSandbox bool  // Phase 6: OS 级沙箱（默认启用，此标志用于禁用）
	flagWeb          bool   // Web UI 模式
	flagWebPort      int    // Web UI 端口
	flagSandboxDir   string // 沙箱工作目录

	// 安全与限流
	flagAuthUser     string // Basic Auth 用户名
	flagAuthPass     string // Basic Auth 密码
	flagRateLimit    int    // 每分钟最大请求数
)

func main() {
	rootCmd := &cobra.Command{
		Use:   "arsuf [flags]",
		Short: "Arsuf Code - AI 编程助手 (Go 版)",
		Long: `Arsuf Code 是一个基于 LLM 的 AI 编程助手。
支持 Anthropic Claude 和 OpenAI 兼容 API（GPT、DeepSeek、通义千问等）。
支持交互式 REPL 模式和非交互式单次查询模式。`,
		RunE: runClaude,
	}

	// 注册标志
	rootCmd.Flags().StringVarP(&flagPrompt, "prompt", "p", "", "非交互模式：直接发送提示词并输出结果")
	rootCmd.Flags().StringVarP(&flagModel, "model", "m", "", "指定模型 (如: claude-sonnet-4-20250514, gpt-4o, deepseek-chat)")
	rootCmd.Flags().StringVar(&flagProvider, "provider", "", "API 提供商: anthropic, openai (默认自动检测)")
	rootCmd.Flags().StringVar(&flagBaseURL, "base-url", "", "自定义 API Base URL")
	rootCmd.Flags().IntVar(&flagMaxTurns, "max-turns", 0, "最大对话轮次 (0=无限制)")
	rootCmd.Flags().BoolVarP(&flagVerbose, "verbose", "v", false, "详细输出模式")
	rootCmd.Flags().StringSliceVar(&flagAllowedTools, "allowed-tools", nil, "允许的工具列表")
	rootCmd.Flags().StringSliceVar(&flagDenyTools, "deny-tools", nil, "禁止的工具列表")
	rootCmd.Flags().BoolVar(&flagSkipPerms, "dangerously-skip-permissions", false, "跳过所有权限检查（仅限无网络沙箱环境）")
	rootCmd.Flags().StringVarP(&flagOutputFormat, "output-format", "o", "text", "输出格式: text, json, stream-json")
	rootCmd.Flags().StringVar(&flagResume, "resume", "", "恢复会话: 指定会话 ID 或 'latest' 恢复最近会话")
	rootCmd.Flags().IntVar(&flagMaxTokens, "max-context-tokens", 100000, "上下文 token 上限，超过自动压缩")
	rootCmd.Flags().BoolVar(&flagDisableSandbox, "no-sandbox", false, "禁用 OS 级沙箱隔离（默认启用）")
	rootCmd.Flags().BoolVar(&flagWeb, "web", false, "启动 Web UI 模式（在浏览器中使用）")
	rootCmd.Flags().IntVar(&flagWebPort, "web-port", 3456, "Web UI 监听端口")
	rootCmd.Flags().StringVar(&flagSandboxDir, "sandbox-dir", "", "沙箱工作目录（默认 /tmp/arsuf/session-<随机ID>）")

	// 安全与限流标志
	rootCmd.Flags().StringVar(&flagAuthUser, "auth-user", "", "Web UI Basic Auth 用户名（需同时设置 --auth-pass）")
	rootCmd.Flags().StringVar(&flagAuthPass, "auth-pass", "", "Web UI Basic Auth 密码")
	rootCmd.Flags().IntVar(&flagRateLimit, "rate-limit", 0, "Web UI 每分钟最大请求数（0=不限制）")

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func runClaude(cmd *cobra.Command, args []string) error {
	// 0. 配置日志：--verbose 时输出调试日志到 stderr，否则静默
	if flagVerbose {
		log.SetOutput(os.Stderr)
		log.SetFlags(log.Ltime | log.Lmicroseconds)
		log.SetPrefix("[arsuf] ")
		log.Printf("调试日志已启用")
		// 初始化结构化日志（debug 级别）
		logger.Init(os.Stderr, logger.LevelDebug, true)
	} else {
		log.SetOutput(io.Discard)
		// 初始化结构化日志（info 级别，但默认不启用，除非设置了环境变量）
		if os.Getenv("ARSUF_JSON_LOG") != "" {
			logger.Init(os.Stderr, logger.LevelInfo, true)
		} else {
			logger.Init(io.Discard, logger.LevelInfo, false)
		}
	}

	// 1. 初始化 Feature Flag
	_ = feature.Global() // 触发单例初始化，加载配置
	if flagVerbose {
		feature.Set(feature.FlagVerboseLogging, true)
	}

	// 1.5 初始化沙箱工作目录
	sandboxDir, err := initSandboxDir(flagSandboxDir)
	if err != nil {
		return fmt.Errorf("初始化沙箱目录失败: %w", err)
	}
	if flagVerbose {
		fmt.Fprintf(os.Stderr, "📂 沙箱工作目录: %s\n", sandboxDir)
	}

	// 2. 加载配置（自动检测 Provider）
	cfg := config.Load()

	// CLI 参数覆盖
	if flagProvider != "" {
		cfg.Provider = config.Provider(flagProvider)
	}
	if flagModel != "" {
		cfg.Model = flagModel
	}
	if flagBaseURL != "" {
		cfg.BaseURL = flagBaseURL
	}
	cfg.Verbose = flagVerbose

	// 验证 API Key
	if cfg.APIKey == "" {
		switch cfg.Provider {
		case config.ProviderOpenAI:
			return fmt.Errorf("请设置 OPENAI_API_KEY 环境变量（或 LLM_API_KEY）")
		default:
			return fmt.Errorf("请设置 ANTHROPIC_API_KEY 环境变量（或 LLM_API_KEY）")
		}
	}

	// 2. 初始化工具集
	toolRegistry := tools.NewRegistry()

	// 3. 初始化 OS 级沙箱（默认启用，--no-sandbox 可禁用）
	var osSandbox *sandbox.OSSandbox
	if !flagDisableSandbox {
		sbConfig := sandbox.DefaultSandboxConfig()
		sbConfig.Enabled = true
		osSandbox = sandbox.NewOSSandbox(sbConfig)
		if !osSandbox.IsAvailable() {
			fmt.Fprintf(os.Stderr, "⚠️  OS 沙箱不可用: %s\n", osSandbox.GetUnavailableReason())
			osSandbox = nil
		} else {
			if flagVerbose {
				fmt.Fprintf(os.Stderr, "🛡️  OS 沙箱已启用\n")
			}
		}
	} else if flagVerbose {
		fmt.Fprintf(os.Stderr, "⚠️  OS 沙箱已禁用\n")
	}

	// 注册默认工具（带沙箱配置）
	// 设置全局沙箱根目录，所有文件工具都会受此限制
	tools.SetSandboxRoot(sandboxDir)
	toolRegistry.Register(&tools.BashTool{Sandbox: osSandbox})
	toolRegistry.Register(&tools.ReadTool{})
	toolRegistry.Register(&tools.WriteTool{})
	toolRegistry.Register(&tools.EditTool{})
	toolRegistry.Register(&tools.GrepTool{})
	toolRegistry.Register(&tools.GlobTool{})
	toolRegistry.Register(&tools.ListDirTool{})
	if feature.Enabled(feature.FlagWebSearch) {
		toolRegistry.Register(&tools.WebSearchTool{})
	}
	if feature.Enabled(feature.FlagWebFetch) {
		toolRegistry.Register(&tools.WebFetchTool{})
	}

	// 3.5 初始化 MCP 管理器（连接外部 MCP Server，注册工具）
	mcpMgr := arsufmcp.NewManager(flagVerbose)
	mcpCfg := arsufmcp.LoadDefaultConfig()
	if len(mcpCfg.Servers) > 0 {
		if err := mcpMgr.ConnectAll(context.Background(), mcpCfg); err != nil {
			fmt.Fprintf(os.Stderr, "⚠️  MCP 初始化警告: %v\n", err)
		}
		mcpMgr.RegisterTools(toolRegistry)
		if flagVerbose {
			fmt.Fprintf(os.Stderr, "🔌 MCP: %d 个服务器, %d 个工具已注册\n", mcpMgr.GetServerCount(), mcpMgr.GetToolCount())
		}
	}
	defer mcpMgr.Close()

	// 4. 初始化权限管理器
	permMgr := permission.NewManager(permission.ManagerConfig{
		SkipPermissions: flagSkipPerms,
		AllowedTools:    flagAllowedTools,
		DenyTools:       flagDenyTools,
	})

	// 5. 初始化 API 客户端
	client := api.NewClient(api.ClientConfig{
		Provider: cfg.Provider,
		APIKey:   cfg.APIKey,
		Model:    cfg.Model,
		BaseURL:  cfg.BaseURL,
	})

	// 6. 初始化上下文压缩管理器
	compactCfg := appctx.DefaultCompactConfig()
	compactCfg.Client = client
	compactCfg.Verbose = flagVerbose
	if flagMaxTokens > 0 {
		compactCfg.MaxContextTokens = flagMaxTokens
	}
	compactMgr := appctx.NewCompactManager(compactCfg)

	// 7. 初始化会话管理器（优先使用 SQLite，失败时回退到 JSON 文件）
	var sessionMgr session.SessionManager
	database, dbErr := db.Open("")
	if dbErr != nil {
		fmt.Fprintf(os.Stderr, "⚠️  SQLite 初始化失败，回退到 JSON 文件存储: %v\n", dbErr)
		jsonMgr, jsonErr := session.NewManager()
		if jsonErr != nil {
			fmt.Fprintf(os.Stderr, "⚠️  会话管理器初始化失败: %v\n", jsonErr)
		} else {
			sessionMgr = jsonMgr
		}
	} else {
		defer database.Close()
		sessionMgr = session.NewDBManager(database)
		if flagVerbose {
			fmt.Fprintf(os.Stderr, "🗄️  SQLite 会话存储已启用: %s\n", database.Path())
		}
	}

	// 8. 初始化 Hook 管理器
	var hookMgr *hooks.Manager
	if feature.Enabled(feature.FlagHookSystem) {
		hookMgr = hooks.NewManager()
		if err := hookMgr.LoadDefault(); err != nil {
			fmt.Fprintf(os.Stderr, "⚠️  Hook 配置加载失败: %v\n", err)
		}
	}

	// 9. 构建 Agent
	agCfg := agent.Config{
		Client:         client,
		Tools:          toolRegistry,
		Permissions:    permMgr,
		MaxTurns:       flagMaxTurns,
		Verbose:        flagVerbose,
		Provider:       string(cfg.Provider),
		CompactManager: compactMgr,
		SessionManager: sessionMgr,
		HookManager:    hookMgr,
	}
	ag := agent.New(agCfg)

	// 10. 注册 AgentTool（需要在 Agent 创建后注入 SubAgentRunner）
	if feature.Enabled(feature.FlagSubAgent) {
		toolRegistry.Register(&tools.AgentTool{
			Runner: agent.NewSubAgentRunner(agCfg),
		})
	}

	// 11. 处理会话恢复
	if flagResume != "" && sessionMgr != nil {
		var s *session.Session
		var resumeErr error

		if flagResume == "latest" {
			s, resumeErr = sessionMgr.ResumeLatest()
		} else {
			s, resumeErr = sessionMgr.Resume(flagResume)
		}

		if resumeErr != nil {
			return fmt.Errorf("恢复会话失败: %w", resumeErr)
		}

		// 恢复沙箱工作目录：切换到原始会话的工作目录（如果仍然存在）
		if s.WorkDir != "" {
			if info, statErr := os.Stat(s.WorkDir); statErr == nil && info.IsDir() {
				if chErr := os.Chdir(s.WorkDir); chErr == nil {
					tools.SetSandboxRoot(s.WorkDir)
					sandboxDir = s.WorkDir
					if flagVerbose {
						fmt.Fprintf(os.Stderr, "📂 已切换到原始沙箱目录: %s\n", s.WorkDir)
					}
				}
			} else if flagVerbose {
				fmt.Fprintf(os.Stderr, "⚠️  原始沙箱目录不存在: %s，使用当前目录\n", s.WorkDir)
			}
		}

		// 恢复消息历史到 Agent
		ag.SetMessages(s.Messages)
		fmt.Fprintf(os.Stderr, "✅ 已恢复会话 %s (%d 条消息, %s)\n", s.ID, s.MessageCount, s.Summary)
	} else if sessionMgr != nil {
		// 创建新会话
		sessionMgr.NewSession(cfg.Model, string(cfg.Provider))
	}

	// 12. 根据模式运行
	if flagPrompt != "" {
		// 非交互模式：单次查询
		return runNonInteractive(ag, flagPrompt, flagOutputFormat)
	}

	// Web UI 模式（权限请求通过前端页面交互）
	if flagWeb {
		return runWebUI(ag, cfg, sessionMgr, permMgr)
	}

	// 交互模式：REPL
	return ui.RunREPL(ag, cfg, sessionMgr, permMgr)
}

// runNonInteractive 非交互模式：发送单次提示词并输出结果
func runNonInteractive(ag *agent.Agent, prompt string, outputFormat string) error {
	result, err := ag.Run(prompt)
	if err != nil {
		return fmt.Errorf("执行失败: %w", err)
	}

	switch outputFormat {
	case "json":
		fmt.Println(result.ToJSON())
	case "stream-json":
		fmt.Println(result.ToJSON())
	default:
		fmt.Println(result.FinalText())
	}
	return nil
}

// runWebUI 启动 Web UI 模式
func runWebUI(ag *agent.Agent, cfg *config.Config, sessionMgr session.SessionManager, permMgr *permission.Manager) error {
	// 构建 Auth 配置（支持环境变量和 CLI 参数）
	authUser := firstNonEmptyStr(flagAuthUser, os.Getenv("ARSUF_AUTH_USER"))
	authPass := firstNonEmptyStr(flagAuthPass, os.Getenv("ARSUF_AUTH_PASS"))
	authCfg := server.BasicAuthConfig{
		Enabled:  authUser != "" && authPass != "",
		Username: authUser,
		Password: authPass,
	}

	// 构建限流配置
	rateLimit := flagRateLimit
	if rateLimit <= 0 {
		if envRL := os.Getenv("ARSUF_RATE_LIMIT"); envRL != "" {
			fmt.Sscanf(envRL, "%d", &rateLimit)
		}
	}
	rateCfg := server.RateLimitConfig{
		Enabled:        rateLimit > 0,
		RequestsPerMin: rateLimit,
		BurstSize:      10,
	}

	srv := server.New(server.Config{
		Port:        flagWebPort,
		Agent:       ag,
		AppConfig:   cfg,
		SessionMgr:  sessionMgr,
		PermMgr:     permMgr,
		OpenBrowser: true,
		Auth:        authCfg,
		RateLimit:   rateCfg,
	})
	return srv.Start()
}

// firstNonEmptyStr 返回第一个非空字符串
func firstNonEmptyStr(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// initSandboxDir 初始化沙箱工作目录
// 创建独立的沙箱目录并切换 cwd，确保 Agent 只能在沙箱内操作
func initSandboxDir(customDir string) (string, error) {
	var sandboxDir string

	if customDir != "" {
		// 使用用户指定的目录
		sandboxDir = customDir
	} else {
		// 默认: /tmp/arsuf/session-<随机ID>
		id := make([]byte, 8)
		if _, err := rand.Read(id); err != nil {
			return "", fmt.Errorf("生成随机 ID 失败: %w", err)
		}
		sessionID := hex.EncodeToString(id)
		sandboxDir = filepath.Join(os.TempDir(), "arsuf", "session-"+sessionID)
	}

	// 确保目录存在
	if err := os.MkdirAll(sandboxDir, 0755); err != nil {
		return "", fmt.Errorf("创建沙箱目录失败: %w", err)
	}

	// 切换工作目录到沙箱
	if err := os.Chdir(sandboxDir); err != nil {
		return "", fmt.Errorf("切换到沙箱目录失败: %w", err)
	}

	// 打印沙箱目录信息
	fmt.Fprintf(os.Stderr, "📂 沙箱目录: %s\n", sandboxDir)

	return sandboxDir, nil
}
