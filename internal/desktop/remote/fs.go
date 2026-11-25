//go:build windows

// fs.go —— 统一远端文件系统接口（SFTP / FTP 两套实现）。
package remote

import (
	"encoding/json"
	"io"

	"cnb.cool/hanyuxin/panel/internal/desktop/store"
)

// OpenFS 按模式打开远端文件系统：mode = sftp | ftp。
func OpenFS(sv *store.Server, mode string) (FS, error) {
	if mode == "ftp" {
		return OpenFTP(sv)
	}
	return OpenSFTP(sv)
}

// FileEntry 归一化文件条目。
type FileEntry struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	IsDir   bool   `json:"is_dir"`
	Mode    string `json:"mode"`
	ModTime string `json:"mtime"`
}

// FS 统一远端文件操作。
type FS interface {
	List(path string) ([]FileEntry, error)
	Mkdir(path string) error
	Remove(path string, isDir bool) error
	Rename(oldPath, newPath string) error
	Download(path string, w io.Writer) error
	Upload(path string, r io.Reader, size int64) error
	Close()
}

func jsonUnmarshal(b []byte, v interface{}) error { return json.Unmarshal(b, v) }
func jsonMarshal(v interface{}) ([]byte, error)   { return json.Marshal(v) }
