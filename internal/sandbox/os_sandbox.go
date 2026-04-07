package sandbox

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ============================================================================
// OS 级沙箱 — 对应 TS 版 utils/sandbox/sandbox-adapter.ts
// ============================================================================
//
// 支持两种 OS 级隔离机制：
// - macOS: sandbox-exec (Apple Seatbelt)
// - Linux: bubblewrap (bwrap)
//
// 沙箱限制：
// - 文件系统：只允许读写工作目录和临时目录
// - 网络：默认允许（可配置禁止）
// - 进程：允许 fork/exec

// SandboxConfig OS 沙箱配置
type SandboxConfig struct {
	Enabled        bool     `json:"enabled"`
	AllowNetwork   bool     `json:"allow_network"`    // 是否允许网络访问
	ReadOnlyPaths  []string `json:"read_only_paths"`  // 额外只读路径
	ReadWritePaths []string `json:"read_write_paths"` // 额外读写路径
	DenyPaths      []string `json:"deny_paths"`       // 禁止访问的路径
}

// DefaultSandboxConfig 默认沙箱配置
func DefaultSandboxConfig() SandboxConfig {
	home, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()
	tmpDir := os.TempDir()

	return SandboxConfig{
		Enabled:      false, // 默认关闭，需要显式启用
		AllowNetwork: true,
		ReadOnlyPaths: []string{
			"/usr",
			"/bin",
			"/sbin",
			"/lib",
			"/etc",
			"/opt",
			"/System",                                  // macOS
			filepath.Join(home, ".arsuf"),               // 配置目录
			filepath.Join(home, ".gitconfig"),            // Git 配置
			filepath.Join(home, ".ssh"),                  // SSH 密钥（只读）
		},
		ReadWritePaths: []string{
			cwd,    // 当前工作目录
			tmpDir, // 临时目录
			filepath.Join(home, ".arsuf", "sessions"), // 会话目录
		},
		DenyPaths: []string{
			filepath.Join(home, ".ssh", "id_rsa"),     // 私钥
			filepath.Join(home, ".ssh", "id_ed25519"), // 私钥
			filepath.Join(home, ".aws", "credentials"), // AWS 凭证
			filepath.Join(home, ".env"),                // 环境变量文件
		},
	}
}

// OSSandbox OS 级沙箱管理器
type OSSandbox struct {
	config    SandboxConfig
	platform  string // "darwin" 或 "linux"
	available bool   // 沙箱工具是否可用
}

// NewOSSandbox 创建 OS 级沙箱
func NewOSSandbox(config SandboxConfig) *OSSandbox {
	s := &OSSandbox{
		config:   config,
		platform: runtime.GOOS,
	}
	s.available = s.checkDependencies()
	return s
}

// IsAvailable 检查沙箱是否可用
func (s *OSSandbox) IsAvailable() bool {
	return s.available
}

// IsEnabled 检查沙箱是否启用
func (s *OSSandbox) IsEnabled() bool {
	return s.config.Enabled && s.available
}

// GetUnavailableReason 获取不可用原因
func (s *OSSandbox) GetUnavailableReason() string {
	if s.available {
		return ""
	}
	switch s.platform {
	case "darwin":
		return "sandbox-exec 不可用（需要 macOS）"
	case "linux":
		return "bubblewrap (bwrap) 未安装，请运行: sudo apt install bubblewrap"
	default:
		return fmt.Sprintf("不支持的平台: %s", s.platform)
	}
}

// WrapCommand 将命令包装在沙箱中执行
func (s *OSSandbox) WrapCommand(command string, shell string) (string, []string, error) {
	if !s.IsEnabled() {
		return shell, []string{"-c", command}, nil
	}

	switch s.platform {
	case "darwin":
		return s.wrapDarwin(command, shell)
	case "linux":
		return s.wrapLinux(command, shell)
	default:
		// 不支持的平台，直接执行
		return shell, []string{"-c", command}, nil
	}
}

