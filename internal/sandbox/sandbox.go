package sandbox

import (
	"strings"
)

// ============================================================================
// 基础沙箱 — Bash 命令白名单/黑名单
// ============================================================================

// Decision 沙箱决策
type Decision string

const (
	Allow Decision = "allow" // 允许执行
	Deny  Decision = "deny"  // 拒绝执行
	Ask   Decision = "ask"   // 需要用户确认
)

// CheckResult 检查结果
type CheckResult struct {
	Decision Decision
	Reason   string
}

// 危险命令黑名单 — 这些命令始终需要用户确认
var dangerousCommands = map[string]string{
	"rm":       "删除文件/目录",
	"rmdir":    "删除目录",
	"mkfs":     "格式化文件系统",
	"dd":       "低级磁盘操作",
	"fdisk":    "磁盘分区",
	"format":   "格式化磁盘",
	"shutdown": "关机",
	"reboot":   "重启",
	"halt":     "停机",
	"poweroff": "关机",
	"init":     "系统初始化",
	"kill":     "终止进程",
	"killall":  "终止所有匹配进程",
	"pkill":    "按名称终止进程",
	"chmod":    "修改文件权限",
	"chown":    "修改文件所有者",
	"chgrp":    "修改文件组",
	"mount":    "挂载文件系统",
	"umount":   "卸载文件系统",
	"iptables": "防火墙规则",
	"systemctl": "系统服务管理",
	"service":  "服务管理",
	"crontab":  "定时任务",
	"useradd":  "添加用户",
	"userdel":  "删除用户",
	"passwd":   "修改密码",
	"su":       "切换用户",
	"sudo":     "提权执行",
}

// 危险参数模式 — 这些参数组合需要用户确认
var dangerousPatterns = []struct {
	Command string
	Args    []string
	Reason  string
}{
	{"rm", []string{"-rf", "-r", "--recursive"}, "递归删除"},
	{"rm", []string{"-f", "--force"}, "强制删除"},
	{"git", []string{"push", "--force", "-f"}, "强制推送"},
	{"git", []string{"reset", "--hard"}, "硬重置"},
	{"git", []string{"clean", "-fd"}, "清理未跟踪文件"},
	{"mv", []string{"/"}, "移动根目录"},
	{"cp", []string{"-r", "/"}, "复制根目录"},
}

// 只读安全命令白名单 — 这些命令始终安全
var safeReadOnlyCommands = map[string]bool{
	"ls":       true,
	"cat":      true,
	"head":     true,
	"tail":     true,
	"less":     true,
	"more":     true,
	"grep":     true,
	"rg":       true,
	"find":     true,
	"which":    true,
	"whereis":  true,
	"whoami":   true,
	"pwd":      true,
	"echo":     true,
	"printf":   true,
	"date":     true,
	"cal":      true,
	"wc":       true,
	"sort":     true,
	"uniq":     true,
	"cut":      true,
	"tr":       true,
	"awk":      true,
	"sed":      true, // sed 可以修改文件，但通常用于管道
	"diff":     true,
	"file":     true,
	"stat":     true,
	"du":       true,
	"df":       true,
	"free":     true,
	"top":      true,
	"ps":       true,
	"uname":    true,
	"hostname": true,
	"env":      true,
	"printenv": true,
	"id":       true,
	"groups":   true,
	"tree":     true,
	"realpath": true,
	"basename": true,
	"dirname":  true,
	"md5sum":   true,
	"sha256sum": true,
	"sha1sum":  true,
	"strings":  true,
	"hexdump":  true,
	"od":       true,
	"base64":   true,
	"jq":       true,
	"curl":     true, // 通常用于读取
	"wget":     true, // 通常用于下载
	"ping":     true,
	"dig":      true,
	"nslookup": true,
	"host":     true,
	"git":      true, // git 大部分操作安全，危险操作在 dangerousPatterns 中
	"go":       true,
	"python":   true,
	"python3":  true,
	"node":     true,
	"npm":      true,
	"npx":      true,
	"yarn":     true,
	"pnpm":     true,
	"cargo":    true,
	"rustc":    true,
	"make":     true,
	"cmake":    true,
	"gcc":      true,
	"g++":      true,
	"clang":    true,
	"javac":    true,
	"java":     true,
	"pip":      true,
	"pip3":     true,
	"bundle":   true,
	"gem":      true,
	"docker":   true,
}

// CheckCommand 检查命令是否安全
func CheckCommand(command string) CheckResult {
	// 提取基础命令
	baseCmd := extractBaseCommand(command)
	if baseCmd == "" {
		return CheckResult{Decision: Ask, Reason: "无法解析命令"}
	}

	// 检查危险命令黑名单
	if reason, isDangerous := dangerousCommands[baseCmd]; isDangerous {
		return CheckResult{
			Decision: Ask,
			Reason:   reason,
		}
	}

	// 检查危险参数模式
	for _, pattern := range dangerousPatterns {
		if baseCmd == pattern.Command && containsArgs(command, pattern.Args) {
			return CheckResult{
				Decision: Ask,
				Reason:   pattern.Reason,
			}
		}
	}

	// 检查管道和重定向（在白名单之前，因为重定向可能改变安全命令的行为）
	if containsRedirection(command) {
		return CheckResult{
			Decision: Ask,
			Reason:   "命令包含输出重定向",
		}
	}

	// 检查安全命令白名单
	if safeReadOnlyCommands[baseCmd] {
		return CheckResult{Decision: Allow}
	}

	// 未知命令默认需要确认
	return CheckResult{
		Decision: Ask,
		Reason:   "未知命令",
	}
}

// extractBaseCommand 提取基础命令名
func extractBaseCommand(command string) string {
	command = strings.TrimSpace(command)

	// 跳过环境变量赋值（如 FOO=bar cmd）
	parts := strings.Fields(command)
	for _, part := range parts {
		if strings.Contains(part, "=") && !strings.HasPrefix(part, "-") {
			continue
		}
		// 提取命令名（去掉路径）
		cmd := part
		if idx := strings.LastIndex(cmd, "/"); idx >= 0 {
			cmd = cmd[idx+1:]
		}
		return cmd
	}

	return ""
}

// containsArgs 检查命令是否包含指定参数
func containsArgs(command string, args []string) bool {
	lower := strings.ToLower(command)
	for _, arg := range args {
		if strings.Contains(lower, strings.ToLower(arg)) {
			return true
		}
	}
	return false
}

// containsRedirection 检查命令是否包含输出重定向
func containsRedirection(command string) bool {
	// 简单检查，不处理引号内的情况
	return strings.Contains(command, ">>") ||
		(strings.Contains(command, ">") && !strings.Contains(command, "->"))
}
