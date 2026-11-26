// Package execx 统一命令执行层：调用点固定二进制与参数（即白名单）、超时控制、审计日志。
// 各模块禁止直接使用 os/exec。
package execx

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"regexp"
	"runtime"
	"time"
)

const maxOutput = 64 * 1024

func truncate(s string) string {
	if len(s) > maxOutput {
		return s[:maxOutput] + "\n...[输出已截断]"
	}
	return s
}

// limitedWriter 只保留前 maxOutput 字节，超出部分丢弃并计数——
// 防止长时间命令（如 tcpdump、日志跟踪）把内存吃满（GOMEMLIMIT 64MiB）。
type limitedWriter struct {
	buf    bytes.Buffer
	exceed int64
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	n := len(p)
	room := maxOutput - w.buf.Len()
	if room > 0 {
		if room > len(p) {
			room = len(p)
		}
		w.buf.Write(p[:room])
	}
	w.exceed += int64(n - room)
	return n, nil // 恒报成功：写入器不阻塞命令执行
}

func (w *limitedWriter) String() string {
	s := w.buf.String()
	if w.exceed > 0 {
		s += fmt.Sprintf("\n...[输出超限，已丢弃 %d 字节]", w.exceed)
	}
	return s
}

// cmdSecretRe 命令行中的口令/密钥参数（日志落盘前掩码，复用 B1 的脱敏思路）。
var cmdSecretRe = regexp.MustCompile(
	`(?i)((?:--?(?:password|passwd|passphrase|secret|token|api[_-]?key|private[_-]?key)[= ]|MYSQL_PWD=|PGPASSWORD=|REDISPASSWORD=)\S*)`)

// maskCmdline 命令行与输出日志脱敏：口令/密钥参数打码。
func maskCmdline(s string) string {
	return cmdSecretRe.ReplaceAllString(s, "$1***")
}

// RunContext 执行单个命令，返回合并输出、退出码与错误；ctx 控制超时/取消。
// 输出经有限写入器（64KB 上限）；超时按进程组整组终止（含派生子进程）。
func RunContext(ctx context.Context, caller string, name string, args ...string) (string, int, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	setPgid(cmd) // 平台相关：unix 以独立进程组启动，超时时整组终止
	cmd.WaitDelay = 5 * time.Second
	var w limitedWriter
	cmd.Stdout = &w
	cmd.Stderr = &w

	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	}
	out := truncate(w.String())
	cmdline := maskCmdline(name+" "+fmt.Sprint(args))

	switch {
	case ctx.Err() != nil:
		slog.Warn("命令被终止/超时", "caller", caller, "cmd", cmdline, "reason", ctx.Err())
		return out, code, ctx.Err()
	case err != nil:
		slog.Warn("命令执行失败", "caller", caller, "cmd", cmdline, "exit", code, "output", maskCmdline(out))
	default:
		slog.Info("命令执行", "caller", caller, "cmd", cmdline)
	}
	return out, code, err
}

// Run 带超时的命令执行。
func Run(caller string, timeout time.Duration, name string, args ...string) (string, int, error) {
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return RunContext(ctx, caller, name, args...)
}

// RunShellContext 以 shell 执行脚本（仅限计划任务等受控内部调用方）。
func RunShellContext(ctx context.Context, caller, script string) (string, int, error) {
	if runtime.GOOS == "windows" {
		return RunContext(ctx, caller, "cmd", "/c", script)
	}
	return RunContext(ctx, caller, "/bin/bash", "-c", script)
}

// RunShell 带超时的 shell 执行。
func RunShell(caller string, timeout time.Duration, script string) (string, int, error) {
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return RunShellContext(ctx, caller, script)
}
