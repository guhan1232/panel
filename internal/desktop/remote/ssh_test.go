//go:build windows

// ssh_e2e_test.go —— 进程内 SSH+SFTP 服务器集成测试：
// 验证 DialSSH 认证成功/失败、SFTP List/Mkdir/Upload/Download/Rename/Remove 全链路。
package remote

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pkg/sftp"
	gossh "golang.org/x/crypto/ssh"

	"cnb.cool/hanyuxin/panel/internal/desktop/store"
)

// fakeSSHServer 最小 SSH 服务端：密码认证 + sftp 子系统（OS 文件系统，测试传绝对路径）。
func fakeSSHServer(t *testing.T) (addr, fingerprint string, auth *atomic.Int32, closeFn func()) {
	auth = &atomic.Int32{}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := gossh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &gossh.ServerConfig{
		PasswordCallback: func(conn gossh.ConnMetadata, password []byte) (*gossh.Permissions, error) {
			auth.Add(1)
			if conn.User() == "tester" && string(password) == "secret" {
				return &gossh.Permissions{}, nil
			}
			return nil, errPermissionDenied
		},
	}
	cfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				close(done)
				return
			}
			go handleSSHConn(conn, cfg)
		}
	}()
	return ln.Addr().String(), gossh.FingerprintSHA256(signer.PublicKey()), auth, func() { ln.Close(); <-done }
}

var errPermissionDenied = &testErr{"permission denied"}

type testErr struct{ msg string }

func (e *testErr) Error() string { return e.msg }

func handleSSHConn(conn net.Conn, cfg *gossh.ServerConfig) {
	defer conn.Close()
	sconn, chans, reqs, err := gossh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	defer sconn.Close()
	go gossh.DiscardRequests(reqs)
	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			newChan.Reject(gossh.UnknownChannelType, "unsupported")
			continue
		}
		ch, chReqs, err := newChan.Accept()
		if err != nil {
			continue
		}
		for req := range chReqs {
			switch {
			case req.Type == "subsystem" && strings.Contains(string(req.Payload), "sftp"):
				req.Reply(true, nil)
				srv, err := sftp.NewServer(&chFile{ch})
				if err == nil {
					_ = srv.Serve()
				}
				return
			case req.Type == "pty-req":
				req.Reply(true, nil)
			case req.Type == "shell":
				req.Reply(true, nil)
			default:
				if req.WantReply {
					req.Reply(false, nil)
				}
			}
		}
	}
}

// chFile 把 ssh.Channel 适配为 io.ReadWriteCloser。
type chFile struct{ ch gossh.Channel }

func (c *chFile) Read(p []byte) (int, error)  { return c.ch.Read(p) }
func (c *chFile) Write(p []byte) (int, error) { return c.ch.Write(p) }
func (c *chFile) Close() error                { return c.ch.Close() }

func testServer(host string, port int, pass string) *store.Server {
	enc, err := store.ProtectSecret(pass)
	if err != nil {
		panic(err)
	}
	return &store.Server{
		ID: "t1", Name: "测试", Host: "https://127.0.0.1",
		SSH: store.SSHConfig{Host: host, Port: port, User: "tester", Password: enc},
	}
}

