//go:build !windows

package execx

import (
	"os/exec"
	"syscall"
)

// setPgid 以独立进程组启动子进程，并在 ctx 超时/取消时整组 SIGKILL——
// 直接子进程派生的孙进程（脚本内再起的命令）也会被一并终止。
func setPgid(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if pgid, err := syscall.Getpgid(cmd.Process.Pid); err == nil && pgid > 0 {
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		}
		return cmd.Process.Kill()
	}
}
