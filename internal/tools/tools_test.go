package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ============================================================================
// 测试 Registry（工具注册表）
// ============================================================================

func TestNewRegistry(t *testing.T) {
	r := NewRegistry()
	if r == nil {
		t.Fatal("NewRegistry 不应返回 nil")
	}
	if len(r.All()) != 0 {
		t.Error("新注册表应为空")
	}
}

func TestRegisterAndGet(t *testing.T) {
	r := NewRegistry()
	r.Register(&ReadTool{})

	tool, ok := r.Get("Read")
	if !ok {
		t.Fatal("应能获取已注册的工具")
	}
	if tool.Name() != "Read" {
		t.Errorf("工具名 = %q, want %q", tool.Name(), "Read")
	}
}

func TestGet_NotFound(t *testing.T) {
	r := NewRegistry()
	_, ok := r.Get("NonExistent")
	if ok {
		t.Error("不应找到未注册的工具")
	}
}

func TestRegisterDefaults(t *testing.T) {
	r := NewRegistry()
	r.RegisterDefaults()

	expectedTools := []string{"Bash", "Read", "Write", "Edit", "Grep", "Glob", "ListDir", "WebSearch", "WebFetch"}
	for _, name := range expectedTools {
		if _, ok := r.Get(name); !ok {
			t.Errorf("默认工具 %q 未注册", name)
		}
	}

	if len(r.All()) != len(expectedTools) {
		t.Errorf("默认工具数量 = %d, want %d", len(r.All()), len(expectedTools))
	}
}

func TestToAPIDefs(t *testing.T) {
	r := NewRegistry()
	r.RegisterDefaults()

	defs := r.ToAPIDefs()
	if len(defs) != 9 {
		t.Errorf("API 定义数量 = %d, want 9", len(defs))
	}

	// 检查每个定义都有必要字段
	for _, def := range defs {
		if def.Name == "" {
			t.Error("工具定义 Name 不应为空")
		}
		if def.Description == "" {
			t.Errorf("工具 %q 的 Description 不应为空", def.Name)
		}
		if def.InputSchema == nil {
			t.Errorf("工具 %q 的 InputSchema 不应为 nil", def.Name)
		}
	}
}

func TestExecuteToolCalls_UnknownTool(t *testing.T) {
	r := NewRegistry()

	results := r.ExecuteToolCalls(context.Background(), []ToolCall{
		{ID: "call-1", Name: "Unknown", Input: json.RawMessage(`{}`)},
	})

	if len(results) != 1 {
		t.Fatalf("结果数量 = %d, want 1", len(results))
	}
	if !results[0].IsError {
		t.Error("未知工具应返回错误")
	}
	if !strings.Contains(results[0].Output, "未知工具") {
		t.Error("错误信息应包含 '未知工具'")
	}
}

// ============================================================================
// 测试 ReadTool
// ============================================================================

func TestReadTool_Interface(t *testing.T) {
	tool := &ReadTool{}
	if tool.Name() != "Read" {
		t.Errorf("Name = %q, want %q", tool.Name(), "Read")
	}
	if !tool.IsReadOnly(nil) {
		t.Error("ReadTool 应为只读")
	}
	if !tool.IsConcurrencySafe(nil) {
		t.Error("ReadTool 应为并发安全")
	}
	if tool.NeedsPermission(nil) {
		t.Error("ReadTool 不应需要权限")
	}
}

func TestReadTool_ReadFile(t *testing.T) {
	// 创建临时文件
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.txt")
	os.WriteFile(testFile, []byte("line1\nline2\nline3\n"), 0644)

	tool := &ReadTool{}
	input, _ := json.Marshal(readInput{FilePath: testFile})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 失败: %v", err)
	}
	if result.IsError {
		t.Fatalf("不应返回错误: %s", result.Output)
	}

	// 应包含行号
	if !strings.Contains(result.Output, "1\tline1") {
		t.Error("输出应包含带行号的内容")
	}
	if !strings.Contains(result.Output, "2\tline2") {
		t.Error("输出应包含第 2 行")
	}
}

func TestReadTool_ReadFile_WithOffset(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.txt")
	os.WriteFile(testFile, []byte("line1\nline2\nline3\nline4\nline5\n"), 0644)

	tool := &ReadTool{}
	input, _ := json.Marshal(readInput{FilePath: testFile, Offset: 2, Limit: 2})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 失败: %v", err)
	}

	if !strings.Contains(result.Output, "2\tline2") {
		t.Error("offset=2 应从第 2 行开始")
	}
	if !strings.Contains(result.Output, "3\tline3") {
		t.Error("limit=2 应包含第 3 行")
	}
	if strings.Contains(result.Output, "4\tline4") {
		t.Error("limit=2 不应包含第 4 行")
	}
}

