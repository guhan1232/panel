//go:build unix

// 平台适配（unix）：独立进程组启动、整组终止与孤儿进程清理。
package mcserver

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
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

// procStartTicksOf 进程启动代次（/proc/<pid>/stat 第 22 字段 starttime，时钟滴答）。
// RUN-08：PID 在系统重启后会复用，但 starttime 每次启动唯一——用于孤儿清理的
// 身份比对，防止 PID 复用导致误杀无关进程。读取失败返回 0（调用方按缺代次处理）。
func procStartTicksOf(pid int) int64 {
	if pid <= 0 {
		return 0
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	// comm 字段可含空格与括号：取最后一个 ')' 之后的部分再分字段
	idx := bytes.LastIndexByte(data, ')')
	if idx < 0 || idx+2 >= len(data) {
		return 0
	}
	fields := strings.Fields(string(data[idx+2:]))
	// ')' 后布局：state ppid pgrp session tty_nr tpgid flags minflt cminflt majflt
	// cmajflt utime stime cutime cstime priority nice num_threads itrealvalue starttime…
	// starttime 是 fields[19]
	if len(fields) < 20 {
		return 0
	}
	v, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil {
		return 0
	}
	return v
}
