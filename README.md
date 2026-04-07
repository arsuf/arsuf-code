# 🤖 Arsuf Code

**Arsuf Code** 是一个基于 LLM 的 AI 编程助手（Go 实现），灵感来源于 Claude Code（TypeScript 版）。

支持 **Anthropic Claude**、**OpenAI**、**Gemini**、**DeepSeek** 等多种 LLM Provider，提供 **交互式 REPL**、**Web UI** 和 **非交互式** 三种使用模式。

## ✨ 核心特性

- **多 Provider 支持** — Anthropic Claude / OpenAI / Gemini / DeepSeek，自动检测或手动切换
- **Web UI** — 内置现代化 Web 界面，支持 Markdown 渲染、Mermaid 流程图、代码高亮、文件浏览
- **10+ 内置工具** — Bash、Read、Write、Edit、Grep、Glob、ListDir、WebSearch、WebFetch、SubAgent
- **MCP 协议支持** — 连接外部 MCP Server，动态扩展工具能力（stdio / SSE 传输）
- **流式输出** — SSE / WebSocket 流式响应，实时显示 AI 回复
- **上下文压缩** — 三层渐进式压缩（Microcompact → Budget → LLM 摘要），自动管理长对话
- **会话持久化** — SQLite 存储（自动回退 JSON 文件），支持跨会话继续工作
- **沙箱隔离** — 双层沙箱：文件路径沙箱 + OS 级沙箱（macOS sandbox-exec / Linux bubblewrap）
- **权限管理** — 工具执行前的权限确认，支持白名单/黑名单/跳过模式
- **Hook 系统** — PreToolUse / PostToolUse / Stop 生命周期钩子，支持自定义脚本拦截
- **Feature Flag** — 运行时功能开关，支持环境变量 / 配置文件 / 代码默认值三级覆盖
- **错误恢复** — API 调用错误自动恢复状态机，指数退避重试
- **结构化日志** — JSON 格式日志，支持组件级别过滤
- **费用追踪** — 实时 token 统计与费用估算
- **Docker 部署** — 多阶段构建，开箱即用

## 📁 项目结构

```
arsuf-code/
├── cmd/
│   └── main.go                    # CLI 入口（cobra）
├── internal/
│   ├── agent/
│   │   ├── agent.go               # Agent 核心循环（消息编排、工具调度）
│   │   ├── deps.go                # Agent 依赖注入
│   │   └── recovery.go            # API 错误恢复状态机
│   ├── api/
│   │   ├── types.go               # 统一消息类型（Provider 无关）
│   │   ├── client.go              # 统一 API 客户端（工厂模式）
│   │   ├── provider_anthropic.go  # Anthropic SSE 实现
│   │   └── provider_openai.go     # OpenAI 兼容 SSE 实现
│   ├── config/
│   │   └── config.go              # 配置加载（环境变量 + 多 Provider 自动检测）
│   ├── context/
│   │   └── compact.go             # 三层上下文压缩管理器
│   ├── db/
│   │   └── db.go                  # SQLite 数据库管理
│   ├── feature/
│   │   └── feature.go             # Feature Flag 系统
│   ├── hooks/
│   │   └── hooks.go               # Hook 生命周期系统
│   ├── logger/
│   │   └── logger.go              # 结构化 JSON 日志
│   ├── mcp/
│   │   └── mcp.go                 # MCP 协议客户端（stdio / SSE）
│   ├── permission/
│   │   └── permission.go          # 权限管理器
│   ├── prompt/
│   │   └── context.go             # 系统提示词与上下文构建
│   ├── sandbox/
│   │   ├── sandbox.go             # Bash 命令白名单/黑名单
│   │   └── os_sandbox.go          # OS 级沙箱（macOS Seatbelt / Linux bwrap）
│   ├── server/
│   │   ├── server.go              # Web 服务器（HTTP + WebSocket）
│   │   ├── handler.go             # WebSocket 消息处理
│   │   ├── middleware.go          # CORS / BasicAuth / 频率限制中间件
│   │   ├── files.go               # 沙箱文件浏览 API
│   │   └── static/index.html      # 前端 SPA（嵌入式）
│   ├── session/
│   │   ├── interface.go           # 会话管理器接口
│   │   ├── session.go             # JSON 文件会话存储
│   │   └── session_db.go          # SQLite 会话存储
│   ├── tools/
│   │   ├── tools.go               # 工具接口 & 注册表
│   │   ├── bash.go                # Bash 命令执行
│   │   ├── read.go                # 文件读取 + 沙箱路径校验
│   │   ├── write.go               # 文件写入
│   │   ├── edit.go                # 文件编辑（搜索替换）
│   │   ├── search.go              # Grep + Glob 搜索
│   │   ├── listdir.go             # 目录列表（树形/平铺）
│   │   ├── websearch.go           # 网页搜索
│   │   ├── webfetch.go            # 网页抓取
│   │   └── agent_tool.go          # 子 Agent 工具
│   └── ui/
│       ├── repl.go                # 交互式 REPL 界面
│       ├── markdown.go            # Markdown 终端渲染
│       ├── cost.go                # 费用追踪器
│       └── spinner.go             # 加载动画
├── Dockerfile                     # 多阶段 Docker 构建
├── go.mod
└── ROADMAP.md
```

