//go:build !(linux || darwin)

package traffic

import "os"

// fileInode Windows 无 POSIX inode：恒 0，轮转判定退化为文件大小回退检测。
func fileInode(fi os.FileInfo) uint64 { return 0 }
