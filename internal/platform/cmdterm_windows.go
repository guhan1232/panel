//go:build windows

package platform

import "errors"

// StartCommandTerminal Windows 占位实现（虚拟化控制台仅限 Linux 宿主机使用；
// 本地 Windows 构建通过编译即可，运行时会返回错误）。
func StartCommandTerminal(cols, rows uint16, name string, args ...string) (*Terminal, error) {
	return nil, errors.New("虚拟化控制台仅支持 Linux/macOS 部署环境")
}