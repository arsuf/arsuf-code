package feature

import (
	"os"
	"testing"
)

func TestManager_Defaults(t *testing.T) {
	mgr := NewManager()
	mgr.RegisterDefaults()

	// 默认启用的功能
	if !mgr.Enabled(FlagAutoCompact) {
		t.Error("auto_compact 应该默认启用")
	}
	if !mgr.Enabled(FlagHookSystem) {
		t.Error("hook_system 应该默认启用")
	}
	if !mgr.Enabled(FlagCommandSandbox) {
		t.Error("command_sandbox 应该默认启用")
	}

	// 默认禁用的功能
	if mgr.Enabled(FlagOSSandbox) {
		t.Error("os_sandbox 应该默认禁用")
	}
	if mgr.Enabled(FlagStreamingToolExec) {
		t.Error("streaming_tool_exec 应该默认禁用")
	}
}

func TestManager_Set(t *testing.T) {
	mgr := NewManager()
	mgr.RegisterDefaults()

	// 覆盖默认值
	mgr.Set(FlagOSSandbox, true)
	if !mgr.Enabled(FlagOSSandbox) {
		t.Error("Set 后 os_sandbox 应该启用")
	}

	// 重置
	mgr.Reset(FlagOSSandbox)
	if mgr.Enabled(FlagOSSandbox) {
		t.Error("Reset 后 os_sandbox 应该恢复默认（禁用）")
	}
}

func TestManager_EnvOverride(t *testing.T) {
	mgr := NewManager()
	mgr.RegisterDefaults()

	// 环境变量覆盖
	os.Setenv("ARSUF_FEATURE_OS_SANDBOX", "true")
	defer os.Unsetenv("ARSUF_FEATURE_OS_SANDBOX")

	if !mgr.Enabled(FlagOSSandbox) {
		t.Error("环境变量覆盖后 os_sandbox 应该启用")
	}
}

func TestManager_GetString(t *testing.T) {
	mgr := NewManager()
	mgr.Register("test_string", "hello", "测试字符串")

	if mgr.GetString("test_string", "default") != "hello" {
		t.Error("GetString 应该返回注册的值")
	}
	if mgr.GetString("nonexistent", "default") != "default" {
		t.Error("GetString 对不存在的 key 应该返回默认值")
	}
}

func TestManager_GetInt(t *testing.T) {
	mgr := NewManager()
	mgr.Register("test_int", 42, "测试整数")

	if mgr.GetInt("test_int", 0) != 42 {
		t.Error("GetInt 应该返回注册的值")
	}
	if mgr.GetInt("nonexistent", 99) != 99 {
		t.Error("GetInt 对不存在的 key 应该返回默认值")
	}
}

func TestManager_All(t *testing.T) {
	mgr := NewManager()
	mgr.RegisterDefaults()

	all := mgr.All()
	if len(all) == 0 {
		t.Error("All 应该返回所有注册的标志")
	}
	if _, ok := all[FlagAutoCompact]; !ok {
		t.Error("All 应该包含 auto_compact")
	}
}

func TestParseEnvValue(t *testing.T) {
	tests := []struct {
		input    string
		expected interface{}
	}{
		{"true", true},
		{"false", false},
		{"1", true},
		{"0", false},
		{"yes", true},
		{"no", false},
		{"on", true},
		{"off", false},
		{"hello", "hello"},
	}

	for _, tt := range tests {
		result := parseEnvValue(tt.input)
		if result != tt.expected {
			t.Errorf("parseEnvValue(%q) = %v, want %v", tt.input, result, tt.expected)
		}
	}
}

func TestManager_Priority(t *testing.T) {
	mgr := NewManager()
	mgr.Register("test_flag", false, "测试优先级")

	// 默认值: false
	if mgr.Enabled("test_flag") {
		t.Error("默认值应该是 false")
	}

	// 配置文件覆盖: true
	mgr.Set("test_flag", true)
	if !mgr.Enabled("test_flag") {
		t.Error("配置覆盖后应该是 true")
	}

	// 环境变量覆盖: false（最高优先级）
	os.Setenv("ARSUF_FEATURE_TEST_FLAG", "false")
	defer os.Unsetenv("ARSUF_FEATURE_TEST_FLAG")

	if mgr.Enabled("test_flag") {
		t.Error("环境变量覆盖后应该是 false（最高优先级）")
	}
}
