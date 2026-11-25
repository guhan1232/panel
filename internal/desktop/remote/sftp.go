//go:build windows

// sftp.go —— SFTP 实现（独立 SSH 连接上的 sftp 子系统）。
package remote

import (
	"fmt"
	"io"
	"sync"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"cnb.cool/hanyuxin/panel/internal/desktop/store"
)

// sftpFS remoteFS 的 SFTP 实现。
type sftpFS struct {
	cli  *ssh.Client
	sftp *sftp.Client
	mu   sync.Mutex
}

// OpenSFTP 建立连接并挂载 SFTP 客户端。
func OpenSFTP(sv *store.Server) (FS, error) {
	cli, err := DialSSH(sv)
	if err != nil {
		return nil, err
	}
	sftpCli, err := sftp.NewClient(cli)
	if err != nil {
		cli.Close()
		return nil, fmt.Errorf("SFTP 子系统不可用：%v（服务器未开启 sftp 子系统？）", err)
	}
	return &sftpFS{cli: cli, sftp: sftpCli}, nil
}

func (f *sftpFS) List(path string) ([]FileEntry, error) {
	infos, err := f.sftp.ReadDir(CleanPath(path))
	if err != nil {
		return nil, err
	}
	out := make([]FileEntry, 0, len(infos))
	for _, fi := range infos {
		out = append(out, FileEntry{
			Name:    fi.Name(),
			Size:    fi.Size(),
			IsDir:   fi.IsDir(),
			Mode:    fi.Mode().String(),
			ModTime: fi.ModTime().Local().Format("2006-01-02 15:04"),
		})
	}
	return out, nil
}

func (f *sftpFS) Mkdir(path string) error { return f.sftp.Mkdir(CleanPath(path)) }

func (f *sftpFS) Remove(path string, isDir bool) error {
	p := CleanPath(path)
	if !isDir {
		return f.sftp.Remove(p)
	}
	// 递归删除：先清空子项再删目录
	infos, err := f.sftp.ReadDir(p)
	if err != nil {
		return err
	}
	for _, fi := range infos {
		if err := f.Remove(JoinPath(p, fi.Name()), fi.IsDir()); err != nil {
			return err
		}
	}
	return f.sftp.RemoveDirectory(p)
}

func (f *sftpFS) Rename(oldPath, newPath string) error {
	return f.sftp.Rename(CleanPath(oldPath), CleanPath(newPath))
}

func (f *sftpFS) Download(path string, w io.Writer) error {
	src, err := f.sftp.Open(CleanPath(path))
	if err != nil {
		return err
	}
	defer src.Close()
	_, err = io.Copy(w, src)
	return err
}

func (f *sftpFS) Upload(path string, r io.Reader, size int64) error {
	dst, err := f.sftp.Create(CleanPath(path))
	if err != nil {
		return err
	}
	defer dst.Close()
	_, err = io.Copy(dst, r)
	return err
}

func (f *sftpFS) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = f.sftp.Close()
	_ = f.cli.Close()
}
