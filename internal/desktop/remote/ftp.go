//go:build windows

// ftp.go —— FTP 实现（jlaffaye/ftp，被动模式；明文协议，FTPS 后续支持）。
package remote

import (
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/jlaffaye/ftp"

	"cnb.cool/hanyuxin/panel/internal/desktop/store"
)

const ftpTimeout = 20 * time.Second

// ftpFS remoteFS 的 FTP 实现。
type ftpFS struct{ cli *ftp.ServerConn }

// OpenFTP 建立 FTP 连接。
func OpenFTP(sv *store.Server) (FS, error) {
	host, port, user := sv.FTPTarget()
	var pass string
	if sv.FTP.Password != "" {
		p, err := store.UnprotectSecret(sv.FTP.Password)
		if err != nil {
			return nil, err
		}
		pass = p
	}
	addr := host + ":" + strconv.Itoa(port)
	cli, err := ftp.Dial(addr, ftp.DialWithTimeout(ftpTimeout))
	if err != nil {
		return nil, fmt.Errorf("FTP 连接失败：%v", err)
	}
	if err := cli.Login(user, pass); err != nil {
		cli.Quit()
		return nil, fmt.Errorf("FTP 登录失败：%v（用户 %s@%s）", err, user, addr)
	}
	return &ftpFS{cli: cli}, nil
}

func (f *ftpFS) List(path string) ([]FileEntry, error) {
	entries, err := f.cli.List(CleanPath(path))
	if err != nil {
		return nil, err
	}
	out := make([]FileEntry, 0, len(entries))
	for _, e := range entries {
		if e.Name == "." || e.Name == ".." {
			continue
		}
		out = append(out, FileEntry{
			Name:    e.Name,
			Size:    int64(e.Size),
			IsDir:   e.Type == ftp.EntryTypeFolder,
			Mode:    ftpModeString(e),
			ModTime: e.Time.Local().Format("2006-01-02 15:04"),
		})
	}
	return out, nil
}

func (f *ftpFS) Mkdir(path string) error { return f.cli.MakeDir(CleanPath(path)) }

func (f *ftpFS) Remove(path string, isDir bool) error {
	p := CleanPath(path)
	if !isDir {
		return f.cli.Delete(p)
	}
	// FTP 无递归删除：先清空子项再删目录
	entries, err := f.cli.List(p)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name == "." || e.Name == ".." {
			continue
		}
		if err := f.Remove(JoinPath(p, e.Name), e.Type == ftp.EntryTypeFolder); err != nil {
			return err
		}
	}
	return f.cli.RemoveDir(p)
}

func (f *ftpFS) Rename(oldPath, newPath string) error {
	return f.cli.Rename(CleanPath(oldPath), CleanPath(newPath))
}

func (f *ftpFS) Download(path string, w io.Writer) error {
	resp, err := f.cli.Retr(CleanPath(path))
	if err != nil {
		return err
	}
	defer resp.Close()
	_, err = io.Copy(w, resp)
	return err
}

func (f *ftpFS) Upload(path string, r io.Reader, size int64) error {
	_ = f.cli.Delete(CleanPath(path)) // STOR 本身覆盖，删除仅为防御行为差异
	return f.cli.Stor(CleanPath(path), r)
}

func (f *ftpFS) Close() { _ = f.cli.Quit() }

func ftpModeString(e *ftp.Entry) string {
	switch e.Type {
	case ftp.EntryTypeFolder:
		return "drwxr-xr-x"
	case ftp.EntryTypeLink:
		return "lrwxrwxrwx"
	default:
		return "-rw-r--r--"
	}
}
