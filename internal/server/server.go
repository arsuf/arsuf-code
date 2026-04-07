package server

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/anthropics/arsuf-code/internal/agent"
	apiPkg "github.com/anthropics/arsuf-code/internal/api"
	"github.com/anthropics/arsuf-code/internal/config"
	"github.com/anthropics/arsuf-code/internal/logger"
	"github.com/anthropics/arsuf-code/internal/permission"
	"github.com/anthropics/arsuf-code/internal/session"
	"github.com/anthropics/arsuf-code/internal/tools"
	"github.com/anthropics/arsuf-code/internal/ui"
)

//go:embed static/*
var staticFiles embed.FS

// Config Web 服务器配置
type Config struct {
	Port        int
	Agent       *agent.Agent
	AppConfig   *config.Config
	SessionMgr  session.SessionManager
	PermMgr     *permission.Manager
	OpenBrowser bool

	// 安全与限流
	Auth      BasicAuthConfig
	RateLimit RateLimitConfig
}

// Server Web 服务器
type Server struct {
	config      Config
	costTracker *ui.CostTracker
	httpServer  *http.Server
	startTime   time.Time
	log         *logger.Logger
}

// New 创建 Web 服务器
func New(cfg Config) *Server {
	return &Server{
		config:      cfg,
		costTracker: ui.NewCostTracker(cfg.AppConfig.Model),
		startTime:   time.Now(),
		log:         logger.Global().WithComponent("server"),
	}
}

// Start 启动 Web 服务器（阻塞，直到收到中断信号）
func (s *Server) Start() error {
	mux := http.NewServeMux()

	// 静态文件服务（前端 SPA）
	staticFS, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return fmt.Errorf("加载静态文件失败: %w", err)
	}
	mux.Handle("/", http.FileServer(http.FS(staticFS)))

	// WebSocket 端点
	mux.HandleFunc("/ws", s.handleWebSocket)

	// API 端点：获取配置信息
	mux.HandleFunc("/api/config", s.handleConfig)

	// API 端点：沙箱文件浏览
	mux.HandleFunc("/api/files", s.handleFileList)
	mux.HandleFunc("/api/files/read", s.handleFileRead)
	mux.HandleFunc("/api/files/download", s.handleFileDownload)

	// API 端点：会话管理
	mux.HandleFunc("/api/sessions", s.handleSessionList)
	mux.HandleFunc("/api/sessions/detail", s.handleSessionDetail)
	mux.HandleFunc("/api/sessions/rename", s.handleSessionRename)

	// API 端点：模型切换
	mux.HandleFunc("/api/models", s.handleModelList)
	mux.HandleFunc("/api/models/switch", s.handleModelSwitch)

	// 健康检查端点（不需要认证和限流）
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/ready", s.handleReady)

	// 应用中间件链: CORS → RateLimit → BasicAuth → mux
	var handler http.Handler = mux
	handler = basicAuthMiddleware(s.config.Auth, handler)
	handler = rateLimitMiddleware(s.config.RateLimit, handler)
	handler = corsMiddleware(handler)

	addr := fmt.Sprintf("127.0.0.1:%d", s.config.Port)
	s.httpServer = &http.Server{
		Addr:    addr,
		Handler: handler,
	}

	// 获取实际监听端口（如果指定 0 则自动分配）
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("监听端口失败: %w", err)
	}

	actualAddr := listener.Addr().String()
	url := fmt.Sprintf("http://%s", actualAddr)

	fmt.Fprintf(os.Stderr, "\n🌐 Arsuf Code Web UI 已启动\n")
	fmt.Fprintf(os.Stderr, "   地址: %s\n", url)
	if s.config.Auth.Enabled {
		fmt.Fprintf(os.Stderr, "   🔒 Basic Auth 已启用 (用户: %s)\n", s.config.Auth.Username)
	}
	if s.config.RateLimit.Enabled {
		fmt.Fprintf(os.Stderr, "   ⏱️  频率限制: %d 请求/分钟\n", s.config.RateLimit.RequestsPerMin)
	}
	fmt.Fprintf(os.Stderr, "   按 Ctrl+C 停止服务\n\n")

	// 结构化日志记录启动信息
	s.log.Info("Web UI 已启动", logger.F(
		"addr", actualAddr,
		"auth_enabled", s.config.Auth.Enabled,
		"rate_limit_enabled", s.config.RateLimit.Enabled,
	))

	// 自动打开浏览器
	if s.config.OpenBrowser {
		go openBrowser(url)
	}

	// 优雅关闭：监听中断信号
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		<-sigCh
		fmt.Fprintf(os.Stderr, "\n🛑 正在关闭 Web 服务...\n")
		ctx, cancel := context.WithTimeout(context.Background(), 5_000_000_000) // 5s
		defer cancel()
		_ = s.httpServer.Shutdown(ctx)
	}()

	err = s.httpServer.Serve(listener)
	if err == http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "✅ Web 服务已关闭\n")
		return nil
	}
	return err
}

