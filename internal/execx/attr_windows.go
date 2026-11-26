//go:build windows

package execx

import "os/exec"

// setPgid Windows 无进程组概念，保持默认行为（超时终止直接子进程）。
func setPgid(cmd *exec.Cmd) {}
