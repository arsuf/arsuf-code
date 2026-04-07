package agent

import (
	"context"
	"encoding/json"

	"github.com/anthropics/arsuf-code/internal/api"
	appctx "github.com/anthropics/arsuf-code/internal/context"
	"github.com/anthropics/arsuf-code/internal/hooks"
	"github.com/anthropics/arsuf-code/internal/permission"
	"github.com/anthropics/arsuf-code/internal/session"
	"github.com/anthropics/arsuf-code/internal/tools"
)

// ============================================================================
// 依赖注入 — 对应 TS 版 query/deps.ts 的 QueryDeps
// ============================================================================
//
// 设计思路：
// TS 版 QueryDeps 将 callModel、autocompact、microcompact、uuid 等依赖
// 抽象为接口，测试时注入 fake 实现。Go 版采用相同模式：
// - Deps 接口定义所有可替换的依赖
// - ProductionDeps 提供生产环境实现
// - 测试时可注入 mock 实现

// ============================================================================
// 依赖接口定义
// ============================================================================

// ModelCaller 模型调用接口
type ModelCaller interface {
	// CreateMessageStream 流式调用模型
	CreateMessageStream(ctx context.Context, req api.CreateRequest, callbacks api.StreamCallbacks) error
	// GetModel 获取当前模型名
	GetModel() string
}

// Compactor 上下文压缩接口
type Compactor interface {
	// NeedsCompact 是否需要压缩
	NeedsCompact() bool
	// CompactIfNeeded 按需压缩
	CompactIfNeeded(ctx context.Context, messages []api.Message, systemPrompt string) ([]api.Message, *appctx.CompactResult, error)
	// ForceCompact 强制压缩
	ForceCompact(ctx context.Context, messages []api.Message, systemPrompt string) ([]api.Message, *appctx.CompactResult, error)
	// UpdateTokenCount 更新 token 计数
	UpdateTokenCount(inputTokens int)
}

// SessionStore 会话存储接口
type SessionStore interface {
	// UpdateMessages 更新消息
	UpdateMessages(messages []api.Message, usage api.Usage)
	// AutoSave 自动保存
	AutoSave()
	// NewSession 创建新会话
	NewSession(model, provider string)
	// Resume 恢复会话
	Resume(id string) (*session.Session, error)
	// ResumeLatest 恢复最近会话
	ResumeLatest() (*session.Session, error)
}

// HookRunner Hook 执行接口
type HookRunner interface {
	// RunPreToolUse 执行 PreToolUse 钩子
	RunPreToolUse(ctx context.Context, toolName string, toolInput interface{}) []hooks.HookResult
	// RunPostToolUse 执行 PostToolUse 钩子
	RunPostToolUse(ctx context.Context, toolName string, toolInput, toolResponse interface{}) []hooks.HookResult
	// RunStop 执行 Stop 钩子
	RunStop(ctx context.Context) []hooks.HookResult
}

// PermissionChecker 权限检查接口
type PermissionChecker interface {
	// Check 检查权限
	Check(tool tools.Tool, input json.RawMessage) permission.Decision
	// RequestPermission 请求用户授权
	RequestPermission(tool tools.Tool, input json.RawMessage) bool
}

// ToolExecutor 工具执行接口
type ToolExecutor interface {
	// Get 获取工具
	Get(name string) (tools.Tool, bool)
	// ToAPIDefs 转换为 API 工具定义
	ToAPIDefs() []api.ToolDef
}

// ============================================================================
// Deps 聚合依赖接口
// ============================================================================

// Deps Agent 依赖集合 — 对应 TS 版 QueryDeps
// 所有外部依赖通过此接口注入，使 Agent 可测试
type Deps struct {
	Model       ModelCaller
	Compact     Compactor
	Session     SessionStore
	Hooks       HookRunner
	Permissions PermissionChecker
	Tools       ToolExecutor
}

// ============================================================================
// 生产环境适配器
// ============================================================================

// clientAdapter 将 *api.Client 适配为 ModelCaller 接口
type clientAdapter struct {
	client *api.Client
}

func (a *clientAdapter) CreateMessageStream(ctx context.Context, req api.CreateRequest, callbacks api.StreamCallbacks) error {
	return a.client.CreateMessageStream(ctx, req, callbacks)
}

func (a *clientAdapter) GetModel() string {
	return a.client.GetModel()
}

// compactAdapter 将 *appctx.CompactManager 适配为 Compactor 接口
type compactAdapter struct {
	mgr *appctx.CompactManager
}

func (a *compactAdapter) NeedsCompact() bool {
	return a.mgr.NeedsCompact()
}

func (a *compactAdapter) CompactIfNeeded(ctx context.Context, messages []api.Message, systemPrompt string) ([]api.Message, *appctx.CompactResult, error) {
	return a.mgr.CompactIfNeeded(ctx, messages, systemPrompt)
}

func (a *compactAdapter) ForceCompact(ctx context.Context, messages []api.Message, systemPrompt string) ([]api.Message, *appctx.CompactResult, error) {
	return a.mgr.ForceCompact(ctx, messages, systemPrompt)
}

