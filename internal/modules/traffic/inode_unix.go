//go:build linux || darwin

package traffic

import (
	"os"
	"syscall"
)

// fileInode 返回文件 inode（Linux/macOS），用于精确判定日志轮转（logrotate rename）。
func fileInode(fi os.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Ino)
	}
	return 0
}
