// Package keyref SSH 私钥材料统一解析：支持三种来源——
// PEM 原文、http(s) 私钥链接、面板所在机文件路径（含 ~ 展开）。
// 收藏主机 / 快速连接 / 节点 SSH 安装共用：链接与路径在保存或连接时
// 即解析为 PEM，之后走原有加密落库与签名流程，无感知差异。
package keyref

import (
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// maxKeyBytes 私钥体积上限（64KB）：远大于任何合法 SSH 私钥，防误拉大文件。
const maxKeyBytes = 64 << 10

// fetchClient 限制超时与重定向次数，防止链接拖垮保存/连接流程。
var fetchClient = &http.Client{
	Timeout: 10 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("私钥链接重定向次数过多")
		}
		return nil
	},
}

// ResolveKeyMaterial 把用户输入的私钥材料统一解析为 PEM 原文：
//  1. 已是 PEM（-----BEGIN ... PRIVATE KEY-----）→ 校验后原样返回；
//  2. http(s):// 链接 → 下载内容并校验为私钥 PEM；
//  3. / 或 ~ 开头的路径 → 读取面板所在机文件并校验；
//  4. 其余内容原样返回，由 SSH 签名层给出具体解析错误。
func ResolveKeyMaterial(ref string) (string, error) {
	s := strings.TrimSpace(ref)
	if s == "" {
		return "", nil
	}
	if strings.Contains(s, "-----BEGIN") {
		if !strings.Contains(s, "PRIVATE KEY") {
			return "", errors.New("内容是 PEM 但不含私钥：请粘贴私钥本身，而非公钥或证书")
		}
		return validatePEM([]byte(s))
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		return fetchKey(s)
	}
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~") || isWindowsPath(s) {
		return readKeyFile(s)
	}
	return s, nil
}

// isWindowsPath 识别盘符路径（C:\… 或 C:/…），面板跑在 Windows 上时同样可填本机路径。
func isWindowsPath(s string) bool {
	if len(s) < 3 {
		return false
	}
	c := s[0]
	if (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') {
		return false
	}
	return s[1] == ':' && (s[2] == '\\' || s[2] == '/')
}

// fetchKey 从链接下载私钥并校验。
func fetchKey(url string) (string, error) {
	resp, err := fetchClient.Get(url)
	if err != nil {
		return "", fmt.Errorf("私钥链接下载失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("私钥链接返回 %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxKeyBytes+1))
	if err != nil {
		return "", fmt.Errorf("私钥链接读取失败: %w", err)
	}
	if len(b) > maxKeyBytes {
		return "", errors.New("私钥链接内容超过 64KB，疑似不是私钥")
	}
	return validatePEM(b)
}

// readKeyFile 读取面板所在机上的私钥文件（~ 展开为运行用户主目录）。
func readKeyFile(path string) (string, error) {
	p := path
	if strings.HasPrefix(p, "~") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("无法定位用户主目录: %w", err)
		}
		p = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/"))
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", fmt.Errorf("读取私钥文件失败: %w", err)
	}
	return validatePEM(b)
}

// validatePEM 确认内容是可识别的私钥 PEM（OpenSSH/PKCS#1/PKCS#8/EC，加密与否均可）。
func validatePEM(b []byte) (string, error) {
	s := strings.TrimSpace(string(b))
	block, _ := pem.Decode([]byte(s))
	if block == nil || !strings.Contains(block.Type, "PRIVATE KEY") {
		return "", errors.New("内容不是有效的 SSH 私钥（未找到 PRIVATE KEY 块）")
	}
	return s, nil
}