package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	mcpclient "github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"

	"github.com/anthropics/arsuf-code/internal/tools"
)

// ServerType MCP 服务器传输类型
type ServerType string

const (
	ServerTypeStdio ServerType = "stdio"
	ServerTypeSSE   ServerType = "sse"
)

// ServerConfig MCP 服务器配置
type ServerConfig struct {
	Type    ServerType        `json:"type"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     []string          `json:"env,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// Config MCP 管理器配置
type Config struct {
	Servers map[string]ServerConfig `json:"mcpServers"`
}

// Manager MCP 管理器 — 管理多个 MCP Server 连接和工具注册
type Manager struct {
	mu      sync.RWMutex
	servers map[string]*serverConn
	tools   map[string]*mcpTool
	verbose bool
}

type serverConn struct {
	name   string
	config ServerConfig
	client mcpclient.MCPClient
}

// NewManager 创建 MCP 管理器
func NewManager(verbose bool) *Manager {
	return &Manager{
		servers: make(map[string]*serverConn),
		tools:   make(map[string]*mcpTool),
		verbose: verbose,
	}
}

// LoadConfig 从配置文件加载 MCP 服务器配置
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Config{Servers: make(map[string]ServerConfig)}, nil
		}
		return nil, fmt.Errorf("读取 MCP 配置失败: %w", err)
	}

	// 支持两种格式：{"mcpServers": {...}} 或直接 {...}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		var servers map[string]ServerConfig
		if err2 := json.Unmarshal(data, &servers); err2 != nil {
			return nil, fmt.Errorf("解析 MCP 配置失败: %w", err)
		}
		cfg.Servers = servers
	}
	if cfg.Servers == nil {
		cfg.Servers = make(map[string]ServerConfig)
	}
	return &cfg, nil
}

// LoadDefaultConfig 加载默认配置路径
// 优先级: 项目级 .arsuf/mcp.json > 用户级 ~/.arsuf/mcp.json
func LoadDefaultConfig() *Config {
	merged := &Config{Servers: make(map[string]ServerConfig)}

	// 1. 用户级配置
	if home, err := os.UserHomeDir(); err == nil {
		userCfg, err := LoadConfig(home + "/.arsuf/mcp.json")
		if err == nil {
			for k, v := range userCfg.Servers {
				merged.Servers[k] = v
			}
		}
	}

	// 2. 项目级配置（覆盖用户级）
	if cwd, err := os.Getwd(); err == nil {
		projectCfg, err := LoadConfig(cwd + "/.arsuf/mcp.json")
		if err == nil {
			for k, v := range projectCfg.Servers {
				merged.Servers[k] = v
			}
		}
	}

	return merged
}

// ConnectAll 连接所有配置的 MCP 服务器
func (m *Manager) ConnectAll(ctx context.Context, cfg *Config) error {
	if cfg == nil || len(cfg.Servers) == 0 {
		return nil
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []string

	for name, serverCfg := range cfg.Servers {
		wg.Add(1)
		go func(name string, serverCfg ServerConfig) {
			defer wg.Done()
			if m.verbose {
				log.Printf("[MCP] 连接服务器: %s (type=%s)", name, serverCfg.Type)
			}
			if err := m.connectServer(ctx, name, serverCfg); err != nil {
				mu.Lock()
				errs = append(errs, fmt.Sprintf("%s: %v", name, err))
				mu.Unlock()
				fmt.Fprintf(os.Stderr, "⚠️  MCP 服务器 %s 连接失败: %v\n", name, err)
			}
		}(name, serverCfg)
	}

	wg.Wait()

	if len(errs) > 0 {
		return fmt.Errorf("部分 MCP 服务器连接失败: %s", strings.Join(errs, "; "))
	}
	return nil
}

func (m *Manager) connectServer(ctx context.Context, name string, cfg ServerConfig) error {
	var mcpClient *mcpclient.Client
	var err error

	timeoutCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	switch cfg.Type {
	case ServerTypeSSE:
		if cfg.URL == "" {
			return fmt.Errorf("SSE 模式需要指定 URL")
		}
		mcpClient, err = mcpclient.NewSSEMCPClient(cfg.URL)
		if err != nil {
			return fmt.Errorf("创建 SSE 客户端失败: %w", err)
		}
		if startErr := mcpClient.Start(timeoutCtx); startErr != nil {
			_ = mcpClient.Close()
			return fmt.Errorf("启动 SSE 客户端失败: %w", startErr)
		}
	default: // stdio
		if cfg.Command == "" {
			return fmt.Errorf("stdio 模式需要指定 command")
		}
		mcpClient, err = mcpclient.NewStdioMCPClient(cfg.Command, cfg.Env, cfg.Args...)
		if err != nil {
			return fmt.Errorf("创建 stdio 客户端失败: %w", err)
		}
	}

	// 初始化 MCP 连接
	initReq := mcp.InitializeRequest{}
	initReq.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initReq.Params.ClientInfo = mcp.Implementation{
		Name:    "Arsuf Code",
		Version: "1.0.0",
	}

	_, err = mcpClient.Initialize(timeoutCtx, initReq)
	if err != nil {
		_ = mcpClient.Close()
		return fmt.Errorf("MCP 初始化失败: %w", err)
	}

	// 获取工具列表
	toolsResult, err := mcpClient.ListTools(timeoutCtx, mcp.ListToolsRequest{})
	if err != nil {
		_ = mcpClient.Close()
		return fmt.Errorf("获取工具列表失败: %w", err)
	}

	conn := &serverConn{name: name, config: cfg, client: mcpClient}

	m.mu.Lock()
	m.servers[name] = conn
	for _, tool := range toolsResult.Tools {
		toolName := fmt.Sprintf("%s_%s", name, tool.Name)
		m.tools[toolName] = &mcpTool{
			serverName: name,
			mcpTool:    tool,
			client:     mcpClient,
		}
	}
	m.mu.Unlock()

	fmt.Fprintf(os.Stderr, "🔌 MCP 服务器 %s 已连接 (%d 个工具)\n", name, len(toolsResult.Tools))
	return nil
}

// RegisterTools 将 MCP 工具注册到 Arsuf 的工具注册表
func (m *Manager) RegisterTools(registry *tools.Registry) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for name, tool := range m.tools {
		registry.Register(&mcpToolAdapter{name: name, tool: tool})
	}
}