// Shutdown 优雅关闭
func (s *Server) Shutdown(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}

// configResponse API 配置响应
type configResponse struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Cwd      string `json:"cwd"`
}

// handleConfig 返回当前配置信息（安全 JSON 序列化）
func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	// 优先使用沙箱根目录
	cwd := tools.GetSandboxRoot()
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	resp := configResponse{
		Provider: string(s.config.AppConfig.Provider),
		Model:    s.config.AppConfig.Model,
		Cwd:      cwd,
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// openBrowser 打开默认浏览器
func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux":
		cmd = exec.Command("xdg-open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		return
	}
	_ = cmd.Start()
}

// modelOption 模型选项
type modelOption struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Label    string `json:"label"`
}

// handleModelList 返回可用的模型列表
func (s *Server) handleModelList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	// 始终显示所有已知 provider 的模型，让用户自由选择
	// 切换时如果缺少 API Key 会返回错误提示
	models := []modelOption{
		// Anthropic
		{Provider: "anthropic", Model: "claude-sonnet-4-20250514", Label: "Claude Sonnet 4"},
		{Provider: "anthropic", Model: "claude-opus-4-20250514", Label: "Claude Opus 4"},
		{Provider: "anthropic", Model: "claude-3-5-haiku-20241022", Label: "Claude 3.5 Haiku"},
		// OpenAI
		{Provider: "openai", Model: "gpt-4o", Label: "GPT-4o"},
		{Provider: "openai", Model: "gpt-4o-mini", Label: "GPT-4o Mini"},
		{Provider: "openai", Model: "o3-mini", Label: "o3-mini"},
		// Gemini
		{Provider: "gemini", Model: "gemini-2.5-pro", Label: "Gemini 2.5 Pro"},
		{Provider: "gemini", Model: "gemini-2.5-flash", Label: "Gemini 2.5 Flash"},
		{Provider: "gemini", Model: "gemini-2.0-flash", Label: "Gemini 2.0 Flash"},
		// DeepSeek
		{Provider: "deepseek", Model: "deepseek-chat", Label: "DeepSeek V3"},
		{Provider: "deepseek", Model: "deepseek-reasoner", Label: "DeepSeek R1"},
	}

	result := struct {
		Current struct {
			Provider string `json:"provider"`
			Model    string `json:"model"`
		} `json:"current"`
		Models []modelOption `json:"models"`
	}{
		Models: models,
	}
	result.Current.Provider = string(s.config.AppConfig.Provider)
	result.Current.Model = s.config.AppConfig.Model

	_ = json.NewEncoder(w).Encode(result)
}

// switchRequest 模型切换请求
type switchRequest struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// handleModelSwitch 切换模型
// POST /api/models/switch {"provider":"gemini","model":"gemini-2.0-flash"}
func (s *Server) handleModelSwitch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	var req switchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
		return
	}

	if req.Model == "" {
		http.Error(w, `{"error":"model is required"}`, http.StatusBadRequest)
		return
	}

	provider := config.Provider(req.Provider)
	if provider == "" {
		provider = s.config.AppConfig.Provider
	}

	// 根据 provider 获取对应的 API Key 和 BaseURL
	var apiKey, baseURL string
	switch provider {
	case config.ProviderOpenAI:
		apiKey = firstEnv("OPENAI_API_KEY", "LLM_API_KEY")
		baseURL = firstEnv("OPENAI_BASE_URL", "OPENAI_API_BASE", "LLM_BASE_URL")
	case config.ProviderGemini:
		apiKey = firstEnv("GEMINI_API_KEY", "GOOGLE_API_KEY", "LLM_API_KEY")
		baseURL = firstEnv("GEMINI_BASE_URL", "LLM_BASE_URL")
		if baseURL == "" {
			baseURL = config.GeminiOpenAIBaseURL
		}
	case config.ProviderDeepSeek:
		apiKey = firstEnv("DEEPSEEK_API_KEY", "LLM_API_KEY")
		baseURL = firstEnv("DEEPSEEK_BASE_URL", "LLM_BASE_URL")
		if baseURL == "" {
			baseURL = config.DeepSeekBaseURL
		}
	default: // anthropic
		apiKey = firstEnv("ANTHROPIC_API_KEY", "LLM_API_KEY")
		baseURL = firstEnv("ANTHROPIC_BASE_URL", "LLM_BASE_URL")
	}

	if apiKey == "" {
		http.Error(w, fmt.Sprintf(`{"error":"no API key configured for provider %s"}`, provider), http.StatusBadRequest)
		return
	}

	// 创建新的 API Client
	newClient := apiPkg.NewClient(apiPkg.ClientConfig{
		Provider: provider,
		APIKey:   apiKey,
		Model:    req.Model,
		BaseURL:  baseURL,
	})

	// 更新 Agent 的 Client 和 Provider
	s.config.Agent.SetClient(newClient)
	s.config.Agent.SetProvider(string(provider))

	// 切换模型后清空对话历史，避免旧上下文干扰新模型
	s.config.Agent.Reset()

	// 更新配置
	s.config.AppConfig.Provider = provider
	s.config.AppConfig.Model = req.Model

	// 新建会话
	if s.config.SessionMgr != nil {
		s.config.SessionMgr.NewSession(req.Model, string(provider))
	}

	// 重置费用追踪器
	s.costTracker.SetModel(req.Model)
	s.costTracker.ResetSession()

	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":   "ok",
		"provider": string(provider),
		"model":    req.Model,
	})
}

