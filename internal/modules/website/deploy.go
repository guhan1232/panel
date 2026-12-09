// 证书一键部署：SSL 证书页「部署到网站」——把 certs-managed 托管证书绑定到站点并启用 HTTPS。
// 按域名匹配命中：证书 SAN 全集（DNSNames+IPAddresses）须覆盖站点任一域名
// （精确相等或单层泛域名），不匹配显式拒绝，避免部署出浏览器告警的假 HTTPS。
package website

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// certSANs 解析证书链叶子证书的 SAN 全集（DNSNames+IPAddresses——IP 证书 SAN 落
// IPAddresses，v0.42.166 教训：凡从证书反解域名列表处都要合并两者）。
func certSANs(certPEM []byte) ([]string, error) {
	block, _ := pem.Decode(certPEM)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, fmt.Errorf("证书 PEM 无效")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("证书解析失败: %w", err)
	}
	out := make([]string, 0, len(leaf.DNSNames)+len(leaf.IPAddresses))
	out = append(out, leaf.DNSNames...)
	for _, ip := range leaf.IPAddresses {
		out = append(out, ip.String())
	}
	return out, nil
}

// domainCovered 单个站点域名是否被证书 SAN 覆盖：
//   - 精确相等（大小写不敏感，IP 同此口径）；
//   - 证书泛域名 *.suffix 单层覆盖 foo.suffix（多级 a.b.suffix 与裸域 suffix 均不受
//     泛域名证书信任，不覆盖）；
//   - 站点域名本身是泛域名时仅与 SAN 相等命中（泛域名站点只可信同泛域证书）。
func domainCovered(host string, sans []string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	for _, san := range sans {
		san = strings.ToLower(strings.TrimSpace(san))
		if san == "" {
			continue
		}
		if san == host {
			return true
		}
		if strings.HasPrefix(san, "*.") && !strings.HasPrefix(host, "*.") {
			suffix := san[1:] // ".hanyuxin.cn"
			rest := strings.TrimSuffix(host, suffix)
			if len(rest) < len(host) && rest != "" && !strings.Contains(rest, ".") {
				return true
			}
		}
	}
	return false
}

func domainsCovered(hosts, sans []string) bool {
	for _, h := range hosts {
		if domainCovered(h, sans) {
			return true
		}
	}
	return false
}

// applyCert POST /sites/apply-cert {site_id, cert_domain, force_https}：
// 校验证书 SAN 覆盖站点域名后写入 ssl_cert/ssl_key 路径并走站点配置链路
// （nginx -t → 原子写 conf → reload 前置探测/补偿 → DB 提交）。force_https
// 传值才改，未传保持站点现值。部署路径为 certs-managed 固定目录自算，不取用户输入。
func (m *Module) applyCert(c *gin.Context) {
	var req struct {
		SiteID     uint   `json:"site_id"`
		CertDomain string `json:"cert_domain"` // 证书主域名（certs-managed 目录名）
		ForceHTTPS *bool  `json:"force_https"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	certDomain := strings.ToLower(strings.TrimSpace(req.CertDomain))
	if req.SiteID == 0 || certDomain == "" {
		core.Err(c, 400, "缺少站点 ID 或证书域名")
		return
	}
	certPath := filepath.Join(m.dataDir, "certs-managed", certDomain, "fullchain.pem")
	keyPath := filepath.Join(m.dataDir, "certs-managed", certDomain, "privkey.pem")
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		core.Err(c, 404, "证书不存在: "+certDomain)
		return
	}
	if _, err := os.ReadFile(keyPath); err != nil {
		core.Err(c, 404, "证书私钥不存在: "+certDomain)
		return
	}
	sans, err := certSANs(certPEM)
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	// saveSite/applySiteConfig 调用方必须持 nginxLifecycleMu（锁内查站→写 conf→reload→DB）
	nginxLifecycleMu.Lock()
	defer nginxLifecycleMu.Unlock()
	var s Site
	if err := m.db.First(&s, req.SiteID).Error; err != nil {
		core.Err(c, 404, "站点不存在")
		return
	}
	hosts := splitDomains(s.Domains)
	if !domainsCovered(hosts, sans) {
		core.Err(c, 400, fmt.Sprintf("证书 %s 的域名（%s）不覆盖站点 %s 的域名（%s），无法部署",
			certDomain, strings.Join(sans, "、"), s.Name, strings.Join(hosts, "、")))
		return
	}
	s.SSLCert, s.SSLKey = certPath, keyPath
	if req.ForceHTTPS != nil {
		s.ForceHTTPS = *req.ForceHTTPS
	}
	if err := m.saveSite(&s, false); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"site": s.Name, "cert": certDomain, "domains": hosts})
}