func TestSFTPE2E(t *testing.T) {
	root := filepath.ToSlash(t.TempDir())
	addr, pin, _, closeFn := fakeSSHServer(t)
	defer closeFn()
	host, portStr, _ := net.SplitHostPort(addr)
	port, _ := net.LookupPort("tcp", portStr)

	sv := testServer(host, port, "secret")
	sv.SSH.HostKey = pin
	fs, err := OpenFS(sv, "sftp")
	if err != nil {
		t.Fatalf("open sftp: %v", err)
	}
	defer fs.Close()

	// mkdir + list
	if err := fs.Mkdir(root + "/sub"); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	entries, err := fs.List(root)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(entries) != 1 || entries[0].Name != "sub" || !entries[0].IsDir {
		t.Fatalf("unexpected list: %+v", entries)
	}

	// upload + download
	content := []byte("寒语馨面板 SSH/SFTP 测试内容 12345")
	if err := fs.Upload(root+"/sub/hello.txt", strings.NewReader(string(content)), int64(len(content))); err != nil {
		t.Fatalf("upload: %v", err)
	}
	var buf strings.Builder
	if err := fs.Download(root+"/sub/hello.txt", &buf); err != nil {
		t.Fatalf("download: %v", err)
	}
	if buf.String() != string(content) {
		t.Fatal("content mismatch")
	}

	// rename + verify
	if err := fs.Rename(root+"/sub/hello.txt", root+"/sub/renamed.txt"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	entries, _ = fs.List(root + "/sub")
	if len(entries) != 1 || entries[0].Name != "renamed.txt" {
		t.Fatalf("rename verify failed: %+v", entries)
	}

	// remove file + dir（递归）
	if err := fs.Remove(root+"/sub/renamed.txt", false); err != nil {
		t.Fatalf("rm file: %v", err)
	}
	if err := fs.Remove(root+"/sub", true); err != nil {
		t.Fatalf("rm dir: %v", err)
	}
	entries, _ = fs.List(root)
	if len(entries) != 0 {
		t.Fatalf("dir not empty: %+v", entries)
	}
}

func TestSSHAuthFailure(t *testing.T) {
	addr, pin, auth, closeFn := fakeSSHServer(t)
	defer closeFn()
	host, portStr, _ := net.SplitHostPort(addr)
	port, _ := net.LookupPort("tcp", portStr)
	sv := testServer(host, port, "wrongpass")
	sv.SSH.HostKey = pin
	if _, err := DialSSH(sv); err == nil {
		t.Fatal("expected auth failure")
	}
	if auth.Load() != 1 {
		t.Fatal("trusted server did not reach authentication")
	}
}

func TestSSHHostKeyBeforeCredentials(t *testing.T) {
	addr, pin, auth, closeFn := fakeSSHServer(t)
	defer closeFn()
	host, portStr, _ := net.SplitHostPort(addr)
	port, _ := net.LookupPort("tcp", portStr)
	sv := testServer(host, port, "secret")
	if _, err := DialSSH(sv); err == nil || !strings.Contains(err.Error(), pin) {
		t.Fatalf("first contact must reject and show fingerprint: %v", err)
	}
	if auth.Load() != 0 {
		t.Fatal("credentials sent before trust")
	}
	sv.SSH.HostKey = pin
	cli, err := DialSSH(sv)
	if err != nil {
		t.Fatal(err)
	}
	cli.Close()
	if auth.Load() != 1 {
		t.Fatal("trusted server not authenticated")
	}

	changedAddr, changedPin, changedAuth, changedClose := fakeSSHServer(t)
	defer changedClose()
	host, portStr, _ = net.SplitHostPort(changedAddr)
	port, _ = net.LookupPort("tcp", portStr)
	sv.SSH.Host, sv.SSH.Port = host, port // same configured pin, different presented host key
	if _, err := DialSSH(sv); err == nil || !strings.Contains(err.Error(), "指纹变更") || !strings.Contains(err.Error(), changedPin) {
		t.Fatalf("changed key not rejected: %v", err)
	}
	if changedAuth.Load() != 0 {
		t.Fatal("changed-key server received credentials")
	}
}

func TestPathUtils(t *testing.T) {
	cases := [][2]string{
		{"", "/"},
		{"a//b///c", "/a/b/c"},
		{"a/b/", "/a/b"},
		{"/x/y", "/x/y"},
		{`/x/a\b'"<tag>&`, `/x/a\b'"<tag>&`},
	}
	for _, c := range cases {
		if got := CleanPath(c[0]); got != c[1] {
			t.Fatalf("CleanPath(%q) = %q, want %q", c[0], got, c[1])
		}
	}
	if got := JoinPath("/a", "b"); got != "/a/b" {
		t.Fatalf("JoinPath = %q", got)
	}
	if got := BaseName("/a/b/c.txt"); got != "c.txt" {
		t.Fatalf("BaseName = %q", got)
	}
}