// firstEnv 返回第一个非空的环境变量值
func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

// handleSessionList 返回近期会话列表
// GET /api/sessions?limit=<n>
func (s *Server) handleSessionList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	if s.config.SessionMgr == nil {
		_ = json.NewEncoder(w).Encode([]interface{}{})
		return
	}

	sessions, err := s.config.SessionMgr.List()
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, err.Error()), http.StatusInternalServerError)
		return
	}

	// 限制返回数量
	limit := 20
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := fmt.Sscanf(l, "%d", &limit); n == 1 && err == nil && limit > 0 {
			// ok
		}
	}
	if limit > len(sessions) {
		limit = len(sessions)
	}
	sessions = sessions[:limit]

	_ = json.NewEncoder(w).Encode(sessions)
}

// handleSessionDetail 返回完整会话数据（含消息）
// GET /api/sessions/detail?id=<session_id>
func (s *Server) handleSessionDetail(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	sessionID := r.URL.Query().Get("id")
	if sessionID == "" {
		http.Error(w, `{"error":"missing session id"}`, http.StatusBadRequest)
		return
	}

	if s.config.SessionMgr == nil {
		http.Error(w, `{"error":"session manager not available"}`, http.StatusInternalServerError)
		return
	}

	session, err := s.config.SessionMgr.Load(sessionID)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, err.Error()), http.StatusNotFound)
		return
	}

	_ = json.NewEncoder(w).Encode(session)
}

// renameRequest 会话重命名请求
type renameRequest struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// handleSessionRename 重命名会话
// POST /api/sessions/rename {"id":"xxx","name":"新名称"}
func (s *Server) handleSessionRename(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	var req renameRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
		return
	}

	if req.ID == "" || req.Name == "" {
		http.Error(w, `{"error":"id and name are required"}`, http.StatusBadRequest)
		return
	}

	if s.config.SessionMgr == nil {
		http.Error(w, `{"error":"session manager not available"}`, http.StatusInternalServerError)
		return
	}

	if err := s.config.SessionMgr.Rename(req.ID, req.Name); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, err.Error()), http.StatusInternalServerError)
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]string{
		"status": "ok",
		"id":     req.ID,
		"name":   req.Name,
	})
}

// ============================================================================
// 健康检查端点
// ============================================================================

// healthResponse 健康检查响应
type healthResponse struct {
	Status    string `json:"status"`
	Uptime    string `json:"uptime"`
	Version   string `json:"version"`
	GoVersion string `json:"go_version"`
	Provider  string `json:"provider"`
	Model     string `json:"model"`
}

// handleHealth 健康检查端点
// GET /health — 返回服务状态（不需要认证）
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	uptime := time.Since(s.startTime)
	resp := healthResponse{
		Status:    "ok",
		Uptime:    formatDuration(uptime),
		Version:   "1.0.0",
		GoVersion: runtime.Version(),
		Provider:  string(s.config.AppConfig.Provider),
		Model:     s.config.AppConfig.Model,
	}

	_ = json.NewEncoder(w).Encode(resp)
}

// handleReady 就绪检查端点
// GET /ready — 返回服务是否准备好接受请求
func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	// 检查 Agent 是否可用
	if s.config.Agent == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status": "not_ready",
			"reason": "agent not initialized",
		})
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]string{
		"status": "ready",
	})
}