## 🚀 快速开始

### 前置要求

- Go 1.25+
- API Key（Anthropic / OpenAI / Gemini / DeepSeek 任一）

### 构建

```bash
go build -o arsuf ./cmd/main.go
```

### 配置 API Key

```bash
# Anthropic Claude（默认）
export ANTHROPIC_API_KEY="sk-ant-xxx"

# OpenAI
export OPENAI_API_KEY="sk-xxx"

# Google Gemini
export GEMINI_API_KEY="xxx"

# DeepSeek
export DEEPSEEK_API_KEY="sk-xxx"

# 或使用通用变量（适用于任意 OpenAI 兼容 API）
export LLM_PROVIDER="openai"
export LLM_API_KEY="sk-xxx"
export LLM_BASE_URL="https://api.deepseek.com"
export LLM_MODEL="deepseek-chat"
```

### 运行

```bash
# 交互式 REPL 模式
./arsuf

# Web UI 模式（推荐 🌐）
./arsuf --web
./arsuf --web --web-port 8080

# 非交互模式（单次查询）
./arsuf -p "用 Go 写一个 HTTP 服务器"

# 指定模型
./arsuf -m claude-opus-4-20250514

# 使用 Gemini
./arsuf --provider gemini -m gemini-2.5-pro

# 恢复上次会话
./arsuf --resume latest

# 跳过权限检查（沙箱环境）
./arsuf --dangerously-skip-permissions

# 指定沙箱工作目录
./arsuf --sandbox-dir /path/to/workspace
```

### Docker 部署

```bash
# 构建镜像
docker build -t arsuf-code .

# 运行（Web UI 模式）
docker run -p 3456:3456 \
  -e ANTHROPIC_API_KEY=sk-ant-xxx \
  arsuf-code --web

# 带 Basic Auth 认证
docker run -p 3456:3456 \
  -e ANTHROPIC_API_KEY=sk-ant-xxx \
  -e ARSUF_AUTH_USER=admin \
  -e ARSUF_AUTH_PASS=secret \
  arsuf-code --web
```

## ⚙️ CLI 参数

