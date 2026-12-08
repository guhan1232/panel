//go:build !unix

// 平台适配（windows，仅保证编译；面板部署目标为 Linux）。
package mcserver

import (
	"os"
	"os/exec"
	"syscall"
)

// procSysAttr windows 无进程组，返回 nil。
func procSysAttr() *syscall.SysProcAttr { return nil }

// killProcGroup windows 直接终止进程。
func killProcGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}

// pidAlive 探测进程是否存活。
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscall.Signal(0)) == nil
}

// killOrphanPid 清理遗留进程。
func killOrphanPid(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}
// procStartTicksOf 进程启动代次：windows 平台不支持 /proc，返回 0——
// CleanupOrphans 对缺代次记录采取保守策略（不终止、只清记录并告警）。
func procStartTicksOf(pid int) int64 { return 0 }
