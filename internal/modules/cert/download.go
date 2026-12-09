// 证书多格式下载：托管证书库的证书支持按场景自动转换下载——
//   - ZIP 打包（迁移用）、PEM/KEY/CER 单文件
//   - Tomcat：PFX（PKCS#12）/ JKS（纯 Go 生成，不依赖系统 keytool/openssl）
//   - Apache：crt+key 打包；Nginx/其他：pem+crt+key 打包
//   - 根证书：从证书链提取自签根 CA 单独下载（公共 CA 证书链不含根，明确报错）
// 用户需求 2026-12-09（对标云厂商证书下载格式）。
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
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pavlo-v-chernykh/keystore-go/v4"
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
	attachment := func(fname, mime string, data []byte) {
		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fname))
		c.Data(http.StatusOK, mime, data)
	}
	// leafPEM 叶子证书单段 PEM（crt 文件：Apache/Nginx 打包内的证书文件是 PEM 文本格式）
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw})
	// keystoreCerts 证书链转 JKS 条目（X509 + DER）
	chain := chainOf(certPEM, leaf)
	ksCerts := make([]keystore.Certificate, 0, len(chain))
	for _, ct := range chain {
		ksCerts = append(ksCerts, keystore.Certificate{Type: "X509", Content: ct.Raw})
	}
	// exportPass 导出口令（pfx/jks 共用）：未指定用默认口令，导入端会提示输入
	exportPass := req.Password
	if exportPass == "" {
		exportPass = "hanyuxin"
	}
	switch strings.ToLower(strings.TrimSpace(req.Format)) {
	case "pem": // 完整证书链（Nginx/Caddy/HAProxy）
		attachment(safeName+".pem", "application/x-pem-file", certPEM)
	case "key": // 私钥单独下载（与 pem 配对使用）
		attachment(safeName+".key.pem", "application/x-pem-file", keyPEM)
	case "crt": // 单证书 DER（.cer，Windows 导入/中间件信任库）
		attachment(safeName+".cer", "application/pkix-cert", block.Bytes)
	case "pfx", "iis": // PKCS#12（Tomcat pfx / Windows IIS 导入，含私钥）
		key, err := parsePrivateKey(keyPEM)
		if err != nil {
			core.Err(c, 500, "私钥解析失败: "+err.Error())
			return
		}
		// Modern 系列 = AES-256-CBC + SHA-256（现代 Windows/IIS/macOS 全支持）
		data, err := pkcs12.Modern.Encode(key, leaf, chain, exportPass)
		if err != nil {
			core.Err(c, 500, "PFX 转换失败: "+err.Error())
			return
		}
		attachment(safeName+".pfx", "application/x-pkcs12", data)
	case "jks": // Java KeyStore（Tomcat JKS，纯 Go 生成，不依赖系统 keytool）
		key, err := parsePrivateKey(keyPEM)
		if err != nil {
			core.Err(c, 500, "私钥解析失败: "+err.Error())
			return
		}
		// JKS 约定私钥为 PKCS#8 编码（keystore-go 内部负责加密入库）
		der8, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			core.Err(c, 500, "私钥转换失败: "+err.Error())
			return
		}
		ks := keystore.New()
		if err := ks.SetPrivateKeyEntry(safeName, keystore.PrivateKeyEntry{
			CreationTime:     time.Now(),
			PrivateKey:       der8,
			CertificateChain: ksCerts,
		}, []byte(exportPass)); err != nil {
			core.Err(c, 500, "JKS 生成失败: "+err.Error())
			return
		}
		buf := &bytes.Buffer{}
		if err := ks.Store(buf, []byte(exportPass)); err != nil {
			core.Err(c, 500, "JKS 生成失败: "+err.Error())
			return
		}
		attachment(safeName+".jks", "application/x-java-keystore", buf.Bytes())
	case "apache": // Apache（.crt 单证书 + .key 私钥打包）
		data, err := zipEntries([]zipEntry{
			{safeName + ".crt", string(leafPEM)},
			{safeName + ".key", string(keyPEM)},
		})
		if err != nil {
			core.Err(c, 500, err.Error())
			return
		}
		attachment(safeName+"-apache.zip", "application/zip", data)
	case "nginx": // Nginx（适用大部分场景：.pem 完整链 + .crt 单证书 + .key 私钥）
		data, err := zipEntries([]zipEntry{
			{safeName + ".pem", string(certPEM)},
			{safeName + ".crt", string(leafPEM)},
			{safeName + ".key", string(keyPEM)},
		})
		if err != nil {
			core.Err(c, 500, err.Error())
			return
		}
		attachment(safeName+"-nginx.zip", "application/zip", data)
	case "other": // 其他（同 Nginx 文件集：.pem + .crt + .key）
		data, err := zipEntries([]zipEntry{
			{safeName + ".pem", string(certPEM)},
			{safeName + ".crt", string(leafPEM)},
			{safeName + ".key", string(keyPEM)},
		})
		if err != nil {
			core.Err(c, 500, err.Error())
			return
		}
		attachment(safeName+"-other.zip", "application/zip", data)
	case "root": // 根证书（链中自签的根 CA，PEM .crt；公共 CA 证书链不含根）
		var root *x509.Certificate
		for _, ct := range chain {
			if bytes.Equal(ct.RawIssuer, ct.RawSubject) &&
				ct.CheckSignature(ct.SignatureAlgorithm, ct.RawTBSCertificate, ct.Signature) == nil {
				root = ct
				break
			}
		}
		if root == nil {
			core.Err(c, 400, "证书链不含根证书（公共 CA 签发的链只有叶子与中间证书）")
			return
		}
		rootPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: root.Raw})
		attachment(safeName+"-root.crt", "application/x-pem-file", rootPEM)
	case "zip": // 打包迁移：证书链+私钥+元数据说明
		entries := []zipEntry{
			{"fullchain.pem", string(certPEM)},
			{"privkey.pem", string(keyPEM)},
			{"README.txt", zipReadme},
		}
		if raw, rerr := os.ReadFile(filepath.Join(dir, "meta.json")); rerr == nil {
			entries = append(entries, zipEntry{"meta.json", string(raw)})
		}
		data, err := zipEntries(entries)
		if err != nil {
			core.Err(c, 500, err.Error())
			return
		}
		attachment(safeName+".zip", "application/zip", data)
	default:
		core.Err(c, 400, "不支持的格式: "+req.Format+"（可选 pem/key/crt/pfx/iis/jks/apache/nginx/other/root/zip）")
	}
}

// zipEntry 打包文件条目。
type zipEntry struct{ name, content string }

// zipEntries 打包多个文件为 zip 字节流（apache/nginx/other/迁移包共用）。
func zipEntries(entries []zipEntry) ([]byte, error) {
	buf := &bytes.Buffer{}
	zw := zip.NewWriter(buf)
	for _, f := range entries {
		w, err := zw.Create(f.name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(f.content)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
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