| 参数 | 缩写 | 说明 | 默认值 |
|------|------|------|--------|
| `--prompt` | `-p` | 非交互模式：直接发送提示词 | — |
| `--model` | `-m` | 指定模型 | 自动检测 |
| `--provider` | — | API 提供商：`anthropic`, `openai`, `gemini`, `deepseek` | 自动检测 |
| `--base-url` | — | 自定义 API Base URL | — |
| `--max-turns` | — | 最大对话轮次（0=无限制） | `0` |
| `--verbose` | `-v` | 详细输出模式 | `false` |
| `--web` | — | 启动 Web UI 模式 | `false` |
| `--web-port` | — | Web UI 监听端口 | `3456` |
| `--sandbox-dir` | — | 沙箱工作目录 | `/tmp/arsuf/session-<随机ID>` |
| `--no-sandbox` | — | 禁用 OS 级沙箱隔离 | `false` |
| `--allowed-tools` | — | 允许的工具白名单 | 全部 |
| `--deny-tools` | — | 禁止的工具黑名单 | 无 |
| `--dangerously-skip-permissions` | — | 跳过所有权限检查 | `false` |
| `--output-format` | `-o` | 输出格式：`text`, `json`, `stream-json` | `text` |
| `--resume` | — | 恢复会话（ID 或 `latest`） | — |
| `--max-context-tokens` | — | 上下文 token 上限 | `100000` |
| `--auth-user` | — | Web UI Basic Auth 用户名 | — |
| `--auth-pass` | — | Web UI Basic Auth 密码 | — |
| `--rate-limit` | — | Web UI 每分钟最大请求数（0=不限制） | `0` |

## 🌐 Web UI

Web UI 模式提供现代化的浏览器界面：

```bash
./arsuf --web --web-port 3456
```

**功能亮点：**
- 💬 实时对话（WebSocket 流式传输）
- 📝 Markdown 渲染（表格、代码高亮、Mermaid 流程图）
- 📂 沙箱文件浏览器（查看、下载 AI 生成的文件）
- 🔄 模型热切换（Anthropic / OpenAI / Gemini / DeepSeek）
- 📋 会话历史管理
- 🔒 Basic Auth 认证 + 频率限制
- ❤️ 健康检查端点（`/health`、`/ready`）

**API 端点：**

| 端点 | 方法 | 说明 |
|------|------|------|
| `/ws` | WebSocket | 对话通信 |
| `/api/config` | GET | 获取当前配置 |
| `/api/files` | GET | 沙箱文件列表 |
| `/api/files/read` | GET | 读取文件内容 |
| `/api/files/download` | GET | 下载文件 |
| `/api/sessions` | GET | 会话列表 |
| `/api/sessions/detail` | GET | 会话详情 |
| `/api/models` | GET | 可用模型列表 |
| `/api/models/switch` | POST | 切换模型 |
| `/health` | GET | 健康检查 |
| `/ready` | GET | 就绪检查 |

## 💬 REPL 命令

在交互模式下，支持以下斜杠命令：

| 命令 | 说明 |
|------|------|
| `/help` | 显示帮助信息 |
| `/clear` | 清除对话历史，开始新会话 |
| `/model [name]` | 查看或切换模型 |
| `/provider [name]` | 查看或切换 API 提供商 |
| `/compact` | 强制压缩上下文 |
| `/save` | 手动保存当前会话 |
| `/sessions` | 列出所有保存的会话 |
| `/resume [ID]` | 恢复会话（默认恢复最近） |
| `/cost` | 显示 token 使用量和费用 |
| `/verbose` | 切换详细输出模式 |
| `/quit` | 退出程序 |

## 🔧 内置工具

| 工具 | 说明 | 只读 | 需权限 |
|------|------|------|--------|
| **Bash** | 执行 shell 命令（支持 OS 沙箱隔离） | ❌ | ✅ |
| **Read** | 读取文件内容（带行号，支持 offset/limit） | ✅ | ❌ |
| **Write** | 写入文件（自动创建目录） | ❌ | ✅ |
| **Edit** | 搜索替换编辑文件 | ❌ | ✅ |
| **Grep** | 文本/正则搜索（优先 ripgrep，回退 grep） | ✅ | ❌ |
| **Glob** | 按文件名模式搜索文件 | ✅ | ❌ |
| **ListDir** | 目录列表（支持树形/平铺模式） | ✅ | ❌ |
| **WebSearch** | 网页搜索（Feature Flag 控制） | ✅ | ❌ |
| **WebFetch** | 网页抓取与内容提取 | ✅ | ❌ |
| **SubAgent** | 启动子 Agent 执行独立任务 | ❌ | ✅ |

## 🔌 MCP 协议支持

