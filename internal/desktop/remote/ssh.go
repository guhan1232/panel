//go:build windows

// Package remote —— Windows 桌面客户端的远端访问层：
// SSH 直连（终端）、SFTP/FTP 统一文件系统接口（remoteFS）。
package remote

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"cnb.cool/hanyuxin/panel/internal/desktop/store"
)

const dialTimeout = 15 * time.Second

// DialSSH 建立 SSH 连接；在发送认证凭据之前校验人工确认过的主机指纹。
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
		User:            user,
		Auth:            methods,
		HostKeyCallback: verifySSHHostKey(sv.SSH.HostKey),
		Timeout:         dialTimeout,
	}
	cli, err := ssh.Dial("tcp", net.JoinHostPort(host, fmt.Sprint(port)), cfg)
	if err != nil {
		return nil, err
	}
	return cli, nil
}

// 空指纹绝不自动 TOFU。首次握手只展示待核对的公钥指纹并失败，用户须通过
// 服务器控制台等独立可信渠道核对，在本地管理页显式确认后保存到 SSHConfig。
// 旧 known_hosts.json 没有密钥材料，不作为信任记录迁移。
func verifySSHHostKey(trusted string) ssh.HostKeyCallback {
	return func(hostname string, _ net.Addr, key ssh.PublicKey) error {
		got := ssh.FingerprintSHA256(key)
		if trusted == "" {
			return fmt.Errorf("SSH 主机 %s 尚未受信；指纹 %s。请通过可信渠道核对后在编辑页填写并确认，未发送认证凭据", hostname, got)
		}
		if got != trusted {
			return fmt.Errorf("SSH 主机 %s 指纹变更，拒绝连接（受信 %s，收到 %s）；请核查服务器身份，勿直接替换指纹", hostname, trusted, got)
		}
		return nil
	}
}

// ---- 远端路径工具（SFTP/FTP 共用） ----

// CleanPath 归一化远端路径（统一 / 分隔、折叠重复斜杠）。
func CleanPath(p string) string {
	if p == "" {
		return "/"
	}
	// 远端路径使用 POSIX 分隔符；反斜杠是合法文件名字符，不是 Windows 分隔符。
	out := p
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
