//go:build unix

// 平台适配（unix）：独立进程组启动、整组终止与孤儿进程清理。
package mcserver

import (
	"os/exec"
	"syscall"
)

// procSysAttr unix 以独立进程组启动（stop 时整组终止，含 JVM 派生进程）。
func procSysAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true}
}

// killProcGroup 整组 SIGKILL。
func killProcGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		return syscall.Kill(cmd.Process.Pid, syscall.SIGKILL)
	}
	return nil
}

// pidAlive 探测进程是否存活（signal 0）。
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return syscall.Kill(pid, syscall.Signal(0)) == nil
}

// killOrphanPid 清理上次面板运行遗留的实例进程（整组）。
func killOrphanPid(pid int) error {
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil {
		return syscall.Kill(pid, syscall.SIGKILL)
	}
	return nil
}
