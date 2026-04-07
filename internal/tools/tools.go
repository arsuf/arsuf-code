package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

"github.com/anthropics/arsuf-code/internal/api"
)

// ============================================================================
// 工具接口定义
// ============================================================================

// Tool 工具接口 — 对应 TS 版 Tool.ts 中的 Tool 类型
type Tool interface {
	// Name 工具名称
	Name() string
	// Description 工具描述（发送给模型）
	Description() string
	// InputSchema 输入 JSON Schema
	InputSchema() map[string]interface{}
	// Call 执行工具
	Call(ctx context.Context, input json.RawMessage) (*Result, error)
	// IsReadOnly 是否只读
	IsReadOnly(input json.RawMessage) bool
	// IsConcurrencySafe 是否并发安全
	IsConcurrencySafe(input json.RawMessage) bool
	// NeedsPermission 是否需要用户授权
	NeedsPermission(input json.RawMessage) bool
	// UserFacingName 用户可见名称
	UserFacingName(input json.RawMessage) string
}

// Result 工具执行结果
type Result struct {
	Output  string // 文本输出
	IsError bool   // 是否为错误
}

// ============================================================================
// 工具注册表
// ============================================================================

// Registry 工具注册表 — 对应 TS 版 tools.ts
type Registry struct {
	tools map[string]Tool
}

// NewRegistry 创建工具注册表
func NewRegistry() *Registry {
	return &Registry{
		tools: make(map[string]Tool),
	}
}

// Register 注册工具
func (r *Registry) Register(tool Tool) {
	r.tools[tool.Name()] = tool
}

// Get 获取工具
func (r *Registry) Get(name string) (Tool, bool) {
	t, ok := r.tools[name]
	return t, ok
}

// All 获取所有工具
func (r *Registry) All() []Tool {
	result := make([]Tool, 0, len(r.tools))
	for _, t := range r.tools {
		result = append(result, t)
	}
	return result
}

// ToAPIDefs 转换为 API 工具定义
func (r *Registry) ToAPIDefs() []api.ToolDef {
	defs := make([]api.ToolDef, 0, len(r.tools))
	for _, t := range r.tools {
		defs = append(defs, api.ToolDef{
			Name:        t.Name(),
			Description: t.Description(),
			InputSchema: t.InputSchema(),
		})
	}
	return defs
}

// RegisterDefaults 注册所有默认工具（不含需要外部依赖注入的工具）
func (r *Registry) RegisterDefaults() {
	r.Register(&BashTool{})
	r.Register(&ReadTool{})
	r.Register(&WriteTool{})
	r.Register(&EditTool{})
	r.Register(&GrepTool{})
	r.Register(&GlobTool{})
	r.Register(&ListDirTool{})
	r.Register(&WebSearchTool{})
	r.Register(&WebFetchTool{})
}

// ============================================================================
// 工具分区执行（对应 TS 版 toolOrchestration.ts 的 partitionToolCalls）
// ============================================================================

// ToolCall 工具调用
type ToolCall struct {
	ID    string
	Name  string
	Input json.RawMessage
}

// ToolCallResult 工具调用结果
type ToolCallResult struct {
	ToolUseID string
	Output    string
	IsError   bool
}

// ExecuteToolCalls 分区执行工具调用
// 并发安全的工具并行执行，非并发安全的串行执行
// 对应 TS 版 toolOrchestration.ts 的 partitionToolCalls
func (r *Registry) ExecuteToolCalls(ctx context.Context, calls []ToolCall) []ToolCallResult {
	results := make([]ToolCallResult, len(calls))

	// 分区：并发安全 vs 非并发安全
	type indexedCall struct {
		index int
		call  ToolCall
	}
	var concurrent []indexedCall
	var sequential []indexedCall

	for i, call := range calls {
		tool, ok := r.Get(call.Name)
		if !ok {
			results[i] = ToolCallResult{
				ToolUseID: call.ID,
				Output:    fmt.Sprintf("未知工具: %s", call.Name),
				IsError:   true,
			}
			continue
		}

		if tool.IsConcurrencySafe(call.Input) {
			concurrent = append(concurrent, indexedCall{index: i, call: call})
		} else {
			sequential = append(sequential, indexedCall{index: i, call: call})
		}
	}

	// 并行执行并发安全的工具
	if len(concurrent) > 0 {
		var wg sync.WaitGroup
		wg.Add(len(concurrent))
		for _, ic := range concurrent {
			go func(ic indexedCall) {
				defer wg.Done()
				results[ic.index] = r.executeOne(ctx, ic.call)
			}(ic)
		}
		wg.Wait()
	}

	// 串行执行非并发安全的工具
	for _, ic := range sequential {
		results[ic.index] = r.executeOne(ctx, ic.call)
	}

	return results
}

// executeOne 执行单个工具调用
func (r *Registry) executeOne(ctx context.Context, call ToolCall) ToolCallResult {
	tool, ok := r.Get(call.Name)
	if !ok {
		return ToolCallResult{
			ToolUseID: call.ID,
			Output:    fmt.Sprintf("未知工具: %s", call.Name),
			IsError:   true,
		}
	}

	result, err := tool.Call(ctx, call.Input)
	if err != nil {
		return ToolCallResult{
			ToolUseID: call.ID,
			Output:    fmt.Sprintf("工具执行错误: %v", err),
			IsError:   true,
		}
	}

	return ToolCallResult{
		ToolUseID: call.ID,
		Output:    result.Output,
		IsError:   result.IsError,
	}
}