// ============================================================================
// macOS sandbox-exec (Apple Seatbelt)
// ============================================================================

// wrapDarwin 使用 macOS sandbox-exec 包装命令
func (s *OSSandbox) wrapDarwin(command string, shell string) (string, []string, error) {
	profile := s.buildSeatbeltProfile()

	// sandbox-exec -p '<profile>' <shell> -c '<command>'
	return "sandbox-exec", []string{
		"-p", profile,
		shell, "-c", command,
	}, nil
}

// buildSeatbeltProfile 构建 macOS Seatbelt 沙箱配置
//
// 策略：全局允许文件读取，只限制文件写入
// 原因：macOS Signed System Volume (SSV) 导致 subpath 对系统路径不可靠
// 安全性：通过 deny 规则保护敏感文件（私钥、凭证等）
func (s *OSSandbox) buildSeatbeltProfile() string {
	var sb strings.Builder

	sb.WriteString("(version 1)\n")
	sb.WriteString("(deny default)\n")

	// ===== 进程权限 =====
	sb.WriteString("(allow process-exec)\n")
	sb.WriteString("(allow process-fork)\n")
	sb.WriteString("(allow sysctl-read)\n")
	sb.WriteString("(allow mach-lookup)\n")
	sb.WriteString("(allow mach-register)\n")
	sb.WriteString("(allow signal)\n")
	sb.WriteString("(allow iokit-open)\n")

	// ===== IPC 权限 =====
	sb.WriteString("(allow ipc-posix-shm-read*)\n")
	sb.WriteString("(allow ipc-posix-shm-write-data)\n")
	sb.WriteString("(allow ipc-posix-shm-write-create)\n")

	// ===== 网络 =====
	if s.config.AllowNetwork {
		sb.WriteString("(allow network*)\n")
	}

	// ===== 文件读取：全局允许 =====
	// macOS SSV 导致 subpath 对 /bin, /usr 等系统路径不可靠
	// 读取本身不危险，通过 deny 规则保护敏感文件
	sb.WriteString("(allow file-read*)\n")

	// ===== 禁止读取敏感文件 =====
	for _, path := range s.config.DenyPaths {
		sb.WriteString(fmt.Sprintf("(deny file-read* (literal \"%s\"))\n", path))
		sb.WriteString(fmt.Sprintf("(deny file-write* (literal \"%s\"))\n", path))
	}

	// ===== 文件写入：只允许特定路径 =====
	for _, path := range s.config.ReadWritePaths {
		sb.WriteString(seatbeltAllowWrite(path))
	}

	// 临时目录（macOS 上 /tmp → /private/tmp）
	sb.WriteString("(allow file-write* (subpath \"/private/tmp\"))\n")
	sb.WriteString("(allow file-write* (subpath \"/tmp\"))\n")

	// 设备文件写入
	sb.WriteString("(allow file-write* (literal \"/dev/null\"))\n")
	sb.WriteString("(allow file-write* (literal \"/dev/tty\"))\n")
	sb.WriteString("(allow file-write* (literal \"/dev/stderr\"))\n")
	sb.WriteString("(allow file-write* (literal \"/dev/stdout\"))\n")
	sb.WriteString("(allow file-write* (literal \"/dev/stdin\"))\n")
	sb.WriteString("(allow file-write* (subpath \"/dev/fd\"))\n")

	return sb.String()
}

// seatbeltAllowRead 生成读取权限规则（自动区分文件和目录，跳过不存在的路径）
func seatbeltAllowRead(path string) string {
	info, err := os.Lstat(path) // 用 Lstat 避免跟随符号链接
	if err != nil {
		return ""
	}
	if info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Sprintf("(allow file-read* (subpath \"%s\"))\n", path)
	}
	return fmt.Sprintf("(allow file-read* (literal \"%s\"))\n", path)
}