func TestReadTool_FileNotFound(t *testing.T) {
	tool := &ReadTool{}
	input, _ := json.Marshal(readInput{FilePath: "/nonexistent/file.txt"})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 不应返回 error: %v", err)
	}
	if !result.IsError {
		t.Error("读取不存在的文件应返回 IsError=true")
	}
}

func TestReadTool_EmptyFile(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "empty.txt")
	os.WriteFile(testFile, []byte(""), 0644)

	tool := &ReadTool{}
	input, _ := json.Marshal(readInput{FilePath: testFile})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 失败: %v", err)
	}
	// 空文件应有合理输出
	if result.Output == "" {
		t.Error("空文件应有输出")
	}
}

// ============================================================================
// 测试 WriteTool
// ============================================================================

func TestWriteTool_Interface(t *testing.T) {
	tool := &WriteTool{}
	if tool.Name() != "Write" {
		t.Errorf("Name = %q, want %q", tool.Name(), "Write")
	}
	if tool.IsReadOnly(nil) {
		t.Error("WriteTool 不应为只读")
	}
	if tool.IsConcurrencySafe(nil) {
		t.Error("WriteTool 不应为并发安全")
	}
	if !tool.NeedsPermission(nil) {
		t.Error("WriteTool 应需要权限")
	}
}

func TestWriteTool_WriteFile(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "output.txt")

	tool := &WriteTool{}
	input, _ := json.Marshal(writeInput{FilePath: testFile, Content: "hello world"})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 失败: %v", err)
	}
	if result.IsError {
		t.Fatalf("不应返回错误: %s", result.Output)
	}

	// 验证文件内容
	data, _ := os.ReadFile(testFile)
	if string(data) != "hello world" {
		t.Errorf("文件内容 = %q, want %q", string(data), "hello world")
	}
}

func TestWriteTool_CreateParentDirs(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "a", "b", "c", "deep.txt")

	tool := &WriteTool{}
	input, _ := json.Marshal(writeInput{FilePath: testFile, Content: "deep content"})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 失败: %v", err)
	}
	if result.IsError {
		t.Fatalf("不应返回错误: %s", result.Output)
	}

	data, _ := os.ReadFile(testFile)
	if string(data) != "deep content" {
		t.Error("应自动创建父目录并写入文件")
	}
}

func TestWriteTool_OverwriteExisting(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "existing.txt")
	os.WriteFile(testFile, []byte("old content"), 0644)

	tool := &WriteTool{}
	input, _ := json.Marshal(writeInput{FilePath: testFile, Content: "new content"})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 失败: %v", err)
	}
	if result.IsError {
		t.Fatalf("不应返回错误: %s", result.Output)
	}

	data, _ := os.ReadFile(testFile)
	if string(data) != "new content" {
		t.Errorf("文件内容 = %q, want %q", string(data), "new content")
	}
}

// ============================================================================
// 测试 EditTool
// ============================================================================

func TestEditTool_Interface(t *testing.T) {
	tool := &EditTool{}
	if tool.Name() != "Edit" {
		t.Errorf("Name = %q, want %q", tool.Name(), "Edit")
	}
	if tool.IsReadOnly(nil) {
		t.Error("EditTool 不应为只读")
	}
	if !tool.NeedsPermission(nil) {
		t.Error("EditTool 应需要权限")
	}
}

func TestEditTool_ReplaceOnce(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "edit.txt")
	os.WriteFile(testFile, []byte("hello world\nfoo bar\n"), 0644)

	tool := &EditTool{}
	input, _ := json.Marshal(editInput{
		FilePath:  testFile,
		OldString: "foo bar",
		NewString: "baz qux",
	})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 失败: %v", err)
	}
	if result.IsError {
		t.Fatalf("不应返回错误: %s", result.Output)
	}

	data, _ := os.ReadFile(testFile)
	if !strings.Contains(string(data), "baz qux") {
		t.Error("文件应包含替换后的内容")
	}
	if strings.Contains(string(data), "foo bar") {
		t.Error("文件不应包含原始内容")
	}
}

