// 证书多格式下载（用户需求 2026-12-08）：托管证书库的证书支持 PEM/KEY/CRT/PFX/ZIP
// 五种格式自动转换下载。PFX（PKCS#12，Windows/IIS 用）用 x/crypto/pkcs12 纯 Go
// 生成，不依赖系统 openssl；ZIP 打包证书+私钥+格式说明，供迁移到其他服务器。
package cert

import (
	"archive/zip"
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"software.sslmate.com/src/go-pkcs12"

	"cnb.cool/hanyuxin/panel/internal/core"
)

const zipReadme = `寒语馨面板 SSL 证书导出
========================

fullchain.pem  完整证书链（Nginx / Caddy / HAProxy 使用）
privkey.pem    私钥（与证书同目录保存，请勿泄露）
meta.json      证书元数据（签发来源/时间/域名）

Nginx 配置示例：
  ssl_certificate     /path/fullchain.pem;
  ssl_certificate_key /path/privkey.pem;
`

// download POST /api/certs/:domain/download
// body: {"format": "pem|key|crt|pfx|zip", "password": "pfx 导出密码（仅 pfx 需要）"}
// 返回文件流（Content-Disposition attachment），前端以 blob 保存。
func (m *Module) download(c *gin.Context) {
	domain := c.Param("domain")
	dir := filepath.Join(m.certsDir(), filepath.Clean("/"+domain))
	if dir == m.certsDir() || !strings.HasPrefix(dir, m.certsDir()) {
		core.Err(c, 400, "非法证书名")
		return
	}
	var req struct {
		Format   string `json:"format" binding:"required"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	certPEM, err := os.ReadFile(filepath.Join(dir, "fullchain.pem"))
	if err != nil {
		core.Err(c, 404, "证书不存在")
		return
	}
	keyPEM, err := os.ReadFile(filepath.Join(dir, "privkey.pem"))
	if err != nil {
		core.Err(c, 404, "私钥不存在")
		return
	}
	block, _ := pem.Decode(certPEM)
	if block == nil || block.Type != "CERTIFICATE" {
		core.Err(c, 500, "证书解析失败")
		return
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		core.Err(c, 500, "证书解析失败: "+err.Error())
		return
	}
	safeName := strings.NewReplacer("*", "_", "/", "_", "\\", "_", ":", "_").Replace(domain)
	attachment := func(ext, mime string, data []byte) {
		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", safeName+"."+ext))
		c.Data(http.StatusOK, mime, data)
	}
	switch strings.ToLower(strings.TrimSpace(req.Format)) {
	case "pem": // 完整证书链（Nginx/Caddy/HAProxy）
		attachment("pem", "application/x-pem-file", certPEM)
	case "key": // 私钥单独下载（与 pem 配对使用）
		attachment("key.pem", "application/x-pem-file", keyPEM)
	case "crt": // 单证书 DER（.cer，Windows 导入/中间件信任库）
		attachment("cer", "application/pkix-cert", block.Bytes)
	case "pfx": // PKCS#12（Windows/IIS 导入，含私钥）
		pass := req.Password
		if pass == "" {
			pass = "hanyuxin" // 未指定时用默认口令，导入端会提示输入
		}
		key, err := parsePrivateKey(keyPEM)
		if err != nil {
			core.Err(c, 500, "私钥解析失败: "+err.Error())
			return
		}
		chain := chainOf(certPEM, leaf)
		// Modern 系列 = AES-256-CBC + SHA-256（现代 Windows/IIS/macOS 全支持）
		data, err := pkcs12.Modern.Encode(key, leaf, chain, pass)
		if err != nil {
			core.Err(c, 500, "PFX 转换失败: "+err.Error())
			return
		}
		attachment("pfx", "application/x-pkcs12", data)
	case "zip": // 打包迁移：证书链+私钥+元数据说明
		buf := &bytes.Buffer{}
		zw := zip.NewWriter(buf)
		for _, f := range []struct{ name, content string }{
			{"fullchain.pem", string(certPEM)},
			{"privkey.pem", string(keyPEM)},
			{"README.txt", zipReadme},
		} {
			w, err := zw.Create(f.name)
			if err != nil {
				core.Err(c, 500, err.Error())
				return
			}
			if _, err := w.Write([]byte(f.content)); err != nil {
				core.Err(c, 500, err.Error())
				return
			}
		}
		if raw, rerr := os.ReadFile(filepath.Join(dir, "meta.json")); rerr == nil {
			w, _ := zw.Create("meta.json")
			_, _ = w.Write(raw)
		}
		if err := zw.Close(); err != nil {
			core.Err(c, 500, err.Error())
			return
		}
		attachment("zip", "application/zip", buf.Bytes())
	default:
		core.Err(c, 400, "不支持的格式: "+req.Format+"（可选 pem/key/crt/pfx/zip）")
	}
}

// chainOf 解析证书链 PEM 中的全部证书（含中间证书，PFX 需要完整链才能在 Windows 信任）。
func chainOf(certPEM []byte, leaf *x509.Certificate) []*x509.Certificate {
	chain := []*x509.Certificate{leaf}
	for rest := certPEM; ; {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type == "CERTIFICATE" {
			if c, err := x509.ParseCertificate(block.Bytes); err == nil && !c.Equal(leaf) {
				chain = append(chain, c)
			}
		}
	}
	return chain
}


// parsePrivateKey 解析 PEM 私钥（PKCS#8/PKCS#1/EC 全覆盖，LE/自签/上传证书都可能）。
func parsePrivateKey(keyPEM []byte) (any, error) {
	for {
		var block *pem.Block
		block, keyPEM = pem.Decode(keyPEM)
		if block == nil {
			break
		}
		switch block.Type {
		case "PRIVATE KEY":
			if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
				return k, nil
			}
		case "RSA PRIVATE KEY":
			if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
				return k, nil
			}
		case "EC PRIVATE KEY":
			if k, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
				return k, nil
			}
		}
	}
	return nil, fmt.Errorf("无法识别的私钥格式")
}
