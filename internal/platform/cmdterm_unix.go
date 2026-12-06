//go:build linux || darwin

package platform

import (
	"os/exec"

	"github.com/creack/pty"
)

// StartCommandTerminal 以固定 argv 启动任意命令的 PTY 会话（虚拟化文本控制台用：
// lxc-console / virsh console / incus console）。argv 由引擎白名单生成，不经 shell。
func StartCommandTerminal(cols, rows uint16, name string, args ...string) (*Terminal, error) {
	cmd := exec.Command(name, args...)
	tty, err := pty.Start(cmd)
	if err != nil {
		return nil, err
	}
	_ = pty.Setsize(tty, &pty.Winsize{Rows: rows, Cols: cols})
	return &Terminal{cmd: cmd, tty: tty}, nil
}