支持连接外部 [MCP (Model Context Protocol)](https://modelcontextprotocol.io/) 服务器，动态扩展工具能力。

### 配置

在 `~/.arsuf/mcp.json` 或项目目录 `.arsuf/mcp.json` 中配置：

```json
{
  "mcpServers": {
    "my-server": {
      "type": "stdio",
      "command": "node",
      "args": ["path/to/mcp-server.js"]
    },
    "remote-server": {
      "type": "sse",
      "url": "http://localhost:8080/sse"
    }
  }
}
```

项目级配置会覆盖用户级配置。

## 🪝 Hook 系统

支持在工具执行前后运行自定义脚本，实现审计、拦截等功能。

### 配置

在 `~/.arsuf/hooks.json` 或项目目录 `.arsuf/hooks.json` 中配置：

```json
{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Write|Edit",
        "hooks": [
          {
            "type": "command",
            "command": "python3 check_write.py",
            "timeout": 10
          }
        ]
      }
    ],
    "PostToolUse": [],
    "Stop": []
  }
}
```

钩子命令通过 stdin 接收 JSON 输入，返回 exit code 2 可阻止操作。

## 🎛️ Feature Flag

运行时功能开关，支持三级覆盖：环境变量 > 配置文件 > 默认值。

| Flag | 默认 | 说明 |
|------|------|------|
| `auto_compact` | ✅ | 自动上下文压缩 |
| `hook_system` | ✅ | Hook 生命周期系统 |
| `os_sandbox` | ❌ | OS 级沙箱隔离 |
| `command_sandbox` | ✅ | 命令白名单/黑名单 |
| `sub_agent` | ✅ | 子 Agent 工具 |
| `web_search` | ✅ | 网页搜索工具 |
| `web_fetch` | ✅ | 网页抓取工具 |
| `markdown_render` | ✅ | Markdown 终端渲染 |
| `cost_tracking` | ✅ | 费用统计 |
| `session_persist` | ✅ | 会话持久化 |
| `error_recovery` | ✅ | API 错误恢复 |
| `streaming_tool_exec` | ❌ | 流式工具执行（实验性） |
| `verbose_logging` | ❌ | 详细调试日志 |

通过环境变量覆盖：`ARSUF_FEATURE_WEB_SEARCH=false`

通过配置文件覆盖：`~/.arsuf/features.json`

## 🛡️ 安全机制

### 双层沙箱

1. **文件路径沙箱** — 所有文件工具的路径操作限制在沙箱目录内
2. **OS 级沙箱** — macOS sandbox-exec (Seatbelt) / Linux bubblewrap (bwrap)

### 命令安全

- 危险命令检测（`rm -rf /`、`sudo`、`chmod` 等）自动拦截
- 命令白名单/黑名单机制

### Web UI 安全

- Basic Auth 认证（`--auth-user` / `--auth-pass`）
- 频率限制（`--rate-limit`）
- CORS 中间件
- 仅监听 `127.0.0.1`（本地访问）

## 🧠 上下文压缩

当对话 token 超过阈值时，自动执行三层渐进式压缩：

1. **Microcompact** — 压缩旧消息中过长的 tool_result（保留最近 4 条消息不动）
2. **Tool Result Budget** — 对超长工具输出保留头尾、截断中间
3. **LLM 摘要** — 调用 LLM 生成对话摘要，替换历史消息

## 🧪 测试

```bash
# 运行全部测试
go test ./... -v

# 运行特定模块测试
go test ./internal/tools/ -v
go test ./internal/agent/ -v
go test ./internal/api/ -v
go test ./internal/config/ -v
go test ./internal/context/ -v
go test ./internal/session/ -v
go test ./internal/sandbox/ -v
go test ./internal/feature/ -v
go test ./internal/permission/ -v

# 查看覆盖率
go test ./... -cover
```

测试覆盖 **9 个模块**：agent、api、config、context、feature、permission、sandbox、session、tools。

## 🗺️ 开发路线

详见 [ROADMAP.md](./ROADMAP.md)。

## 📄 License

MIT
