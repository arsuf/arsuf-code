# Arsuf Code 项目规划与进展

> 用 Go 重写 Claude Code（TypeScript 版，~512K 行）的核心功能，打造一个轻量、高性能、可扩展的 AI 编程助手 — **Arsuf Code**。

---

## 一、项目背景

### 1.1 原版 Claude Code 架构分析

通过对 [Claude Code TS 源码](https://github.com/anthropics/claude-code) 的深度分析，提炼出核心架构：

| 模块 | TS 源码位置 | 核心职责 |
|------|------------|---------|
| **Agent Loop** | `query.ts` (~1730行) | `while(true)` 循环：API 调用 → 工具执行 → 终止/继续判断 |
| **Tool System** | `Tool.ts` + `tools/` | 20+ 工具，含输入验证、权限标记、并发安全标记 |
| **API Client** | `services/api/claude.ts` | 流式 SSE 调用 + 错误恢复（7种 continue 路径） |
| **Permission** | `utils/permissions.ts` | allow/deny/ask 三级权限 + 沙箱集成 |
| **Context Compact** | `services/compact/` | 5 层渐进式上下文压缩 |
| **Sandbox** | `utils/sandbox/` | OS 级进程隔离（macOS sandbox-exec / Linux bubblewrap） |
| **UI** | `components/` + Ink TUI | React-like 终端 UI + Markdown 渲染 |
| **MCP** | `services/mcp/` | Model Context Protocol 动态工具注册 |
| **Hook System** | `utils/hooks/` | PreToolUse / PostToolUse / Stop 等生命周期钩子 |
| **Session** | `assistant/sessionHistory.ts` | 会话持久化 + `--resume` 恢复 |

### 1.2 教学项目对比

参考 [learn-claude-code](https://github.com/arsuf/learn-claude-code)（Python 教学项目，~4.6K 行），验证了核心设计模式：

- ✅ **"The Model IS the Agent"** — 模型就是 Agent，代码只是 Harness
- ✅ Agent Loop 本质：`while(true) + stop_reason + tool_use`
- ✅ 工具分发：字典/注册表模式
- ✅ 子 Agent 隔离
- ✅ 上下文压缩概念（micro/auto/manual 三层）

教学项目用 1% 代码量精准提炼了核心模式，但缺少流式处理、错误恢复、并发执行、权限系统等生产级机制。

### 1.3 沙箱系统分析

Claude Code 的沙箱是**五层纵深防御系统**：

1. **模型提示词引导** — 系统提示词告知沙箱规则
2. **应用层决策** — `shouldUseSandbox()` 判断 + 排除命令检测
3. **OS 级进程隔离** — macOS `sandbox-exec` / Linux `bubblewrap`
4. **反逃逸硬编码** — settings 只读 + 裸仓库 scrub + O_NOFOLLOW
5. **违规监控与审批** — ViolationStore + 用户交互审批

---

## 二、总体规划

### 设计原则

1. **最小可用优先** — 先跑通核心循环，再逐步增强
2. **Provider 无关** — 统一接口，支持多种 LLM API
3. **Go 惯用法** — 接口驱动、组合优于继承、并发安全
4. **渐进式复杂度** — 每个阶段独立可用，不依赖后续阶段

### 阶段划分

```
Phase 1: 最小可用版本 (MVP)          ✅ 已完成
Phase 2: 多 Provider 支持            ✅ 已完成
Phase 3: 上下文管理 & 会话持久化      ✅ 已完成
Phase 4: 高级工具 & 子 Agent          ✅ 已完成 (P0/P1)
Phase 5: TUI 增强 & 用户体验          ✅ 已完成
Phase 6: 生产级特性                   ✅ 已完成
```

---

## 三、各阶段详细规划与进展

### Phase 1: 最小可用版本 (MVP) ✅ 已完成

**目标**：跑通 Agent Loop，支持基础工具，可交互使用。

#### 已完成的模块

| 模块 | 文件 | 行数 | 对应 TS 模块 | 状态 |
|------|------|------|-------------|------|
| CLI 入口 | `cmd/main.go` | 136 | `entrypoints/init.ts` + `cli.tsx` | ✅ |
| Agent Loop | `internal/agent/agent.go` | 366 | `query.ts` | ✅ |
| API 类型 | `internal/api/types.go` | 102 | API 类型定义 | ✅ |
| API 客户端 | `internal/api/client.go` | 67 | Provider 接口 + 工厂 | ✅ |
| Anthropic Provider | `internal/api/provider_anthropic.go` | 255 | `services/api/claude.ts` | ✅ |
| OpenAI Provider | `internal/api/provider_openai.go` | 405 | — (新增) | ✅ |
| 配置 | `internal/config/config.go` | 105 | 设置系统 | ✅ |
| 权限管理 | `internal/permission/permission.go` | 132 | `utils/permissions.ts` | ✅ |
| 工具接口 | `internal/tools/tools.go` | 151 | `Tool.ts` + `tools.ts` | ✅ |
| Bash 工具 | `internal/tools/bash.go` | 142 | `tools/BashTool/` | ✅ |
| Read 工具 | `internal/tools/read.go` | 125 | `tools/FileReadTool/` | ✅ |
| Write 工具 | `internal/tools/write.go` | 74 | `tools/FileWriteTool/` | ✅ |
| Edit 工具 | `internal/tools/edit.go` | 99 | `tools/FileEditTool/` | ✅ |
| Grep+Glob 工具 | `internal/tools/search.go` | 241 | `tools/GrepTool/` + `tools/GlobTool/` | ✅ |
| REPL UI | `internal/ui/repl.go` | 208 | `main.tsx` REPL 模式 | ✅ |

**总计：15 个 Go 文件，2,608 行代码，编译后单二进制 ~9MB**

#### 核心架构

```
cmd/main.go (CLI 入口, cobra)
    │
    ├── config.Load() → 自动检测 Provider + 加载环境变量
    │
    ├── api.NewClient() → Provider 工厂
    │   ├── AnthropicProvider (POST /v1/messages, SSE)
    │   └── OpenAIProvider    (POST /v1/chat/completions, SSE)
    │
    ├── tools.NewRegistry() → 6 个基础工具
    │   ├── Bash  — shell 命令执行
    │   ├── Read  — 文件读取（带行号）
    │   ├── Write — 文件写入
    │   ├── Edit  — 搜索替换编辑
    │   ├── Grep  — ripgrep 文本搜索
    │   └── Glob  — find 文件搜索
    │
    ├── permission.NewManager() → allow/deny/ask 三级权限
    │
    └── agent.New() → Agent Loop
        └── while(true):
            1. 构建请求 (system prompt + messages + tools)
            2. 流式调用 API (SSE)
            3. 收集响应 (text + tool_use)
            4. 终止判断 (end_turn / tool_use / max_turns)
            5. 权限检查 → 执行工具 → 追加结果
            6. continue → 下一轮
```

### Phase 2: 多 Provider 支持 ✅ 已完成

**目标**：支持 Anthropic 和 OpenAI 兼容 API，一套代码适配多种 LLM。

#### 架构设计

```
Provider 接口 (api.Provider)
    │
    ├── AnthropicProvider
    │   ├── POST /v1/messages
    │   ├── SSE: content_block_delta
    │   └── Header: X-API-Key + anthropic-version
    │
    └── OpenAIProvider
        ├── POST /v1/chat/completions
        ├── SSE: choices[0].delta
        ├── Header: Authorization: Bearer
        └── 消息格式自动转换:
            ├── system prompt → role: "system" 消息
            ├── tool_use block → tool_calls 数组
            ├── tool_result block → role: "tool" 消息
            └── stop_reason 映射 (end_turn↔stop, tool_use↔tool_calls)
```

#### 支持的 Provider

| Provider | 环境变量 | 默认模型 | Base URL |
|----------|---------|---------|----------|
| Anthropic | `ANTHROPIC_API_KEY` | `claude-sonnet-4-20250514` | `https://api.anthropic.com` |
| OpenAI | `OPENAI_API_KEY` | `gpt-4o` | `https://api.openai.com` |
| DeepSeek | `OPENAI_API_KEY` + `--base-url` | `deepseek-chat` | `https://api.deepseek.com` |
| 通义千问 | `OPENAI_API_KEY` + `--base-url` | `qwen-plus` | `https://dashscope.aliyuncs.com/compatible-mode` |
| Ollama | `--provider openai` + `--base-url` | 自定义 | `http://localhost:11434` |

#### 自动检测逻辑

优先级：`--provider` CLI > `LLM_PROVIDER` 环境变量 > API Key 自动检测

| 条件 | 检测结果 |
|------|---------|
| 仅 `OPENAI_API_KEY` | → openai |
| 仅 `ANTHROPIC_API_KEY` | → anthropic |
| 两者都有 | → anthropic（默认） |
| `LLM_PROVIDER=openai` | → openai（显式） |

#### 使用方式

```bash
# Anthropic（默认）
export ANTHROPIC_API_KEY="sk-ant-..."
./arsuf -p "你好"

# OpenAI
export OPENAI_API_KEY="sk-..."
./arsuf -p "你好"

# DeepSeek
./arsuf --provider openai --base-url https://api.deepseek.com -m deepseek-chat -p "你好"

# 通用环境变量
export LLM_PROVIDER=openai
export LLM_API_KEY="your-key"
export LLM_BASE_URL="https://your-api.com"
export LLM_MODEL="your-model"
./arsuf -p "你好"
```

---

### Phase 3: 上下文管理 & 会话持久化 ✅ 已完成

**目标**：解决长对话 token 超限问题，支持会话恢复。

#### 已完成的模块

| 模块 | 文件 | 行数 | 对应 TS 模块 | 状态 |
|------|------|------|-------------|------|
| 上下文压缩管理器 | `internal/context/compact.go` | 460 | `services/compact/` | ✅ |
| 会话持久化 | `internal/session/session.go` | 287 | `assistant/sessionHistory.ts` | ✅ |

#### 上下文压缩 — 三层渐进式压缩

```
CompactManager.CompactIfNeeded()
    │
    ├── 第1层: Microcompact
    │   └── 旧 tool_result 摘要化（保留最近 N 条不动）
    │
    ├── 第2层: Tool Result Budget
    │   └── 限制单条工具结果大小（默认 30K 字符）
    │
    └── 第3层: Auto Compact（前两层不够时触发）
        └── 调用 LLM 生成对话摘要 → 替换历史消息
```

**触发机制**：
- 基于 API 返回的 `usage.input_tokens` 实时追踪
- 超过 `--max-context-tokens`（默认 100K）自动触发
- 也可通过 `/compact` 命令手动触发

#### 会话持久化

```
~/.arsuf/sessions/
├── 20260403-230500.json    # 会话文件（按时间戳命名）
├── 20260403-221000.json
└── ...
```

**功能**：
- 每次对话轮次结束自动保存
- `--resume latest` 恢复最近会话
- `--resume <ID>` 恢复指定会话
- REPL 命令：`/save`、`/sessions`、`/resume`
- 退出时自动保存

#### 新增 CLI 参数

| 参数 | 说明 |
|------|------|
| `--resume <ID\|latest>` | 恢复会话 |
| `--max-context-tokens <N>` | 上下文 token 上限（默认 100000） |

#### 新增 REPL 命令

| 命令 | 说明 |
|------|------|
| `/compact` | 强制压缩上下文 |
| `/save` | 手动保存当前会话 |
| `/sessions` | 列出所有保存的会话 |
| `/resume [ID]` | 恢复会话（默认恢复最近） |

#### 待后续优化（P2）

| 功能 | 说明 |
|------|------|
| Snip Compact | 裁剪最早消息（保留 protected tail） |
| CLAUDE.md 加载 | 项目级/用户级/目录级配置合并 |
| 精确 token 计数 | 使用 tiktoken 替代字符估算 |

### Phase 4: 高级工具 & 子 Agent 🔧 进行中

**目标**：扩展工具集，支持子 Agent 并行探索。

| 功能 | 对应 TS 模块 | 优先级 | 说明 | 状态 |
|------|-------------|--------|------|------|
| ListDir 工具 | `tools/ListFilesTool/` | P0 | 目录列表（递归/树形/智能过滤） | ✅ |
| WebSearch 工具 | — (新增) | P0 | DuckDuckGo 网页搜索 | ✅ |
| WebFetch 工具 | `tools/WebFetchTool/` | P0 | 网页内容抓取（HTML tokenizer + 编码转换） | ✅ |
| 并发工具执行 | `toolOrchestration.ts` | P1 | 并发安全工具并行执行（sync.WaitGroup） | ✅ |
| 工具调用 UI 增强 | — | P1 | 工具输入参数 + 执行结果摘要打印 | ✅ |
| AgentTool (子 Agent) | `tools/AgentTool/` | P1 | 独立消息历史的子 Agent（接口注入解耦） | ✅ |
| MCP 协议支持 | `services/mcp/` | P2 | 动态工具注册 | 🔲 |
| NotebookEdit 工具 | `tools/NotebookEditTool/` | P3 | Jupyter Notebook 编辑 | 🔲 |

#### 已完成的模块

| 模块 | 文件 | 行数 | 说明 |
|------|------|------|------|
| ListDir 工具 | `internal/tools/listdir.go` | ~250 | 目录列表，支持递归/树形/智能过滤忽略目录 |
| WebSearch 工具 | `internal/tools/websearch.go` | ~240 | DuckDuckGo HTML 搜索，预编译正则，按位置对齐解析 |
| WebFetch 工具 | `internal/tools/webfetch.go` | ~580 | HTML tokenizer 提取正文，GBK/GB2312 编码转换 |
| 并发工具执行 | `internal/tools/tools.go` | 重构 | 并发安全工具 goroutine 并行，非安全工具串行 |
| 工具调用 UI | `internal/ui/repl.go` | 重构 | onToolResult 回调，输入参数/输出结果摘要 |
| AgentTool | `internal/tools/agent_tool.go` | ~140 | 子 Agent 工具，SubAgentRunner 接口注入解耦 |
| SubAgentRunner | `internal/agent/agent.go` | +50 | 子 Agent 运行器实现，独立消息历史 |

### Phase 5: TUI 增强 & 用户体验 ✅ 已完成

**目标**：提升终端交互体验。

| 功能 | 技术方案 | 优先级 | 说明 | 状态 |
|------|---------|--------|------|------|
| Markdown 渲染 | `glamour` 库 | P0 | 代码高亮、表格、列表 | ✅ |
| 进度指示器 | 自定义 Spinner | P1 | 工具执行进度、思考中动画 | ✅ |
| 语法高亮 | `chroma`（glamour 内置） | P1 | 代码块语法高亮 | ✅ |
| 历史记录 | `readline` 库 | P1 | 输入历史、Tab 自动补全 | ✅ |
| 费用统计 | `/cost` 命令 | P2 | 按模型计算费用（Anthropic/OpenAI/DeepSeek） | ✅ |
| 多行输入 | 自定义 | P2 | 支持粘贴多行代码（""" 分隔符） | ✅ |

#### 已完成的模块

| 模块 | 文件 | 行数 | 说明 |
|------|------|------|------|
| Markdown 渲染 | `internal/ui/markdown.go` | ~120 | glamour 单例渲染器，自动检测终端主题 |
| Spinner 进度 | `internal/ui/spinner.go` | ~80 | 轻量 braille 动画，思考中/执行工具时显示 |
| 费用统计 | `internal/ui/cost.go` | ~150 | 模型定价表，会话/累计统计，/cost 命令 |
| REPL 重构 | `internal/ui/repl.go` | ~530 | readline 集成，Tab 补全，spinner 集成 |

### Phase 6: 生产级特性 ✅ 已完成

**目标**：接近原版 Claude Code 的生产级能力。

| 功能 | 对应 TS 模块 | 优先级 | 说明 | 状态 |
|------|-------------|--------|------|------|
| 错误恢复状态机 | `query.ts` 7种 transition | P0 | prompt_too_long / max_output_tokens / rate_limit / server_error | ✅ |
| Hook 系统 | `utils/hooks/` | P1 | PreToolUse / PostToolUse / Stop 生命周期钩子 | ✅ |
| 基础沙箱 | `utils/sandbox/` | P2 | 命令白名单/黑名单 + 危险参数检测 | ✅ |
| Feature Flag | `feature()` + GrowthBook | P3 | 运行时功能开关（环境变量/配置文件/默认值三级优先） | ✅ |
| 依赖注入 | `QueryDeps` | P3 | 接口抽象 + 适配器 + Null 实现 | ✅ |
| OS 级沙箱 | `sandbox-adapter.ts` | P3 | macOS sandbox-exec / Linux bubblewrap | ✅ |

#### 已完成的模块

| 模块 | 文件 | 行数 | 说明 |
|------|------|------|------|
| 错误恢复状态机 | `internal/agent/recovery.go` | ~210 | 错误分类 + 恢复策略（重试/压缩/注入消息/失败） |
| Hook 系统 | `internal/hooks/hooks.go` | ~270 | 配置加载 + 工具名匹配 + 命令执行 + JSON I/O |
| 基础沙箱 | `internal/sandbox/sandbox.go` | ~240 | 危险命令黑名单 + 安全命令白名单 + 参数检测 |
| Feature Flag | `internal/feature/feature.go` | ~280 | 13 个内置标志 + 环境变量/配置文件/默认值三级优先 |
| 依赖注入 | `internal/agent/deps.go` | ~270 | 6 个接口 + 生产适配器 + Null 实现 |
| OS 级沙箱 | `internal/sandbox/os_sandbox.go` | ~280 | macOS Seatbelt + Linux bubblewrap + 状态显示 |

---

## 四、项目文件结构（当前）

```
arsuf-code/                          # 项目根目录
├── .gitignore
├── go.mod                          # Go 模块定义
├── go.sum                          # 依赖锁定
├── ROADMAP.md                      # 本文件
├── cmd/
│   └── main.go                     # CLI 入口 (cobra)
└── internal/
    ├── agent/
    │   ├── agent.go                # 🧠 核心 Agent Loop + 错误恢复 + Hook 集成
    │   ├── recovery.go             # 🔄 错误恢复状态机
    │   └── deps.go                 # 🔌 依赖注入（接口 + 适配器 + Null 实现）
    ├── api/
    │   ├── types.go                # 📦 统一类型定义 (Provider 无关)
    │   ├── client.go               # 🔌 Provider 接口 + 工厂
    │   ├── provider_anthropic.go   # Anthropic Messages API
    │   └── provider_openai.go      # OpenAI Chat Completions API
    ├── config/
    │   └── config.go               # ⚙️ 多 Provider 配置 + 自动检测
    ├── context/
    │   └── compact.go              # 📦 三层渐进式上下文压缩
    ├── feature/
    │   └── feature.go              # 🏴 Feature Flag 系统（13 个内置标志）
    ├── hooks/
    │   └── hooks.go                # 🎏 Hook 系统（PreToolUse/PostToolUse/Stop）
    ├── sandbox/
    │   ├── sandbox.go              # 🛡️ 基础沙箱（命令白名单/黑名单）
    │   └── os_sandbox.go           # 🔒 OS 级沙箱（macOS Seatbelt / Linux bwrap）
    ├── permission/
    │   └── permission.go           # 🔒 权限管理器
    ├── session/
    │   └── session.go              # 💾 会话持久化 (~/.arsuf/sessions/)
    ├── tools/
    │   ├── tools.go                # 🔧 工具接口 + 注册表 + 并发执行
    │   ├── bash.go                 # Bash 命令执行
    │   ├── read.go                 # 文件读取
    │   ├── write.go                # 文件写入
    │   ├── edit.go                 # 文件编辑（搜索替换）
    │   ├── search.go               # Grep + Glob 搜索
    │   ├── listdir.go              # 目录列表（递归/树形）
    │   ├── agent_tool.go           # 子 Agent 工具（接口注入解耦）
    │   ├── websearch.go            # 网页搜索（DuckDuckGo）
    │   └── webfetch.go             # 网页内容抓取（HTML tokenizer）
    └── ui/
        ├── repl.go                 # 💻 交互式 REPL + readline + spinner
        ├── markdown.go             # 📝 Markdown 渲染（glamour + chroma）
        ├── spinner.go              # ⏳ 进度指示器（braille 动画）
        └── cost.go                 # 💰 费用统计（模型定价表）
```

---

## 五、变更日志

### 2026-04-04

- **Web UI 权限请求前端弹窗** — 权限请求不再阻塞终端，改为页面交互
  - 新增 `permission.PermissionRequestFunc` 回调类型
    - `RequestPermission` 优先使用该回调（Web 模式），回退到终端模式
    - 回调接收工具名、用户可见名称、输入参数摘要，返回用户决策
  - `handler.go` 权限请求 WebSocket 流程：
    - Agent 权限检查 → `PermissionRequestFunc` → 发送 `permission_request` 事件到前端
    - 前端显示权限弹窗 → 用户点击允许/拒绝/始终允许
    - 前端发送 `permission_response` 消息 → `permCh` channel 解除阻塞 → 返回决策
    - 取消操作时自动向 `permCh` 发送 `"n"` 解除阻塞
  - 前端权限弹窗 UI：
    - 毛玻璃遮罩 + 居中弹窗卡片（slide-up 动画）
    - 显示工具名称和输入参数摘要
    - 三个按钮：拒绝 / 始终允许 / 允许
    - 键盘快捷键：`Y`/`Enter` 允许、`N`/`Esc` 拒绝、`A` 始终允许
    - 弹窗打开时屏蔽其他快捷键
  - OS 级沙箱默认启用：`--sandbox` → `--no-sandbox`

- **Web UI 前端增强** — 完善浏览器交互体验
  - 重构 `internal/server/handler.go`（~290 行）
    - `wsConn` 封装：线程安全发送 + 取消操作支持
    - 前端取消按钮 → `cancel` 消息 → `context.Cancel()` 中断 Agent
    - 错误时也发送 `done` 事件，确保前端恢复输入状态
    - 新增 WebSearch/WebFetch 工具摘要格式化
  - 重构 `internal/server/server.go`（~140 行）
    - 安全 JSON 序列化（`json.NewEncoder` 替代字符串拼接）
    - 优雅关闭：SIGINT/SIGTERM 信号监听 + 5s 超时 Shutdown
    - 正确处理 `http.ErrServerClosed`
  - 重构 `internal/server/static/index.html`（~880 行）
    - 取消按钮：处理中时发送/取消按钮自动切换
    - 代码块增强：语言标签头 + 复制按钮
    - 全局快捷键：Esc 取消、Ctrl+L 清除、Ctrl+/ 聚焦输入
    - 工具卡片动画：运行中脉冲动画、展开/折叠箭头旋转
    - 错误样式美化：红色背景卡片
    - 路径显示优化：cwd 只显示最后两级 + tooltip 完整路径
    - Markdown 渲染修复：保留工具卡片不被覆盖
  - Web 模式自动跳过权限检查（避免阻塞终端）

- **Web UI 前端** — 浏览器中使用 Arsuf Code
  - 新增 `internal/server/server.go`（~120 行）— HTTP + WebSocket 服务器
    - `embed.FS` 嵌入前端静态文件到 Go 二进制
    - 自动打开浏览器，支持自定义端口
    - `/api/config` 端点返回当前配置
  - 新增 `internal/server/handler.go`（~280 行）— WebSocket 消息处理
    - JSON 消息协议：text / tool_start / tool_result / done / error / status
    - 桥接 `Agent.RunWithContext` 的流式回调到 WebSocket 事件
    - 支持取消操作、清除会话
    - 工具执行耗时追踪
  - 新增 `internal/server/static/index.html`（~680 行）— 单文件 SPA 前端
    - 深色主题 GitHub 风格 UI（CSS 变量驱动）
    - WebSocket 实时通信 + 自动重连
    - Markdown 渲染（marked.js）+ 代码块复制按钮
    - 工具执行可折叠卡片（显示耗时和状态）
    - 流式文本显示 + 思考中动画
    - Token 使用量和费用实时统计
    - 快捷操作按钮（分析项目、查找 TODO 等）
    - 响应式设计，支持移动端
  - `cmd/main.go` 新增 `--web` 和 `--web-port` 标志
  - 使用方式：`arsuf --web` 或 `arsuf --web --web-port 8080`

- **交互体验 10 项优化** — REPL 全面增强
  - **#1 Ctrl+C 中断 Agent 执行**（P0）
    - `RunWithContext` 新方法，接受 `context.Context` 支持取消
    - REPL 中 SIGINT 信号监听 → `cancel()` 取消 API 调用和工具执行
    - Agent Loop 每轮检查 context 取消状态，中断时自动保存会话
  - **#2 流式 Markdown 渲染基础**（P0）
    - `flushMarkdownBuffer` 重构为读取并检测 Markdown 内容
    - 工具调用间隙的文本块 Markdown 检测
  - **#3 权限请求与 readline 冲突修复**（P0）
    - `permission.Manager` 新增 `PromptFunc` 回调 + `SetPromptFunc()` 方法
    - REPL 模式注入 readline 实例的读取函数，避免 stdin 冲突
    - 非 REPL 模式回退到 `bufio.NewReader(os.Stdin)`
  - **#4 多行输入支持**（P1）
    - `"""` 分隔符进入/退出多行输入模式
    - 多行模式下提示符变为 `...`，Ctrl+C 取消多行输入
  - **#5 Spinner 复用优化**（P1）
    - `Spinner.Reset()` 方法，重置 channel 使实例可复用
    - REPL 中整个请求周期复用同一个 Spinner 实例
  - **#6 /verbose 命令修复**（P1）
    - 实际切换 `cfg.Verbose` 状态 + `ag.SetVerbose()` 同步
    - 显示当前状态（开启/关闭）
  - **#7 工具执行耗时显示**（P1）
    - 工具结果摘要后追加 `[耗时]` 标签（ms/s/m 自适应格式）
    - `formatDuration()` 辅助函数
  - **#8 中文截断乱码修复**（P2）
    - `truncateDisplay()` 改用 `[]rune` 截断，避免 UTF-8 多字节断裂
  - **#9 回退 REPL 优化**（P2）
    - `bufio.Scanner` 替代 `os.Stdin.Read()`，支持 64KB 输入
    - 复用 spinner、工具输入/输出摘要、耗时显示等完整回调逻辑
    - 移除未使用的 `reader` 变量
  - **#10 退出时费用汇总**（P2）
    - `CostTracker.FormatExitSummary()` 一行式费用摘要
    - `/quit`、`Ctrl+D` 退出时自动显示
  - 新增 `Agent.SetVerbose()` 方法
  - 新增 `Agent.RunWithContext()` 方法（`RunWithCallback` 保持向后兼容）
  - `RunREPL` 签名新增 `permMgr` 参数
  - 总计：30 个 Go 源文件（+9 测试 = 39），~11,200 行代码

- **Phase 6 P3 完善** — Feature Flag + 依赖注入 + OS 级沙箱
  - 新增 `internal/feature/feature.go`（~280 行）— Feature Flag 系统
    - 13 个内置功能标志（auto_compact / hook_system / os_sandbox / web_search 等）
    - 三级优先级：环境变量 ARSUF_FEATURE_* > ~/.arsuf/features.json > 代码默认值
    - 线程安全单例 + 运行时 Set/Reset + FormatFlags 显示
  - 新增 `internal/agent/deps.go`（~270 行）— 依赖注入系统
    - 6 个接口：ModelCaller / Compactor / SessionStore / HookRunner / PermissionChecker / ToolExecutor
    - 生产环境适配器（包装具体类型为接口）
    - Null 实现（NullCompactor / NullSessionStore / NullHookRunner）
    - ProductionDeps() 工厂函数
  - 新增 `internal/sandbox/os_sandbox.go`（~280 行）— OS 级沙箱
    - macOS: sandbox-exec + 动态生成 Seatbelt profile
    - Linux: bubblewrap (bwrap) + bind mount 隔离
    - 可配置读写/只读/禁止路径 + 网络隔离
    - 依赖检查 + 状态显示
  - 重构 `internal/tools/bash.go` — 集成 Feature Flag + OS 沙箱
    - Feature Flag 控制命令沙箱检查
    - OS 沙箱包装命令执行
    - dangerouslyDisableSandbox 参数支持
  - 重构 `cmd/main.go` — Feature Flag 控制工具注册和功能启用
    - --sandbox CLI 标志
    - 按 Feature Flag 条件注册工具（WebSearch/WebFetch/SubAgent）
  - 新增测试：feature_test.go + sandbox_test.go
  - 总计：30 个 Go 源文件（+9 测试 = 39），~10,700 行代码，编译后 ~20MB

- **Phase 6 完成 (P0/P1/P2)** — 生产级特性
  - 新增 `internal/agent/recovery.go`（~210 行）— 错误恢复状态机
    - 6 种错误类型分类：prompt_too_long / max_output_tokens / rate_limit / server_error / auth / network
    - 4 种恢复策略：重试（延迟）/ 压缩上下文 / 注入恢复消息 / 终止
    - max_output_tokens 最多恢复 3 次，rate_limit 最多重试 3 次（递增延迟）
    - prompt_too_long 自动触发上下文压缩
  - 新增 `internal/hooks/hooks.go`（~270 行）— Hook 系统
    - 支持 PreToolUse / PostToolUse / Stop 三种生命周期事件
    - 配置加载：~/.arsuf/hooks.json + 项目级 .arsuf/hooks.json
    - 工具名匹配（支持 | 分隔多个）
    - 命令钩子：JSON stdin 输入，exit code 2 阻止操作
    - JSON 输出支持 continue/stopReason/systemMessage
  - 新增 `internal/sandbox/sandbox.go`（~230 行）— 基础沙箱
    - 30+ 危险命令黑名单（rm/sudo/chmod/kill 等）
    - 60+ 安全只读命令白名单（ls/cat/grep/git 等）
    - 危险参数模式检测（rm -rf / git push --force 等）
    - 输出重定向检测
  - 重构 `internal/agent/agent.go`（~550 行）— 集成错误恢复 + Hook
    - API 调用失败时自动进入错误恢复状态机
    - 工具执行前后调用 PreToolUse/PostToolUse Hook
    - Hook 阻止时返回错误结果给模型
  - 更新 `cmd/main.go` — 初始化 Hook 管理器
  - 总计：27 个 Go 源文件（+7 测试），~9,400 行代码，编译后 ~20MB

- **Phase 5 完成** — TUI 增强 & 用户体验
  - 新增 `internal/ui/markdown.go`（~120 行）— Markdown 渲染
    - 使用 `glamour` 库渲染终端 Markdown（代码高亮、表格、列表）
    - 内置 `chroma` 语法高亮（支持 200+ 语言）
    - 自动检测终端主题（深色/浅色）
    - 启发式 Markdown 检测，纯文本不渲染
  - 新增 `internal/ui/spinner.go`（~80 行）— 进度指示器
    - Braille 动画帧（⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏）
    - API 调用时显示「思考中...」
    - 工具执行时显示「执行 Bash...」等
    - 收到首个文本 token 后自动停止
  - 新增 `internal/ui/cost.go`（~150 行）— 费用统计
    - 内置 Anthropic/OpenAI/DeepSeek 模型定价表
    - 会话级和累计级 token 统计
    - `/cost` 命令显示详细费用报告
  - 重构 `internal/ui/repl.go`（~530 行）— REPL 增强
    - `readline` 库：输入历史（~/.arsuf/history）、↑↓ 浏览、Tab 补全
    - 斜杠命令自动补全（/help, /model, /provider 等）
    - Spinner 集成：思考中/工具执行时显示动画
    - readline 不可用时自动回退到基础模式
  - 新增依赖：`github.com/charmbracelet/glamour`、`github.com/chzyer/readline`
  - 总计：24 个 Go 源文件（+7 测试），~8,500 行代码，编译后 ~20MB

- **Phase 4 完成 (P0/P1)** — 高级工具 & 并发执行
  - 新增 `internal/tools/listdir.go`（~250 行）— 目录列表工具
    - 支持递归浏览（`recursive=true`，可控最大深度）
    - 树形结构展示（目录在前、文件在后）
    - 智能过滤：自动跳过 node_modules/.git/vendor 等大型目录
    - 文件大小人性化显示（KB/MB/GB）
    - 不需要权限，适合快速浏览项目结构
  - 新增 `internal/tools/websearch.go`（~240 行）— 网页搜索工具
    - DuckDuckGo HTML 搜索（无需 API Key）
    - 预编译正则，按位置对齐解析（避免标题/摘要错位）
    - 响应体大小限制（2MB），真实 User-Agent
  - 新增 `internal/tools/webfetch.go`（~580 行）— 网页内容抓取工具
    - `golang.org/x/net/html` tokenizer 替代正则提取正文
    - `golang.org/x/text` 自动检测并转换 GBK/GB2312 等编码
    - 智能 DOM 遍历：跳过 script/style/nav/footer 等非正文区域
    - 链接保留为 Markdown 格式，支持 `&#xHHHH;` 十六进制实体
  - 重构 `internal/tools/tools.go` — 并发工具执行
    - `ExecuteToolCalls` 分区执行：并发安全工具 goroutine 并行，非安全工具串行
    - 使用 `sync.WaitGroup` 管理并发
  - 重构 `internal/agent/agent.go` — 新增 `onToolResult` 回调
    - `RunWithCallback` 增加第 4 个参数：工具执行完成回调
  - 重构 `internal/ui/repl.go`（~470 行）— 工具调用 UI 增强
    - 工具调用时打印输入参数摘要（文件路径、命令、搜索词等）
    - 工具执行后打印结果摘要（行数、文件数、字符数等）
    - 错误时红色 ✗ 前缀显示
  - 新增依赖：`golang.org/x/net v0.52.0`、`golang.org/x/text v0.35.0`
  - 新增 `internal/tools/agent_tool.go`（~140 行）— 子 Agent 工具
    - 通过 `SubAgentRunner` 接口注入避免 tools → agent 循环依赖
    - 子 Agent 拥有独立消息历史、共享 API Client 和工具注册表
    - 支持 `max_turns` 参数控制子 Agent 最大轮次（默认 10，上限 30）
    - 返回结果包含任务摘要 + token 使用量
  - 新增 `SubAgentRunnerImpl`（`internal/agent/agent.go` +50 行）
    - 实现 `tools.SubAgentRunner` 接口
    - 创建独立 Agent 实例，不使用上下文压缩和会话持久化
  - 更新 `cmd/main.go` — Agent 创建后注册 AgentTool，注入 SubAgentRunner
  - 总计：21 个 Go 文件，工具数 10 个（+Agent）

### 2026-04-03

- **Phase 3 完成** — 上下文管理 & 会话持久化
  - 新增 `internal/context/compact.go`（460 行）— 三层渐进式上下文压缩
    - 第1层 Microcompact：旧 tool_result 摘要化
    - 第2层 Tool Result Budget：限制单条工具结果大小
    - 第3层 Auto Compact：LLM 摘要压缩
  - 新增 `internal/session/session.go`（287 行）— 会话持久化
    - 存储路径 `~/.arsuf/sessions/<ID>.json`
    - 支持创建/保存/加载/列表/恢复/删除
    - 每轮对话自动保存，退出时自动保存
  - 重构 `internal/agent/agent.go`（440 行）— 集成压缩和会话
    - Agent Loop 每轮 API 调用前检查上下文压缩
    - 每次对话结束后自动保存会话
    - 新增 `ForceCompact()`、`GetMessages()`、`SetMessages()` 方法
  - 更新 `cmd/main.go`（184 行）— 新增 CLI 参数
    - `--resume <ID|latest>` 恢复会话
    - `--max-context-tokens <N>` 上下文 token 上限
  - 更新 `internal/ui/repl.go`（325 行）— 新增 REPL 命令
    - `/compact` 强制压缩上下文
    - `/save` 手动保存会话
    - `/sessions` 列出所有会话
    - `/resume [ID]` 恢复会话
    - Banner 显示当前会话 ID
  - 总计：17 个 Go 文件，3,594 行代码，编译后 ~9MB

- **Phase 2 完成** — 多 Provider 支持
  - 新增 `Provider` 接口 + 策略模式
  - 新增 `OpenAIProvider`，支持 OpenAI Chat Completions API
  - 重构 `client.go` 为统一门面，委托给具体 Provider
  - 新增 `types.go` 抽取 Provider 无关的类型定义
  - 重构 `config.go`，支持多 Provider 自动检测
  - 新增 `--provider` 和 `--base-url` CLI 参数
  - 新增 `/provider` REPL 命令
  - 支持 `LLM_PROVIDER` / `LLM_API_KEY` / `LLM_BASE_URL` / `LLM_MODEL` 通用环境变量
  - REPL banner 显示当前 Provider 信息

- **Phase 1 完成** — 最小可用版本 (MVP)
  - 核心 Agent Loop（while true + 工具执行 + 终止判断）
  - 流式 SSE API 客户端（手写，无 SDK 依赖）
  - 6 个基础工具（Bash, Read, Write, Edit, Grep, Glob）
  - 权限系统（allow/deny/ask + 交互式授权）
  - 系统提示词（日期 + Git 状态 + 工作目录）
  - 交互式 REPL（流式输出 + 斜杠命令）
  - 非交互模式（`-p` 单次查询）
  - 编译通过，二进制 ~9MB

---

## 六、与原版的差距分析

### 已覆盖（~8%）

- ✅ Agent Loop 核心循环
- ✅ 流式 SSE 响应处理
- ✅ 基础工具集（6/20+）
- ✅ 基础权限系统
- ✅ 交互式 REPL
- ✅ 多 Provider 支持（原版无此功能，属于增强）
- ✅ 三层上下文压缩（Microcompact + Budget + Auto Compact）
- ✅ 会话持久化 + `--resume` 恢复

### 未覆盖（~92%）

| 类别 | 缺失功能 |
|------|---------|
| **错误恢复** | 7 种 transition reason、fallback model、prompt_too_long 处理 |
| **上下文管理** | Snip Compact、Context Collapse（读时投影）、Cached Microcompact |
| **并发执行** | StreamingToolExecutor、并发安全分区 |
| **高级工具** | AgentTool(子Agent)、NotebookEdit、MCP 动态工具 |
| **沙箱** | OS 级进程隔离、违规监控、裸仓库防护 |
| **Hook 系统** | PreToolUse / PostToolUse / Stop / UserPromptSubmit |
| **UI** | Markdown 渲染、语法高亮、进度条 |
| **配置** | CLAUDE.md 多层级合并、settings.json |
| **Feature Flag** | 条件编译、功能开关 |
| **依赖注入** | QueryDeps、可测试性 |

### 增强功能（原版没有）

- ✅ **多 Provider 支持** — 原版仅支持 Anthropic，Arsuf Code 同时支持 OpenAI 兼容 API
- ✅ **单二进制部署** — 无需 Node.js/Bun 运行时，编译后直接运行
- ✅ **低资源占用** — Go 二进制 ~9MB vs TS 版需要完整 Bun 运行时
