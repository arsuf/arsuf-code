package sandbox

import (
	"os/exec"
	"runtime"
	"testing"
)

func TestCheckCommand_DangerousCommands(t *testing.T) {
	tests := []struct {
		command  string
		expected Decision
	}{
		{"rm -rf /", Ask},
		{"sudo apt install vim", Ask},
		{"chmod 777 /etc/passwd", Ask},
		{"kill -9 1234", Ask},
		{"shutdown -h now", Ask},
	}

	for _, tt := range tests {
		result := CheckCommand(tt.command)
		if result.Decision != tt.expected {
			t.Errorf("CheckCommand(%q) = %v, want %v (reason: %s)", tt.command, result.Decision, tt.expected, result.Reason)
		}
	}
}

func TestCheckCommand_SafeCommands(t *testing.T) {
	tests := []struct {
		command  string
		expected Decision
	}{
		{"ls -la", Allow},
		{"cat README.md", Allow},
		{"grep -r 'TODO' .", Allow},
		{"git status", Allow},
		{"go build ./...", Allow},
		{"python3 --version", Allow},
		{"node -e 'console.log(1)'", Allow},
	}

	for _, tt := range tests {
		result := CheckCommand(tt.command)
		if result.Decision != tt.expected {
			t.Errorf("CheckCommand(%q) = %v, want %v (reason: %s)", tt.command, result.Decision, tt.expected, result.Reason)
		}
	}
}

func TestCheckCommand_DangerousPatterns(t *testing.T) {
	tests := []struct {
		command string
		reason  string
	}{
		{"git push --force", "强制推送"},
		{"git reset --hard HEAD~1", "硬重置"},
	}

	for _, tt := range tests {
		result := CheckCommand(tt.command)
		if result.Decision != Ask {
			t.Errorf("CheckCommand(%q) should be Ask, got %v", tt.command, result.Decision)
		}
	}
}

func TestCheckCommand_Redirection(t *testing.T) {
	result := CheckCommand("echo hello > /etc/passwd")
	if result.Decision != Ask {
		t.Errorf("重定向命令应该需要确认, got %v", result.Decision)
	}
}

func TestExtractBaseCommand(t *testing.T) {
	tests := []struct {
		command  string
		expected string
	}{
		{"ls -la", "ls"},
		{"FOO=bar git status", "git"},
		{"/usr/bin/python3 script.py", "python3"},
		{"  echo hello", "echo"},
	}

	for _, tt := range tests {
		result := extractBaseCommand(tt.command)
		if result != tt.expected {
			t.Errorf("extractBaseCommand(%q) = %q, want %q", tt.command, result, tt.expected)
		}
	}
}

func TestOSSandbox_Availability(t *testing.T) {
	config := DefaultSandboxConfig()
	config.Enabled = true
	sb := NewOSSandbox(config)

	// 在 macOS 上 sandbox-exec 应该可用
	if runtime.GOOS == "darwin" {
		if !sb.IsAvailable() {
			t.Log("sandbox-exec 不可用（可能在 CI 环境中）")
		}
	}

	// 状态信息不应为空
	status := sb.Status()
	if status == "" {
		t.Error("Status() 不应返回空字符串")
	}
}

func TestOSSandbox_WrapCommand_Disabled(t *testing.T) {
	config := DefaultSandboxConfig()
	config.Enabled = false
	sb := NewOSSandbox(config)

	binary, args, err := sb.WrapCommand("echo hello", "/bin/sh")
	if err != nil {
		t.Fatalf("WrapCommand 失败: %v", err)
	}
	if binary != "/bin/sh" {
		t.Errorf("禁用时应该直接使用 shell, got %s", binary)
	}
	if len(args) != 2 || args[0] != "-c" || args[1] != "echo hello" {
		t.Errorf("禁用时参数不正确: %v", args)
	}
}

func TestOSSandbox_SeatbeltProfile(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Seatbelt profile 仅在 macOS 上测试")
	}

	config := DefaultSandboxConfig()
	config.Enabled = true
	sb := NewOSSandbox(config)

	profile := sb.buildSeatbeltProfile()
	if profile == "" {
		t.Error("Seatbelt profile 不应为空")
	}
	if !containsString(profile, "(version 1)") {
		t.Error("Profile 应该包含 version 声明")
	}
	if !containsString(profile, "(deny default)") {
		t.Error("Profile 应该包含 deny default")
	}
	if !containsString(profile, "(allow network*)") {
		t.Error("默认配置应该允许网络")
	}
	// 新策略：全局允许文件读取
	if !containsString(profile, "(allow file-read*)") {
		t.Error("Profile 应该包含全局文件读取权限")
	}
}

func TestOSSandbox_ExecuteCommand(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("sandbox-exec 仅在 macOS 上可用")
	}

	config := DefaultSandboxConfig()
	config.Enabled = true
	sb := NewOSSandbox(config)

	if !sb.IsAvailable() {
		t.Skip("sandbox-exec 不可用")
	}

	// 测试在沙箱中执行简单命令
	binary, args, err := sb.WrapCommand("echo 'sandbox-ok'", "/bin/bash")
	if err != nil {
		t.Fatalf("WrapCommand 失败: %v", err)
	}

	cmd := exec.Command(binary, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("沙箱中执行命令失败: %v\n输出: %s", err, string(output))
	}

	if !containsString(string(output), "sandbox-ok") {
		t.Errorf("输出不正确: %s", string(output))
	}
}

func TestOSSandbox_ExecuteLS(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("sandbox-exec 仅在 macOS 上可用")
	}

	config := DefaultSandboxConfig()
	config.Enabled = true
	sb := NewOSSandbox(config)

	if !sb.IsAvailable() {
		t.Skip("sandbox-exec 不可用")
	}

	// 测试 ls 命令
	binary, args, err := sb.WrapCommand("ls /usr/bin | head -3", "/bin/bash")
	if err != nil {
		t.Fatalf("WrapCommand 失败: %v", err)
	}

	cmd := exec.Command(binary, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("沙箱中执行 ls 失败: %v\n输出: %s", err, string(output))
	}

	if len(output) == 0 {
		t.Error("ls 输出不应为空")
	}
}

func TestOSSandbox_ExecuteCurl(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("sandbox-exec 仅在 macOS 上可用")
	}
	if testing.Short() {
		t.Skip("跳过网络测试")
	}

	config := DefaultSandboxConfig()
	config.Enabled = true
	sb := NewOSSandbox(config)

	if !sb.IsAvailable() {
		t.Skip("sandbox-exec 不可用")
	}

	// 测试 curl 命令（这是截图中失败的场景）
	binary, args, err := sb.WrapCommand("curl -sI https://httpbin.org/get 2>&1 | head -1", "/bin/bash")
	if err != nil {
		t.Fatalf("WrapCommand 失败: %v", err)
	}

	cmd := exec.Command(binary, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("沙箱中执行 curl 失败: %v\n输出: %s", err, string(output))
	}

	outputStr := string(output)
	if !containsString(outputStr, "HTTP") {
		t.Errorf("curl 输出应包含 HTTP 响应头, got: %s", outputStr)
	}
	t.Logf("curl 输出: %s", outputStr)
}

func containsString(s, substr string) bool {
	return len(s) > 0 && len(substr) > 0 && contains(s, substr)
}

func contains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
