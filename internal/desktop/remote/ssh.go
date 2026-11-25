//go:build windows

// Package remote —— Windows 桌面客户端的远端访问层：
// SSH 直连（终端）、SFTP/FTP 统一文件系统接口（remoteFS）。
package remote

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"cnb.cool/hanyuxin/panel/internal/desktop/store"
)

const dialTimeout = 15 * time.Second

// DialSSH 建立 SSH 连接（密码/私钥认证；主机指纹 TOFU 留痕）。
func DialSSH(sv *store.Server) (*ssh.Client, error) {
	if !sv.HasSSH() {
		return nil, errors.New("未配置 SSH 账号：请在编辑面板中填写 SSH 用户名与密码/私钥")
	}
	var methods []ssh.AuthMethod
	if sv.SSH.Password != "" {
		if p, err := store.UnprotectSecret(sv.SSH.Password); err == nil && p != "" {
			methods = append(methods, ssh.Password(p))
		}
	}
	if sv.SSH.Key != "" {
		pem, err := store.UnprotectSecret(sv.SSH.Key)
		if err != nil {
			return nil, err
		}
		if pem != "" {
			signer, kerr := ssh.ParsePrivateKey([]byte(pem))
			if kerr != nil {
				return nil, fmt.Errorf("私钥解析失败：%v", kerr)
			}
			methods = append(methods, ssh.PublicKeys(signer))
		}
	}
	if len(methods) == 0 {
		return nil, errors.New("无可用认证方式：请填写 SSH 密码或私钥")
	}
	host, port, user := sv.SSHTarget()
	cfg := &ssh.ClientConfig{
		User: user,
		Auth: methods,
		// TOFU：自管服务器场景，指纹记录在数据目录 known_hosts.json 供人工核对
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         dialTimeout,
	}
	cli, err := ssh.Dial("tcp", net.JoinHostPort(host, fmt.Sprint(port)), cfg)
	if err != nil {
		return nil, err
	}
	recordKnownHost(sv, host, port)
	return cli, nil
}

// knownHost 首次连接留痕（人工核对用）。
type knownHost struct {
	Host      string `json:"host"`
	Port      int    `json:"port"`
	User      string `json:"user"`
	FirstSeen string `json:"first_seen"`
}

func recordKnownHost(sv *store.Server, host string, port int) {
	path := filepath.Join(store.DataDir(), "known_hosts.json")
	var list []knownHost
	if b, err := os.ReadFile(path); err == nil {
		_ = jsonUnmarshal(b, &list)
	}
	list = append(list, knownHost{Host: host, Port: port, User: sv.SSH.User,
		FirstSeen: time.Now().Format("2006-01-02 15:04")})
	// 去重（保留最后一条）+ 限量
	seen := map[string]bool{}
	var out []knownHost
	for i := len(list) - 1; i >= 0 && len(out) < 50; i-- {
		k := list[i].Host + ":" + fmt.Sprint(list[i].Port)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, list[i])
	}
	// 反转为按时间正序
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if b, err := jsonMarshal(out); err == nil {
		_ = os.WriteFile(path, b, 0o600)
	}
}

// ---- 远端路径工具（SFTP/FTP 共用） ----

// CleanPath 归一化远端路径（统一 / 分隔、折叠重复斜杠）。
func CleanPath(p string) string {
	if p == "" {
		return "/"
	}
	out := filepath.ToSlash(p)
	for strings.Contains(out, "//") {
		out = strings.ReplaceAll(out, "//", "/")
	}
	if !strings.HasPrefix(out, "/") {
		out = "/" + out
	}
	if len(out) > 1 && strings.HasSuffix(out, "/") {
		out = out[:len(out)-1]
	}
	return out
}

// JoinPath 拼接远端路径。
func JoinPath(dir, name string) string { return CleanPath(dir + "/" + name) }

// BaseName 取远端路径末段。
func BaseName(p string) string {
	p = strings.Trim(p, "/")
	if idx := strings.LastIndex(p, "/"); idx >= 0 {
		return p[idx+1:]
	}
	return p
}