// seatbeltAllowWrite 生成写入权限规则（自动区分文件和目录，跳过不存在的路径）
func seatbeltAllowWrite(path string) string {
	info, err := os.Lstat(path)
	if err != nil {
		return ""
	}
	if info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Sprintf("(allow file-write* (subpath \"%s\"))\n", path)
	}
	return fmt.Sprintf("(allow file-write* (literal \"%s\"))\n", path)
}

// ============================================================================
// Linux bubblewrap (bwrap)
// ============================================================================

// wrapLinux 使用 Linux bubblewrap 包装命令
func (s *OSSandbox) wrapLinux(command string, shell string) (string, []string, error) {
	args := []string{
		"--die-with-parent",
		"--new-session",
	}

	// 只读绑定挂载
	for _, path := range s.config.ReadOnlyPaths {
		if pathExists(path) {
			args = append(args, "--ro-bind", path, path)
		}
	}

	// 读写绑定挂载
	for _, path := range s.config.ReadWritePaths {
		if pathExists(path) {
			args = append(args, "--bind", path, path)
		}
	}

	// 基础系统目录（只读）
	systemDirs := []string{"/usr", "/bin", "/sbin", "/lib", "/lib64", "/etc", "/proc", "/dev"}
	for _, dir := range systemDirs {
		if pathExists(dir) {
			args = append(args, "--ro-bind", dir, dir)
		}
	}

	// /tmp 和 /dev/shm
	args = append(args, "--tmpfs", "/tmp")
	if pathExists("/dev/shm") {
		args = append(args, "--dev", "/dev")
	}

	// 网络隔离
	if !s.config.AllowNetwork {
		args = append(args, "--unshare-net")
	}

	// 执行命令
	args = append(args, shell, "-c", command)

	return "bwrap", args, nil
}

// ============================================================================
// 依赖检查
// ============================================================================

// checkDependencies 检查沙箱依赖是否可用
func (s *OSSandbox) checkDependencies() bool {
	switch s.platform {
	case "darwin":
		// macOS sandbox-exec 是系统内置的
		_, err := exec.LookPath("sandbox-exec")
		return err == nil
	case "linux":
		// 检查 bubblewrap
		_, err := exec.LookPath("bwrap")
		return err == nil
	default:
		return false
	}
}

// pathExists 检查路径是否存在
func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// ============================================================================
// 沙箱状态信息
// ============================================================================

// Status 获取沙箱状态信息
func (s *OSSandbox) Status() string {
	var lines []string

	lines = append(lines, "🛡️  OS 沙箱状态:")
	lines = append(lines, fmt.Sprintf("  平台: %s", s.platform))
	lines = append(lines, fmt.Sprintf("  可用: %v", s.available))
	lines = append(lines, fmt.Sprintf("  启用: %v", s.config.Enabled))
	lines = append(lines, fmt.Sprintf("  网络: %v", s.config.AllowNetwork))

	if !s.available {
		lines = append(lines, fmt.Sprintf("  原因: %s", s.GetUnavailableReason()))
	}

	if s.config.Enabled {
		switch s.platform {
		case "darwin":
			lines = append(lines, "  引擎: sandbox-exec (Apple Seatbelt)")
		case "linux":
			lines = append(lines, "  引擎: bubblewrap (bwrap)")
		}

		lines = append(lines, "  读写路径:")
		for _, p := range s.config.ReadWritePaths {
			lines = append(lines, fmt.Sprintf("    ✅ %s", p))
		}
		lines = append(lines, "  只读路径:")
		for _, p := range s.config.ReadOnlyPaths {
			lines = append(lines, fmt.Sprintf("    📖 %s", p))
		}
		if len(s.config.DenyPaths) > 0 {
			lines = append(lines, "  禁止路径:")
			for _, p := range s.config.DenyPaths {
				lines = append(lines, fmt.Sprintf("    🚫 %s", p))
			}
		}
	}

	return strings.Join(lines, "\n")
}