func (a *compactAdapter) UpdateTokenCount(inputTokens int) {
	a.mgr.UpdateTokenCount(inputTokens)
}

// sessionAdapter 将 session.SessionManager 适配为 SessionStore 接口
type sessionAdapter struct {
	mgr session.SessionManager
}

func (a *sessionAdapter) UpdateMessages(messages []api.Message, usage api.Usage) {
	a.mgr.UpdateMessages(messages, usage)
}

func (a *sessionAdapter) AutoSave() {
	a.mgr.AutoSave()
}

func (a *sessionAdapter) NewSession(model, provider string) {
	a.mgr.NewSession(model, provider)
}

func (a *sessionAdapter) Resume(id string) (*session.Session, error) {
	return a.mgr.Resume(id)
}

func (a *sessionAdapter) ResumeLatest() (*session.Session, error) {
	return a.mgr.ResumeLatest()
}

// hookAdapter 将 *hooks.Manager 适配为 HookRunner 接口
type hookAdapter struct {
	mgr *hooks.Manager
}

func (a *hookAdapter) RunPreToolUse(ctx context.Context, toolName string, toolInput interface{}) []hooks.HookResult {
	return a.mgr.RunPreToolUse(ctx, toolName, toolInput)
}

func (a *hookAdapter) RunPostToolUse(ctx context.Context, toolName string, toolInput, toolResponse interface{}) []hooks.HookResult {
	return a.mgr.RunPostToolUse(ctx, toolName, toolInput, toolResponse)
}

func (a *hookAdapter) RunStop(ctx context.Context) []hooks.HookResult {
	return a.mgr.RunStop(ctx)
}

// permAdapter 将 *permission.Manager 适配为 PermissionChecker 接口
type permAdapter struct {
	mgr *permission.Manager
}

func (a *permAdapter) Check(tool tools.Tool, input json.RawMessage) permission.Decision {
	return a.mgr.Check(tool, input)
}

func (a *permAdapter) RequestPermission(tool tools.Tool, input json.RawMessage) bool {
	return a.mgr.RequestPermission(tool, input)
}

// toolsAdapter 将 *tools.Registry 适配为 ToolExecutor 接口
type toolsAdapter struct {
	reg *tools.Registry
}

func (a *toolsAdapter) Get(name string) (tools.Tool, bool) {
	return a.reg.Get(name)
}

func (a *toolsAdapter) ToAPIDefs() []api.ToolDef {
	return a.reg.ToAPIDefs()
}

// ============================================================================
// 工厂函数
// ============================================================================

// ProductionDeps 从 Config 创建生产环境依赖
func ProductionDeps(cfg Config) *Deps {
	deps := &Deps{}

	if cfg.Client != nil {
		deps.Model = &clientAdapter{client: cfg.Client}
	}
	if cfg.CompactManager != nil {
		deps.Compact = &compactAdapter{mgr: cfg.CompactManager}
	}
	if cfg.SessionManager != nil {
		deps.Session = &sessionAdapter{mgr: cfg.SessionManager}
	}
	if cfg.HookManager != nil {
		deps.Hooks = &hookAdapter{mgr: cfg.HookManager}
	}
	if cfg.Permissions != nil {
		deps.Permissions = &permAdapter{mgr: cfg.Permissions}
	}
	if cfg.Tools != nil {
		deps.Tools = &toolsAdapter{reg: cfg.Tools}
	}

	return deps
}

// ============================================================================
// Null 实现（用于测试或可选依赖）
// ============================================================================

// NullCompactor 空压缩器（不执行任何操作）
type NullCompactor struct{}

func (n *NullCompactor) NeedsCompact() bool { return false }
func (n *NullCompactor) CompactIfNeeded(_ context.Context, messages []api.Message, _ string) ([]api.Message, *appctx.CompactResult, error) {
	return messages, nil, nil
}
func (n *NullCompactor) ForceCompact(_ context.Context, messages []api.Message, _ string) ([]api.Message, *appctx.CompactResult, error) {
	return messages, nil, nil
}
func (n *NullCompactor) UpdateTokenCount(_ int) {}

// NullSessionStore 空会话存储
type NullSessionStore struct{}

func (n *NullSessionStore) UpdateMessages(_ []api.Message, _ api.Usage) {}
func (n *NullSessionStore) AutoSave()                                    {}
func (n *NullSessionStore) NewSession(_, _ string)                       {}
func (n *NullSessionStore) Resume(_ string) (*session.Session, error)    { return nil, nil }
func (n *NullSessionStore) ResumeLatest() (*session.Session, error)      { return nil, nil }

// NullHookRunner 空 Hook 运行器
type NullHookRunner struct{}

func (n *NullHookRunner) RunPreToolUse(_ context.Context, _ string, _ interface{}) []hooks.HookResult {
	return nil
}
func (n *NullHookRunner) RunPostToolUse(_ context.Context, _ string, _, _ interface{}) []hooks.HookResult {
	return nil
}
func (n *NullHookRunner) RunStop(_ context.Context) []hooks.HookResult { return nil }
