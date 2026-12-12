//go:build linux || darwin

package platform

import (
	"os"
	"os/exec"

	"github.com/creack/pty"
)

// StartAgentTerminal 节点 Agent 终端：以 PTY 启动交互 shell（NET-OPT B3）。
// 此前 agent 用 StdinPipe/StdoutPipe 起子进程，无 TTY、无法传窗口大小，
// 交互程序（vim/top/颜色输出）行为异常。窗口尺寸由面板 term_open 下发。
func StartAgentTerminal(cols, rows uint16) (*Terminal, error) {
	if cols == 0 {
		cols = 80
	}
	if rows == 0 {
		rows = 24
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		if _, err := os.Stat("/bin/bash"); err == nil {
			shell = "/bin/bash"
		} else {
			shell = "/bin/sh"
		}
	}
	cmd := exec.Command(shell, "-i")
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	tty, err := pty.Start(cmd)
	if err != nil {
		return nil, err
	}
	_ = pty.Setsize(tty, &pty.Winsize{Rows: rows, Cols: cols})
	return &Terminal{cmd: cmd, tty: tty}, nil
}
