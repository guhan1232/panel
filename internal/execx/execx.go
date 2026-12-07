// Package execx 统一命令执行层：调用点固定二进制与参数（即白名单）、超时控制、审计日志。
// 各模块禁止直接使用 os/exec。
package execx

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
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
// N11：补充 -p 值（mysql/docker login）与 --data 形态；并修复旧替换式 $1*** 把值
// 保留在 $1 内（命令行里口令仍然明文落盘）的问题。
var cmdSecretRe = regexp.MustCompile(
	`(?i)--?(?:password|passwd|passphrase|secret|token|api[_-]?key|private[_-]?key|data(?:-raw|-binary|-urlencode)?|form)(?:[= ][^\s]*)?|MYSQL_PWD=[^\s]*|PGPASSWORD=[^\s]*|REDIS_PASSWORD=[^\s]*|-p(?:[ ]?[^\s:]+)(?:\s|$)`)

// maskCmdline 命令行与输出日志脱敏：口令/密钥参数打码（仅保留 flag，值不落盘）。
func maskCmdline(s string) string {
	return cmdSecretRe.ReplaceAllStringFunc(s, maskSecretToken)
}

func maskSecretToken(m string) string {
	// 空格分隔形态优先判定（--flag value）：值内也可能含 '='，先找空格才能把整段值隐藏
	if i := strings.IndexByte(m, ' '); i >= 0 && i+1 < len(m) {
		return m[:i+1] + "***"
	}
	// --flag=value / MYSQL_PWD=v：保留 flag，值打码
	if i := strings.IndexByte(m, '='); i >= 0 && i+1 < len(m) {
		return m[:i+1] + "***"
	}
	if strings.HasPrefix(m, "-p") && len(m) > 2 {
		return "-p***"
	}
	return m // 仅 flag 自身（无值）原样保留
}

// RunContext 执行单个命令，返回合并输出、退出码与错误；ctx 控制超时/取消。
// 输出经有限写入器（64KB 上限）；超时按进程组整组终止（含派生子进程）。
func RunContext(ctx context.Context, caller string, name string, args ...string) (string, int, error) {
	return runContext(ctx, caller, name, args, "")
}

// runContext 内部执行核心：stdin 非空时经管道传入（口令等敏感数据不进命令行参数、
// 不落命令行日志；输出日志本身仍走 maskCmdline 脱敏）。
func runContext(ctx context.Context, caller, name string, args []string, stdin string) (string, int, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	setPgid(cmd) // 平台相关：unix 以独立进程组启动，超时时整组终止
	cmd.WaitDelay = 5 * time.Second
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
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

// RunToFile 带超时的命令执行，stdout/stderr 直接写入文件（不经 64KB 内存上限，
// N10：全量日志导出/软件清单等大输出场景）。返回退出码与错误；命令行日志仍脱敏。
func RunToFile(caller string, timeout time.Duration, path, name string, args ...string) (int, error) {
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	setPgid(cmd) // 平台相关：unix 以独立进程组启动，超时时整组终止
	cmd.WaitDelay = 5 * time.Second
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	cmd.Stdout = f
	cmd.Stderr = f
	err = cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	}
	slog.Info("命令执行（输出落盘）", "caller", caller, "cmd", maskCmdline(name+" "+fmt.Sprint(args)), "out", path)
	if ctx.Err() != nil {
		return code, ctx.Err()
	}
	return code, err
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

// RunStdin 带超时与标准输入的命令执行：stdin 经管道传入，口令等敏感数据
// 不进命令行参数、不落日志（如 chpasswd 改密码）。stdin 为空时等价 Run。
func RunStdin(caller string, timeout time.Duration, stdin string, name string, args ...string) (string, int, error) {
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return runContext(ctx, caller, name, args, stdin)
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