// Close 关闭所有 MCP 连接
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for name, conn := range m.servers {
		if err := conn.client.Close(); err != nil {
			log.Printf("[MCP] 关闭服务器 %s 失败: %v", name, err)
		}
	}
	m.servers = make(map[string]*serverConn)
	m.tools = make(map[string]*mcpTool)
}

// GetToolCount 获取已注册的 MCP 工具数量
func (m *Manager) GetToolCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.tools)
}

// GetServerCount 获取已连接的 MCP 服务器数量
func (m *Manager) GetServerCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.servers)
}

// ============================================================================
// MCP 工具内部表示
// ============================================================================

type mcpTool struct {
	serverName string
	mcpTool    mcp.Tool
	client     mcpclient.MCPClient
}

// ============================================================================
// MCP 工具适配器 — 实现 tools.Tool 接口
// ============================================================================

type mcpToolAdapter struct {
	name string
	tool *mcpTool
}

func (a *mcpToolAdapter) Name() string {
	return a.name
}

func (a *mcpToolAdapter) Description() string {
	return a.tool.mcpTool.Description
}

func (a *mcpToolAdapter) InputSchema() map[string]interface{} {
	schema := map[string]interface{}{"type": "object"}
	if a.tool.mcpTool.InputSchema.Properties != nil {
		schema["properties"] = a.tool.mcpTool.InputSchema.Properties
	}
	if len(a.tool.mcpTool.InputSchema.Required) > 0 {
		schema["required"] = a.tool.mcpTool.InputSchema.Required
	}
	return schema
}

func (a *mcpToolAdapter) Call(ctx context.Context, input json.RawMessage) (*tools.Result, error) {
	var args map[string]interface{}
	if err := json.Unmarshal(input, &args); err != nil {
		return &tools.Result{
			Output:  fmt.Sprintf("解析 MCP 工具参数失败: %v", err),
			IsError: true,
		}, nil
	}

	callReq := mcp.CallToolRequest{}
	callReq.Params.Name = a.tool.mcpTool.Name
	callReq.Params.Arguments = args

	result, err := a.tool.client.CallTool(ctx, callReq)
	if err != nil {
		return &tools.Result{
			Output:  fmt.Sprintf("MCP 工具调用失败: %v", err),
			IsError: true,
		}, nil
	}

	var output strings.Builder
	for _, content := range result.Content {
		if tc, ok := content.(mcp.TextContent); ok {
			if output.Len() > 0 {
				output.WriteString("\n")
			}
			output.WriteString(tc.Text)
		} else {
			data, _ := json.Marshal(content)
			if output.Len() > 0 {
				output.WriteString("\n")
			}
			output.WriteString(string(data))
		}
	}

	isError := result.IsError
	return &tools.Result{Output: output.String(), IsError: isError}, nil
}

func (a *mcpToolAdapter) IsReadOnly(_ json.RawMessage) bool {
	return false
}

func (a *mcpToolAdapter) IsConcurrencySafe(_ json.RawMessage) bool {
	return false
}

func (a *mcpToolAdapter) NeedsPermission(_ json.RawMessage) bool {
	return true
}

func (a *mcpToolAdapter) UserFacingName(_ json.RawMessage) string {
	return fmt.Sprintf("MCP: %s", a.name)
}