func TestEditTool_OldStringNotFound(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "edit.txt")
	os.WriteFile(testFile, []byte("hello world\n"), 0644)

	tool := &EditTool{}
	input, _ := json.Marshal(editInput{
		FilePath:  testFile,
		OldString: "nonexistent",
		NewString: "replacement",
	})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 不应返回 error: %v", err)
	}
	if !result.IsError {
		t.Error("old_string 未找到时应返回 IsError=true")
	}
}

func TestEditTool_MultipleMatches(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "edit.txt")
	os.WriteFile(testFile, []byte("foo\nfoo\nfoo\n"), 0644)

	tool := &EditTool{}
	input, _ := json.Marshal(editInput{
		FilePath:  testFile,
		OldString: "foo",
		NewString: "bar",
	})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 不应返回 error: %v", err)
	}
	if !result.IsError {
		t.Error("多处匹配时应返回 IsError=true")
	}
	if !strings.Contains(result.Output, "3 处") {
		t.Errorf("错误信息应包含匹配数量: %s", result.Output)
	}
}

func TestEditTool_FileNotFound(t *testing.T) {
	tool := &EditTool{}
	input, _ := json.Marshal(editInput{
		FilePath:  "/nonexistent/file.txt",
		OldString: "old",
		NewString: "new",
	})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 不应返回 error: %v", err)
	}
	if !result.IsError {
		t.Error("文件不存在时应返回 IsError=true")
	}
}

// ============================================================================
// 测试 BashTool
// ============================================================================

func TestBashTool_Interface(t *testing.T) {
	tool := &BashTool{}
	if tool.Name() != "Bash" {
		t.Errorf("Name = %q, want %q", tool.Name(), "Bash")
	}
	if tool.IsReadOnly(nil) {
		t.Error("BashTool 不应为只读")
	}
	if tool.IsConcurrencySafe(nil) {
		t.Error("BashTool 不应为并发安全")
	}
	if !tool.NeedsPermission(nil) {
		t.Error("BashTool 应需要权限")
	}
}

func TestBashTool_Echo(t *testing.T) {
	tool := &BashTool{}
	input, _ := json.Marshal(bashInput{Command: "echo hello"})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 失败: %v", err)
	}
	if result.IsError {
		t.Fatalf("不应返回错误: %s", result.Output)
	}
	if !strings.Contains(result.Output, "hello") {
		t.Errorf("输出应包含 'hello': %s", result.Output)
	}
}

func TestBashTool_ExitCode(t *testing.T) {
	tool := &BashTool{}
	input, _ := json.Marshal(bashInput{Command: "exit 42"})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 不应返回 error: %v", err)
	}
	if !result.IsError {
		t.Error("非零退出码应返回 IsError=true")
	}
	if !strings.Contains(result.Output, "42") {
		t.Error("输出应包含退出码")
	}
}

func TestBashTool_Stderr(t *testing.T) {
	tool := &BashTool{}
	input, _ := json.Marshal(bashInput{Command: "echo error >&2"})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 失败: %v", err)
	}
	if !strings.Contains(result.Output, "STDERR") {
		t.Error("输出应包含 STDERR 标记")
	}
}

func TestBashTool_Timeout(t *testing.T) {
	tool := &BashTool{}
	input, _ := json.Marshal(bashInput{Command: "sleep 10", Timeout: 1})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 不应返回 error: %v", err)
	}
	if !result.IsError {
		t.Error("超时命令应返回 IsError=true")
	}
}

func TestBashTool_EmptyOutput(t *testing.T) {
	tool := &BashTool{}
	input, _ := json.Marshal(bashInput{Command: "true"})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 失败: %v", err)
	}
	if result.Output == "" {
		t.Error("空输出应显示 '(无输出)'")
	}
}

// ============================================================================
// 测试 GrepTool
// ============================================================================

func TestGrepTool_Interface(t *testing.T) {
	tool := &GrepTool{}
	if tool.Name() != "Grep" {
		t.Errorf("Name = %q, want %q", tool.Name(), "Grep")
	}
	if !tool.IsReadOnly(nil) {
		t.Error("GrepTool 应为只读")
	}
	if !tool.IsConcurrencySafe(nil) {
		t.Error("GrepTool 应为并发安全")
	}
	if tool.NeedsPermission(nil) {
		t.Error("GrepTool 不应需要权限")
	}
}

func TestGrepTool_SearchInFile(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "search.txt")
	os.WriteFile(testFile, []byte("hello world\nfoo bar\nhello again\n"), 0644)

	tool := &GrepTool{}
	input, _ := json.Marshal(grepInput{Pattern: "hello", Path: tmpDir})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 失败: %v", err)
	}
	if result.IsError {
		t.Fatalf("不应返回错误: %s", result.Output)
	}
	if !strings.Contains(result.Output, "hello") {
		t.Error("输出应包含匹配内容")
	}
}

func TestGrepTool_NoMatch(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "search.txt")
	os.WriteFile(testFile, []byte("hello world\n"), 0644)

	tool := &GrepTool{}
	input, _ := json.Marshal(grepInput{Pattern: "nonexistent", Path: tmpDir})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 失败: %v", err)
	}
	if !strings.Contains(result.Output, "未找到") {
		t.Errorf("无匹配时应提示未找到: %s", result.Output)
	}
}

// ============================================================================
// 测试 GlobTool
// ============================================================================

func TestGlobTool_Interface(t *testing.T) {
	tool := &GlobTool{}
	if tool.Name() != "Glob" {
		t.Errorf("Name = %q, want %q", tool.Name(), "Glob")
	}
	if !tool.IsReadOnly(nil) {
		t.Error("GlobTool 应为只读")
	}
}

func TestGlobTool_FindFiles(t *testing.T) {
	tmpDir := t.TempDir()
	os.WriteFile(filepath.Join(tmpDir, "a.go"), []byte("package a"), 0644)
	os.WriteFile(filepath.Join(tmpDir, "b.go"), []byte("package b"), 0644)
	os.WriteFile(filepath.Join(tmpDir, "c.txt"), []byte("text"), 0644)

	tool := &GlobTool{}
	input, _ := json.Marshal(globInput{Pattern: "*.go", Path: tmpDir})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 失败: %v", err)
	}
	if result.IsError {
		t.Fatalf("不应返回错误: %s", result.Output)
	}
	if !strings.Contains(result.Output, ".go") {
		t.Error("输出应包含 .go 文件")
	}
	if strings.Contains(result.Output, "c.txt") {
		t.Error("输出不应包含 .txt 文件")
	}
}

func TestGlobTool_NoMatch(t *testing.T) {
	tmpDir := t.TempDir()

	tool := &GlobTool{}
	input, _ := json.Marshal(globInput{Pattern: "*.xyz", Path: tmpDir})

	result, err := tool.Call(context.Background(), input)
	if err != nil {
		t.Fatalf("Call 失败: %v", err)
	}
	if !strings.Contains(result.Output, "未找到") {
		t.Errorf("无匹配时应提示未找到: %s", result.Output)
	}
}

// ============================================================================
// 测试 resolvePath 辅助函数
// ============================================================================

func TestResolvePath_AbsolutePath(t *testing.T) {
	result := resolvePath("/tmp/test.go")
	if result != "/tmp/test.go" {
		t.Errorf("绝对路径应原样返回: %q", result)
	}
}

func TestResolvePath_RelativePath(t *testing.T) {
	result := resolvePath("test.go")
	if !filepath.IsAbs(result) {
		t.Error("相对路径应被转为绝对路径")
	}
}

// ============================================================================
// 测试 findShell 辅助函数
// ============================================================================

func TestFindShell(t *testing.T) {
	shell := findShell()
	if shell == "" {
		t.Error("findShell 不应返回空字符串")
	}
	// 应该是一个存在的路径
	if _, err := os.Stat(shell); os.IsNotExist(err) {
		t.Errorf("shell 路径不存在: %s", shell)
	}
}

// ============================================================================
// 测试工具 InputSchema 格式
// ============================================================================

func TestAllTools_InputSchema_Valid(t *testing.T) {
	r := NewRegistry()
	r.RegisterDefaults()

	for _, tool := range r.All() {
		schema := tool.InputSchema()
		if schema == nil {
			t.Errorf("工具 %q 的 InputSchema 不应为 nil", tool.Name())
			continue
		}

		// 检查 type 字段
		if schema["type"] != "object" {
			t.Errorf("工具 %q 的 InputSchema type 应为 'object'", tool.Name())
		}

		// 检查 properties 字段
		props, ok := schema["properties"]
		if !ok || props == nil {
			t.Errorf("工具 %q 的 InputSchema 应有 properties", tool.Name())
		}

		// 检查 required 字段
		required, ok := schema["required"]
		if !ok || required == nil {
			t.Errorf("工具 %q 的 InputSchema 应有 required", tool.Name())
		}
	}
}
