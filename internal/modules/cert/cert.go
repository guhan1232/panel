// Package cert SSL 证书管理：手动上传、Let's Encrypt 自动签发（HTTP-01）、
// 到期监控与自动续期（ACME 签发的证书剩余 <30 天自动续）。
package cert

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-acme/lego/v4/certcrypto"
	"github.com/go-acme/lego/v4/certificate"
	"github.com/go-acme/lego/v4/challenge"
	"github.com/go-acme/lego/v4/challenge/dns01"
	"github.com/go-acme/lego/v4/challenge/http01"
	"github.com/go-acme/lego/v4/challenge/tlsalpn01"
	"github.com/go-acme/lego/v4/lego"
	"github.com/go-acme/lego/v4/providers/dns/acmedns"
	"github.com/go-acme/lego/v4/providers/dns/alidns"
	"github.com/go-acme/lego/v4/providers/dns/azuredns"
	"github.com/go-acme/lego/v4/providers/dns/baiducloud"
	"github.com/go-acme/lego/v4/providers/dns/cloudflare"
	"github.com/go-acme/lego/v4/providers/dns/desec"
	"github.com/go-acme/lego/v4/providers/dns/duckdns"
	"github.com/go-acme/lego/v4/providers/dns/dnspod"
	"github.com/go-acme/lego/v4/providers/dns/gandiv5"
	"github.com/go-acme/lego/v4/providers/dns/gcloud"
	"github.com/go-acme/lego/v4/providers/dns/godaddy"
	"github.com/go-acme/lego/v4/providers/dns/hetzner"
	"github.com/go-acme/lego/v4/providers/dns/huaweicloud"
	"github.com/go-acme/lego/v4/providers/dns/namecheap"
	"github.com/go-acme/lego/v4/providers/dns/ovh"
	"github.com/go-acme/lego/v4/providers/dns/porkbun"
	"github.com/go-acme/lego/v4/providers/dns/route53"
	"github.com/go-acme/lego/v4/providers/dns/tencentcloud"
	"github.com/go-acme/lego/v4/providers/dns/volcengine"
	"github.com/go-acme/lego/v4/providers/dns/westcn"
	"github.com/go-acme/lego/v4/registration"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
	"cnb.cool/hanyuxin/panel/internal/modules/cdn"
	dnsm "cnb.cool/hanyuxin/panel/internal/modules/dns"
	"cnb.cool/hanyuxin/panel/internal/nginxcoord"
	"cnb.cool/hanyuxin/panel/internal/notify"
	"cnb.cool/hanyuxin/panel/internal/selfcert"
)

var domainRe = regexp.MustCompile(`^(\*\.)?[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// domainDirRe 证书存储目录名（取自 DNSNames[0]）安全字符集（N28：拒绝 "/" 等路径字符）。
var domainDirRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*$`)

type certMeta struct {
	Domains      []string  `json:"domains"`
	Source       string    `json:"source"` // upload | acme
	Email        string    `json:"email,omitempty"`
	Staging      bool      `json:"staging,omitempty"`
	CA           string    `json:"ca,omitempty"`     // ACME CA（letsencrypt/zerossl/google/sslcom/litessl）
	Challenge    string    `json:"challenge,omitempty"` // http01 | tlsalpn01 | dns01（续期沿用）
	EABKid       string    `json:"eab_kid,omitempty"` // EAB KeyID（续期沿用）
	EABHmac      string    `json:"eab_hmac,omitempty"`
	DNSProvider  string             `json:"dns_provider,omitempty"`
	DNSAPIKey    string             `json:"dns_api_key,omitempty"`
	DNSAPISecret string             `json:"dns_api_secret,omitempty"`
	DNSFields    map[string]string  `json:"dns_fields,omitempty"`
	// DnsAccountID「域名解析」模块账户引用（CLOUD-08）：非 0 时续期运行时取
	// 当前凭据（账户轮换后继续续期）；存量证书（仅快照）回退旧字段不中断。
	DnsAccountID uint               `json:"dns_account_id,omitempty"`
	// PanelTLS 该证书是面板 HTTPS 当前使用的证书（系统设置页签发）：自动续期成功后
	// 经 panelHook 回写面板证书文件，TLS 握手按 mtime 动态加载，无需重启即生效。
	PanelTLS bool      `json:"panel_tls,omitempty"`
	IssuedAt time.Time `json:"issued_at"`
}

// Info 对外展示的证书信息。
type Info struct {
	Domain    string    `json:"domain"`
	Domains   []string  `json:"domains"`
	NotBefore time.Time `json:"not_before"`
	NotAfter  time.Time `json:"not_after"`
	DaysLeft  int       `json:"days_left"`
	Source    string    `json:"source"`
	CertPath  string    `json:"cert_path"` // 绝对路径（nginx 反代引用）
	KeyPath   string    `json:"key_path"`
}

type Module struct {
	db      *gorm.DB
	dataDir string
	alerted map[string]time.Time
	// panelHook 面板 HTTPS 证书续期成功后的回写回调（cmd/server 装配时注入 setting 模块），
	// 把续期出的新证书写到面板证书路径；面板 TLS 握手按 mtime 动态加载，免重启生效。
	panelHook func(certPEM, keyPEM []byte)
	// CLOUD-07：按域的发布互斥（同域签发/续期/导入串行，避免交错写
	// 同一目录留下失配的证书/元数据代次）。
	certMu    sync.Mutex
	certLocks map[string]*sync.Mutex
}

func New(db *gorm.DB, dataDir string) *Module {
	return &Module{db: db, dataDir: dataDir, alerted: map[string]time.Time{}}
}

// SetPanelCertHook 注入面板证书续期回写回调。
func (m *Module) SetPanelCertHook(fn func(certPEM, keyPEM []byte)) {
	m.panelHook = fn
}

// PanelManagedCert 面板 HTTPS 正在使用的 ACME 托管证书（meta.panel_tls 标记）；
// 不存在时返回 nil。系统设置页据此展示"公共 CA 自动续期中"状态。
func (m *Module) PanelManagedCert() *Info {
	infos, metas := m.scan()
	for i := range metas {
		if metas[i].PanelTLS && i < len(infos) {
			return &infos[i]
		}
	}
	return nil
}

func (m *Module) Register(api gin.IRouter) {
	g := api.Group("/certs")
	g.GET("", m.list)
	g.GET("/dns-providers", dnsProvidersMeta)
	g.GET("/cas", casMeta)
	g.POST("/upload", m.upload)
	g.POST("/:domain/download", m.download)
	g.DELETE("/:domain", m.remove)
	g.POST("/issue", m.issue)
	g.POST("/issue-account", m.issueAccount)
}

func (m *Module) Start() {
	go func() {
		time.Sleep(time.Minute)
		for {
			m.checkExpiry()
			time.Sleep(6 * time.Hour)
		}
	}()
}

func (m *Module) certsDir() string { return filepath.Join(m.dataDir, "certs-managed") }

func (m *Module) acmeDir() string { return filepath.Join(m.dataDir, "acme") }

// ---- 证书库 ----

func (m *Module) list(c *gin.Context) {
	items, _ := m.scan()
	sort.Slice(items, func(i, j int) bool { return items[i].NotAfter.Before(items[j].NotAfter) })
	core.OK(c, items)
}

func (m *Module) scan() ([]Info, []certMeta) {
	var items []Info
	var metas []certMeta
	entries, err := os.ReadDir(m.certsDir())
	if err != nil {
		return items, metas
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		certPath := filepath.Join(m.certsDir(), e.Name(), "fullchain.pem")
		data, err := os.ReadFile(certPath)
		if err != nil {
			continue
		}
		block, _ := pem.Decode(data)
		if block == nil {
			continue
		}
		leaf, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			continue
		}
		meta := certMeta{Source: "upload"}
		if raw, err := os.ReadFile(filepath.Join(m.certsDir(), e.Name(), "meta.json")); err == nil {
			_ = json.Unmarshal(raw, &meta)
		}
		metas = append(metas, meta)
		days := int(time.Until(leaf.NotAfter).Hours() / 24)
		// SAN 全集 = DNS 名 + IP：IP 证书的 SAN 落在 IPAddresses（DNSNames 为空），此前只取
		// DNSNames 致 IP 托管证书 Domains 空——CLOUD-18 惰性迁移条件 len(Domains)>0 永不
		// 成立、权威绑定补不上，面板 HTTPS 续期回写被误跳过，panel.crt 停留旧证书到期失效。
		doms := make([]string, 0, len(leaf.DNSNames)+len(leaf.IPAddresses))
		doms = append(doms, leaf.DNSNames...)
		for _, ip := range leaf.IPAddresses {
			doms = append(doms, ip.String())
		}
		items = append(items, Info{
			Domain: e.Name(), Domains: doms,
			NotBefore: leaf.NotBefore, NotAfter: leaf.NotAfter, DaysLeft: days, Source: meta.Source,
			CertPath: absPath(filepath.Join(m.certsDir(), e.Name(), "fullchain.pem")),
			KeyPath:  absPath(filepath.Join(m.certsDir(), e.Name(), "privkey.pem")),
		})
	}
	return items, metas
}

func absPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

// saveCert 发布一张证书（CLOUD-07 一致性边界）：
//   - 按域串行——同域并发签发/续期不会交错写同一目录；
//   - 元数据先原子落盘（tmp+rename）：失败立即中止，磁盘保留完整旧代；
//     meta 描述的是同域签发来源与 DNS 账户引用（CLOUD-08），即使随后的
//     证书对发布失败回滚，账户引用对新旧证书同样有效；
//   - 证书/私钥复用 SEC-10 的成对发布（selfcert.WriteCertPair）：先内存
//     配对校验，发布失败回滚，不留下 cert/key 失配的一代。
func (m *Module) saveCert(domain string, certPEM, keyPEM []byte, meta certMeta) (string, error) {
	unlock := m.lockDomain(domain)
	defer unlock()
	dir := filepath.Join(m.certsDir(), domain)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	meta.IssuedAt = time.Now()
	metaJSON, err := json.Marshal(meta)
	if err != nil {
		return "", err
	}
	metaPath := filepath.Join(dir, "meta.json")
	if err := writeMetaAtomic(metaPath, metaJSON); err != nil {
		return "", fmt.Errorf("写入证书元数据失败: %w", err)
	}
	certPath := filepath.Join(dir, "fullchain.pem")
	keyPath := filepath.Join(dir, "privkey.pem")
	if err := selfcert.WriteCertPair(certPath, keyPath, certPEM, keyPEM); err != nil {
		return "", err
	}
	m.afterCertChain(dir)
	return dir, nil
}

// writeMetaAtomic 元数据原子写入：先写临时文件再 rename，中途失败不会
// 留下半截 meta.json（旧内容完整保留），rename 失败清理 tmp 不留残料。
func writeMetaAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// lockDomain 获取按域的发布互斥（同域签发/续期/导入串行，异域互不阻塞）。
func (m *Module) lockDomain(domain string) func() {
	m.certMu.Lock()
	if m.certLocks == nil {
		m.certLocks = map[string]*sync.Mutex{}
	}
	l := m.certLocks[domain]
	if l == nil {
		l = &sync.Mutex{}
		m.certLocks[domain] = l
	}
	m.certMu.Unlock()
	l.Lock()
	return l.Unlock
}

// afterCertChain 证书落盘后的链路同步（尽力而为，失败仅记日志不阻断）：
// ① nginx reload——经 nginxcoord 统一协调边界（CLOUD-07）：与站点编辑/
//    日志格式升级全局串行，不再撞上候选配置校验窗口；nginx -t 校验失败
//    不 reload，运行中的旧配置继续服务；
// ② 引用该证书的站点若已接入恒枢云 CDN，自动把新证书推送绑定到边缘。
func (m *Module) afterCertChain(certDir string) {
	if _, err := nginxcoord.Reload(); err != nil {
		running, known := nginxcoord.IsRunning()
		// nginx 明确未运行：证书刚落盘，直接启动使其加载新配置（启动即读
		// 磁盘配置，等效 reload）；start 失败才降级告警。此前把 reload 失败
		// 一律当"未运行属正常"忽略——2026-12-09 现场让位后 nginx 停摆，
		// 签发成功却无人恢复服务，停摆近一小时。
		if known && !running {
			_, code, serr := execx.RunShell("cert:afterchain", 30*time.Second, "systemctl start nginx")
			if serr != nil || code != 0 {
				slog.Warn("证书更新后 nginx 未运行且自动启动失败，站点/反代服务未恢复，需人工检查", "exit", code, "err", serr)
			} else if r2, k2 := nginxcoord.IsRunning(); k2 && r2 {
				slog.Info("证书更新后 nginx 未运行，已自动启动加载新配置")
			} else {
				slog.Warn("证书更新后已执行 systemctl start nginx，但服务未进入 active，需人工检查")
			}
		} else if known {
			slog.Warn("证书更新后 nginx reload 未成功（nginx 运行中，旧配置继续服务，需人工检查）", "err", err)
		} else {
			slog.Warn("证书更新后 nginx reload 未成功（服务状态未知，启动后配置即生效）", "err", err)
		}
	}
	fp := filepath.Join(certDir, "fullchain.pem")
	var ids []uint
	// CLOUD-06：Pluck 返回 *gorm.DB，错误必须读 .Error——原代码把结果对象当 error，
	// 正常成功也会提前 return，证书更新后的 CDN 边缘推送永远不可达。
	if err := m.db.Table("sites").Where("ssl_cert = ?", fp).Pluck("id", &ids).Error; err != nil {
		slog.Warn("证书更新后查询绑定站点失败，跳过 CDN 推送", "err", err)
		return
	}
	for _, id := range ids {
		items, err := cdn.PushCertForSite(m.db, id)
		if err != nil {
			slog.Warn("证书更新后推送 CDN 边缘失败", "site", id, "err", err)
			continue
		}
		if len(items) > 0 {
			slog.Info("证书更新后已推送 CDN 边缘", "site", id, "pushed", len(items))
		}
	}
}

// dnsCfg DNS-01 挑战的 DNS 服务商凭据。
type dnsCfg struct {
	Provider  string            `json:"provider"` // alidns | dnspod | cloudflare | tencentcloud | ... 见 DNS_PROVIDERS
	APIKey    string            `json:"api_key"`  // 旧字段（兼容），并入 Fields
	APISecret string            `json:"api_secret"`
	Fields    map[string]string `json:"fields"`   // 各服务商凭据（key 见 DNS_PROVIDERS 元数据）
	// AccountID「域名解析」模块账户引用（CLOUD-08）：非 0 时 meta 记录引用而非
	// 仅快照——续期运行时取当前凭据，账户轮换后继续可用，不依赖长期明文副本。
	AccountID uint `json:"account_id,omitempty"`
}

// fieldsMap 合并旧字段与新 Fields（旧字段优先级低）。
func (c *dnsCfg) fieldsMap() map[string]string {
	m := map[string]string{}
	for k, v := range c.Fields {
		m[k] = v
	}
	if c.APIKey != "" {
		m["api_key"] = c.APIKey
	}
	if c.APISecret != "" {
		m["api_secret"] = c.APISecret
	}
	return m
}

// ---- ACME CA 注册表：多 CA 免费证书（lego 支持任意 ACME 目录）----

type caSpec struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Dir        string `json:"-"`
	DirStage   string `json:"-"` // 空 = 无测试环境
	EAB        string `json:"eab"` // required | optional | ""（不需要）
	Doc        string `json:"doc,omitempty"`
}

// CA_PROVIDERS 免费 ACME CA（目录 URL 与 lego 官方常量一致）。
var CA_PROVIDERS = []caSpec{
	{ID: "letsencrypt", Name: "Let's Encrypt", Dir: "https://acme-v02.api.letsencrypt.org/directory",
		DirStage: "https://acme-staging-v02.api.letsencrypt.org/directory", EAB: ""},
	{ID: "zerossl", Name: "ZeroSSL", Dir: "https://acme.zerossl.com/v2/DV90", EAB: "optional",
		Doc: "EAB 可选：不填时以邮箱直接注册；可在 ZeroSSL 开发者面板生成 EAB 提升配额"},
	{ID: "google", Name: "Google Trust Services", Dir: "https://dv.acme-v02.api.pki.goog/directory",
		DirStage: "https://dv.acme-v02.test-api.pki.goog/directory", EAB: "required",
		Doc: "需在 GCP「证书管理器 → ACME 账号」获取 EAB KeyID 与 HMAC Key"},
	{ID: "sslcom", Name: "SSL.com（免费 90 天 DV）", Dir: "https://acme.ssl.com/sslcom-dv/directory", EAB: "optional",
		Doc: "EAB 可选：首次注册后 SSL.com 会邮件发送 EAB 凭据，填入可关联账户；需在 SSL.com 完善账单资料"},
	{ID: "litessl", Name: "LiteSSL（亚数 TrustAsia 免费 DV）", Dir: "https://acme.litessl.com/acme/v2/directory", EAB: "required",
		Doc: "需在 FreeSSL.cn「证书自动化 → ACME 账户管理」获取 EAB KeyID 与 HMAC Key"},
}

// FindCA 按 ID 取 CA 定义（空/未知回退 Let's Encrypt）。
func FindCA(id string) *caSpec {
	if id != "" {
		for i := range CA_PROVIDERS {
			if CA_PROVIDERS[i].ID == id {
				return &CA_PROVIDERS[i]
			}
		}
	}
	return &CA_PROVIDERS[0]
}

// casMeta 前端 CA 选择元数据。
func casMeta(c *gin.Context) {
	out := make([]map[string]any, 0, len(CA_PROVIDERS))
	for _, ca := range CA_PROVIDERS {
		out = append(out, map[string]any{
			"id": ca.ID, "name": ca.Name, "eab": ca.EAB,
			"has_staging": ca.DirStage != "", "doc": ca.Doc,
		})
	}
	core.OK(c, out)
}

// decodeEABHmac EAB HMAC Key 校验：base64url 字符串（lego 内部解码）。
func decodeEABHmac(s string) error {
	s = strings.TrimSpace(s)
	for _, enc := range []*base64.Encoding{
		base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding,
	} {
		if b, err := enc.DecodeString(s); err == nil && len(b) > 0 {
			return nil
		}
	}
	return fmt.Errorf("EAB HMAC Key 格式非法（应为 base64url 字符串）")
}

// ---- DNS 服务商元数据（spec 驱动：前端动态表单 + 后端 env 注入共用一份定义） ----

// dnsFieldSpec 一个凭据字段。
type dnsFieldSpec struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Env         string `json:"-"`
	Secret      bool   `json:"secret,omitempty"`
	Textarea    bool   `json:"textarea,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
}

// dnsSpec 一个服务商：id 与 lego 包名一致（持久化记录沿用）。
type dnsSpec struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	Fields []dnsFieldSpec `json:"fields"`
}

// DNS_PROVIDERS 主流 DNS 服务商（国内 + 国际）。
var DNS_PROVIDERS = []dnsSpec{
	{ID: "alidns", Name: "阿里云 DNS", Fields: []dnsFieldSpec{
		{Key: "api_key", Label: "AccessKey ID", Env: "ALIYUN_ACCESS_KEY_ID", Required: true},
		{Key: "api_secret", Label: "AccessKey Secret", Env: "ALIYUN_ACCESS_KEY_SECRET", Secret: true, Required: true},
	}},
	{ID: "dnspod", Name: "腾讯云 DNSPod", Fields: []dnsFieldSpec{
		{Key: "api_key", Label: "API Token ID", Env: "DNSPOD_ID", Required: true, Placeholder: "ID,Token 的前半段"},
		{Key: "api_secret", Label: "API Token", Env: "DNSPOD_TOKEN", Secret: true, Required: true},
	}},
	{ID: "tencentcloud", Name: "腾讯云（API 密钥）", Fields: []dnsFieldSpec{
		{Key: "secret_id", Label: "SecretId", Env: "TENCENTCLOUD_SECRET_ID", Required: true},
		{Key: "secret_key", Label: "SecretKey", Env: "TENCENTCLOUD_SECRET_KEY", Secret: true, Required: true},
	}},
	{ID: "huaweicloud", Name: "华为云 DNS", Fields: []dnsFieldSpec{
		{Key: "access_key", Label: "Access Key Id", Env: "HUAWEICLOUD_ACCESS_KEY_ID", Required: true},
		{Key: "secret_key", Label: "Secret Access Key", Env: "HUAWEICLOUD_SECRET_ACCESS_KEY", Secret: true, Required: true},
		{Key: "region", Label: "Region（可选，如 cn-north-4）", Env: "HUAWEICLOUD_REGION"},
	}},
	{ID: "baiducloud", Name: "百度智能云 DNS", Fields: []dnsFieldSpec{
		{Key: "access_key", Label: "Access Key ID", Env: "BAIDUCLOUD_ACCESS_KEY_ID", Required: true},
		{Key: "secret_key", Label: "Secret Access Key", Env: "BAIDUCLOUD_SECRET_ACCESS_KEY", Secret: true, Required: true},
	}},
	{ID: "volcengine", Name: "火山引擎云解析 DNS", Fields: []dnsFieldSpec{
		{Key: "access_key", Label: "Access Key ID", Env: "VOLC_ACCESSKEY", Required: true},
		{Key: "secret_key", Label: "Secret Access Key", Env: "VOLC_SECRETKEY", Secret: true, Required: true},
	}},
	{ID: "cloudflare", Name: "Cloudflare", Fields: []dnsFieldSpec{
		{Key: "api_token", Label: "API Token", Env: "CF_DNS_API_TOKEN", Secret: true, Required: true},
	}},
	{ID: "westcn", Name: "西部数码", Fields: []dnsFieldSpec{
		{Key: "username", Label: "用户名", Env: "WESTCN_USERNAME", Required: true},
		{Key: "password", Label: "密码", Env: "WESTCN_PASSWORD", Secret: true, Required: true},
	}},
	{ID: "route53", Name: "AWS Route 53", Fields: []dnsFieldSpec{
		{Key: "access_key", Label: "AWS Access Key ID", Env: "AWS_ACCESS_KEY_ID", Required: true},
		{Key: "secret_key", Label: "AWS Secret Access Key", Env: "AWS_SECRET_ACCESS_KEY", Secret: true, Required: true},
		{Key: "region", Label: "Region（可选，如 us-east-1）", Env: "AWS_REGION"},
	}},
	{ID: "gcloud", Name: "Google Cloud DNS", Fields: []dnsFieldSpec{
		{Key: "project", Label: "项目 ID（可选，SA 内含时可留空）", Env: "GCE_PROJECT"},
		{Key: "sa_json", Label: "服务账号 JSON", Env: "", Textarea: true, Required: true, Placeholder: `{"type": "service_account", ...}`},
	}},
	{ID: "azuredns", Name: "Azure DNS", Fields: []dnsFieldSpec{
		{Key: "client_id", Label: "Client ID", Env: "AZURE_CLIENT_ID", Required: true},
		{Key: "client_secret", Label: "Client Secret", Env: "AZURE_CLIENT_SECRET", Secret: true, Required: true},
		{Key: "tenant_id", Label: "Tenant ID", Env: "AZURE_TENANT_ID", Required: true},
		{Key: "subscription_id", Label: "Subscription ID", Env: "AZURE_SUBSCRIPTION_ID", Required: true},
		{Key: "resource_group", Label: "Resource Group（可选）", Env: "AZURE_RESOURCE_GROUP"},
	}},
	{ID: "godaddy", Name: "GoDaddy", Fields: []dnsFieldSpec{
		{Key: "api_key", Label: "API Key", Env: "GODADDY_API_KEY", Required: true},
		{Key: "api_secret", Label: "API Secret", Env: "GODADDY_API_SECRET", Secret: true, Required: true},
	}},
	{ID: "namecheap", Name: "Namecheap", Fields: []dnsFieldSpec{
		{Key: "api_user", Label: "API User", Env: "NAMECHEAP_API_USER", Required: true},
		{Key: "api_key", Label: "API Key", Env: "NAMECHEAP_API_KEY", Secret: true, Required: true},
	}},
	{ID: "ovh", Name: "OVH", Fields: []dnsFieldSpec{
		{Key: "endpoint", Label: "Endpoint（可选，默认 ovh-eu）", Env: "OVH_ENDPOINT", Placeholder: "ovh-eu / ovh-ca / kimsufi-eu"},
		{Key: "app_key", Label: "Application Key", Env: "OVH_APPLICATION_KEY", Required: true},
		{Key: "app_secret", Label: "Application Secret", Env: "OVH_APPLICATION_SECRET", Secret: true, Required: true},
		{Key: "consumer_key", Label: "Consumer Key", Env: "OVH_CONSUMER_KEY", Secret: true, Required: true},
	}},
	{ID: "gandiv5", Name: "Gandi", Fields: []dnsFieldSpec{
		{Key: "api_token", Label: "Personal Access Token", Env: "GANDIV5_PERSONAL_ACCESS_TOKEN", Secret: true, Required: true},
	}},
	{ID: "hetzner", Name: "Hetzner", Fields: []dnsFieldSpec{
		{Key: "api_token", Label: "API Token", Env: "HETZNER_API_TOKEN", Secret: true, Required: true},
	}},
	{ID: "porkbun", Name: "Porkbun", Fields: []dnsFieldSpec{
		{Key: "api_key", Label: "API Key", Env: "PORKBUN_API_KEY", Required: true},
		{Key: "secret_key", Label: "Secret API Key", Env: "PORKBUN_SECRET_API_KEY", Secret: true, Required: true},
	}},
	{ID: "duckdns", Name: "DuckDNS（免费动态域名）", Fields: []dnsFieldSpec{
		{Key: "token", Label: "Token", Env: "DUCKDNS_TOKEN", Secret: true, Required: true},
	}},
	{ID: "desec", Name: "deSEC（免费安全 DNS）", Fields: []dnsFieldSpec{
		{Key: "token", Label: "Token", Env: "DESEC_TOKEN", Secret: true, Required: true},
	}},
	{ID: "acmedns", Name: "ACME-DNS（CNAME 委托中转）", Fields: []dnsFieldSpec{
		{Key: "api_base", Label: "API 地址", Env: "ACME_DNS_API_BASE", Required: true, Placeholder: "https://auth.example.acme-dns.io"},
		{Key: "storage_path", Label: "凭据存储文件路径", Env: "ACME_DNS_STORAGE_PATH", Required: true, Placeholder: "/opt/clupanel/data/acme-dns.json"},
	}},
}

// dnsEnvMu 串行化 env 注入式签发（os.Setenv 是进程级全局，并发会串凭据）。
var dnsEnvMu sync.Mutex

func dnsProvider(cfg *dnsCfg) (challenge.Provider, func(), error) {
	id := cfg.Provider
	if id == "aliyun" { // 旧记录兼容
		id = "alidns"
	}
	var spec *dnsSpec
	for i := range DNS_PROVIDERS {
		if DNS_PROVIDERS[i].ID == id {
			spec = &DNS_PROVIDERS[i]
			break
		}
	}
	if spec == nil {
		return nil, nil, fmt.Errorf("不支持的 DNS 服务商: %s", cfg.Provider)
	}
	vals := cfg.fieldsMap()

	dnsEnvMu.Lock()
	// SEC-13：sets 改为「键 → 原值/原先是否存在」——cleanup 恢复原状
	//（此前无条件 Unsetenv 会抹掉管理员预先设置的同名环境变量）。
	sets := map[string]struct {
		value   string
		existed bool
		prev    string
	}{}
	var missing []string
	for _, f := range spec.Fields {
		v := strings.TrimSpace(vals[f.Key])
		if f.Required && v == "" {
			missing = append(missing, f.Label)
			continue
		}
		if v != "" && f.Env != "" {
			prev, existed := os.LookupEnv(f.Env)
			sets[f.Env] = struct {
				value   string
				existed bool
				prev    string
			}{v, existed, prev}
			os.Setenv(f.Env, v)
		}
	}
	if len(missing) > 0 {
		dnsEnvMu.Unlock()
		return nil, nil, fmt.Errorf("%s 需填写: %s", spec.Name, strings.Join(missing, "、"))
	}
	cleanup := func() {
		for k, rec := range sets {
			if rec.existed {
				os.Setenv(k, rec.prev) // 恢复管理员预先设置的原值
			} else {
				os.Unsetenv(k)
			}
		}
		dnsEnvMu.Unlock()
	}
	p, err := buildDNSProvider(id, cfg, vals)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return p, cleanup, nil
}

// buildDNSProvider 各服务商构造（默认读 env；特例走显式构造）。
func buildDNSProvider(id string, cfg *dnsCfg, vals map[string]string) (challenge.Provider, error) {
	switch id {
	case "alidns":
		// SEC-13：显式配置构造，凭据不进进程环境（高频 provider 逐个迁移）。
		cfgA := alidns.NewDefaultConfig()
		cfgA.APIKey = vals["api_key"]
		cfgA.SecretKey = vals["api_secret"]
		return alidns.NewDNSProviderConfig(cfgA)
	case "tencentcloud":
		cfgT := tencentcloud.NewDefaultConfig()
		cfgT.SecretID = vals["secret_id"]
		cfgT.SecretKey = vals["secret_key"]
		return tencentcloud.NewDNSProviderConfig(cfgT)
	case "huaweicloud":
		cfgH := huaweicloud.NewDefaultConfig()
		cfgH.AccessKeyID = vals["access_key"]
		cfgH.SecretAccessKey = vals["secret_key"]
		cfgH.Region = vals["region"]
		return huaweicloud.NewDNSProviderConfig(cfgH)
	case "cloudflare":
		cfgC := cloudflare.NewDefaultConfig()
		cfgC.AuthToken = vals["api_token"]
		return cloudflare.NewDNSProviderConfig(cfgC)
	case "route53":
		cfgR := route53.NewDefaultConfig()
		cfgR.AccessKeyID = vals["access_key"]
		cfgR.SecretAccessKey = vals["secret_key"]
		cfgR.Region = vals["region"]
		return route53.NewDNSProviderConfig(cfgR)
	case "gcloud":
		if sa := strings.TrimSpace(vals["sa_json"]); sa != "" {
			return gcloud.NewDNSProviderServiceAccountKey([]byte(sa))
		}
		return gcloud.NewDNSProvider()
	case "dnspod":
		// CLOUD-19：lego v4.35.2 dnspod 读 DNSPOD_API_KEY（第一方注释写的
		// DNSPOD_API_TOKEN 是错的），且环境变量是进程级全局——并发签发互相
		// 覆盖、业务子进程继承秘密（SEC-13 边界）。改用显式配置构造：
		// 身份完全来自本次表单，不依赖也不污染进程环境。
		if vals["api_key"] == "" || vals["api_secret"] == "" {
			return nil, fmt.Errorf("DNSPod 需要 API Token ID 与 API Token")
		}
		cfg := dnspod.NewDefaultConfig()
		cfg.LoginToken = strings.TrimSpace(vals["api_key"]) + "," + strings.TrimSpace(vals["api_secret"])
		return dnspod.NewDNSProviderConfig(cfg)

	case "gandiv5":
		// 新版 lego 用 PAT env；同时兼容旧 API_KEY
		if tok := vals["api_token"]; tok != "" {
			os.Setenv("GANDIV5_PERSONAL_ACCESS_TOKEN", tok)
		}
		return gandiv5.NewDNSProvider()
	default:
		switch id {
		case "alidns":
			return alidns.NewDNSProvider()
		case "cloudflare":
			return cloudflare.NewDNSProvider()
		case "tencentcloud":
			return tencentcloud.NewDNSProvider()
		case "huaweicloud":
			return huaweicloud.NewDNSProvider()
		case "baiducloud":
			return baiducloud.NewDNSProvider()
		case "volcengine":
			return volcengine.NewDNSProvider()
		case "westcn":
			return westcn.NewDNSProvider()
		case "azuredns":
			return azuredns.NewDNSProvider()
		case "godaddy":
			return godaddy.NewDNSProvider()
		case "namecheap":
			return namecheap.NewDNSProvider()
		case "ovh":
			return ovh.NewDNSProvider()
		case "hetzner":
			return hetzner.NewDNSProvider()
		case "porkbun":
			return porkbun.NewDNSProvider()
		case "duckdns":
			return duckdns.NewDNSProvider()
		case "desec":
			return desec.NewDNSProvider()
		case "acmedns":
			return acmedns.NewDNSProvider()
		}
		return nil, fmt.Errorf("不支持的 DNS 服务商: %s", id)
	}
}

// dnsProvidersMeta 前端动态表单数据。
func dnsProvidersMeta(c *gin.Context) {
	core.OK(c, DNS_PROVIDERS)
}

func validDomains(domains []string) error {
	if len(domains) == 0 || len(domains) > 20 {
		return fmt.Errorf("域名数量 1-20 个")
	}
	for _, d := range domains {
		// IP 地址（RFC 8738）：Let's Encrypt 支持 IP 证书（http-01/tls-alpn-01）
		if net.ParseIP(strings.ToLower(d)) != nil {
			continue
		}
		if !domainRe.MatchString(strings.ToLower(d)) {
			return fmt.Errorf("域名非法: %s", d)
		}
	}
	return nil
}

// hasIPCert 标识列表中是否包含 IP（LE IP 证书走 shortlived profile，短有效期）。
func hasIPCert(domains []string) bool {
	for _, d := range domains {
		if net.ParseIP(strings.TrimSpace(d)) != nil {
			return true
		}
	}
	return false
}

// profileStr LE IP 证书必须使用 shortlived profile（约 6 天短有效期）。
func profileStr(ipCert bool) string {
	if ipCert {
		return "shortlived"
	}
	return ""
}

// ImportResult 导入结果（主域名 / 存储目录 / 到期时间）。
type ImportResult struct {
	Domain   string    `json:"domain"`
	Dir      string    `json:"dir"`
	NotAfter time.Time `json:"not_after"`
}

// ImportCert 导入外部签发的证书（付费 SSL 等来源），复用上传校验与落盘链路：
// PEM 解析、私钥配对校验、meta 落盘（source 标记来源）、nginx reload 与 CDN 推送联动。
func (m *Module) ImportCert(certPEM, keyPEM []byte, source string) (*ImportResult, error) {
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return nil, fmt.Errorf("证书 PEM 解析失败")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("证书解析失败: %w", err)
	}
	keyBlock, _ := pem.Decode(keyPEM)
	if keyBlock == nil {
		return nil, fmt.Errorf("私钥 PEM 解析失败")
	}
	var priv crypto.PrivateKey
	// N2：按 PEM 类型精确分派（旧逻辑用 Contains 且分支顺序反了："RSA PRIVATE KEY"
	// 同样命中第二个 case，PKCS#8 失败后直接报错，default 永远不可达；PKCS#8 成功后
	// 又被 PKCS#1 覆盖成错误，导致 RSA/PKCS#8 等主流格式全部解析失败）。
	switch keyBlock.Type {
	case "RSA PRIVATE KEY":
		priv, err = x509.ParsePKCS1PrivateKey(keyBlock.Bytes)
	case "EC PRIVATE KEY":
		priv, err = x509.ParseECPrivateKey(keyBlock.Bytes)
	default:
		if strings.Contains(keyBlock.Type, "PRIVATE KEY") {
			priv, err = x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
		} else {
			err = fmt.Errorf("不支持的私钥类型: %s", keyBlock.Type)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("私钥解析失败: %w", err)
	}
	// 证书与私钥配对校验
	var privPub crypto.PublicKey
	switch k := priv.(type) {
	case *ecdsa.PrivateKey:
		privPub = k.Public()
	case *rsa.PrivateKey:
		privPub = k.Public()
	case ed25519.PrivateKey:
		privPub = k.Public()
	default:
		return nil, fmt.Errorf("私钥类型不支持")
	}
	privDER, err := x509.MarshalPKIXPublicKey(privPub)
	if err != nil {
		return nil, fmt.Errorf("私钥序列化失败: %w", err)
	}
	leafDER, err := x509.MarshalPKIXPublicKey(leaf.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("证书公钥序列化失败: %w", err)
	}
	if !bytes.Equal(privDER, leafDER) {
		return nil, fmt.Errorf("证书与私钥不匹配")
	}
	if len(leaf.DNSNames) == 0 {
		return nil, fmt.Errorf("证书不含 DNS 域名")
	}
	domain := leaf.DNSNames[0]
	// N28：目录名取自 leaf.DNSNames[0]，x509 的 dNSName 可含 "/" 等字符，
	// 未校验可在任意目录创建文件；限定为安全域名字符集。
	if len(domain) > 253 || domainDirRe.FindStringSubmatch(domain) == nil {
		return nil, fmt.Errorf("证书域名含非法字符，无法作为存储目录: %s", domain)
	}
	dir, err := m.saveCert(domain, certPEM, keyPEM, certMeta{Domains: leaf.DNSNames, Source: source})
	if err != nil {
		return nil, err
	}
	return &ImportResult{Domain: domain, Dir: absPath(dir), NotAfter: leaf.NotAfter}, nil
}

func (m *Module) upload(c *gin.Context) {
	var req struct {
		CertPEM string `binding:"required"`
		KeyPEM  string `binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	res, err := m.ImportCert([]byte(req.CertPEM), []byte(req.KeyPEM), "upload")
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	core.OK(c, gin.H{"domain": res.Domain, "dir": res.Dir, "not_after": res.NotAfter})
}

func (m *Module) remove(c *gin.Context) {
	domain := c.Param("domain")
	dir := filepath.Join(m.certsDir(), filepath.Clean("/"+domain))
	if dir == m.certsDir() || !strings.HasPrefix(dir, m.certsDir()) {
		core.Err(c, 400, "非法证书名")
		return
	}
	if err := os.RemoveAll(dir); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, nil)
}

// ---- Let's Encrypt (lego, HTTP-01) ----

type acmeUser struct {
	email string
	reg   *registration.Resource
	key   crypto.PrivateKey
}

func (u *acmeUser) GetEmail() string                        { return u.email }
func (u *acmeUser) GetRegistration() *registration.Resource { return u.reg }
func (u *acmeUser) GetPrivateKey() crypto.PrivateKey        { return u.key }

// accountFiles 按实际 CA 目录分区账户文件（CLOUD-15）：staging/生产/不同目录
// 各自独立，不能把一个目录的账户 URI 复用到另一目录。letsencrypt 生产沿用旧
// 文件名（存量账户无缝续用）；letsencrypt staging 与其他所有目录按目录 URL
// 哈希命名。
func accountFiles(dirURL string) (string, string) {
	if dirURL == "https://acme-v02.api.letsencrypt.org/directory" {
		return "account.key", "account.json"
	}
	sum := sha256.Sum256([]byte(dirURL))
	tag := hex.EncodeToString(sum[:6])
	return "account_" + tag + ".key", "account_" + tag + ".json"
}

// acmeMu 账户加载/注册/保存全程串行（CLOUD-16：并发首次创建会分叉账户身份，
// 仅在写 json 时加锁不能恢复已分叉的身份；锁不含后续证书签发，不影响签发并发）。
var acmeMu sync.Mutex

func (m *Module) ensureAccount(dirURL, email, kid, hmac string) (*acmeUser, error) {
	if err := os.MkdirAll(m.acmeDir(), 0o700); err != nil {
		return nil, err
	}
	keyName, regName := accountFiles(dirURL)
	keyPath := filepath.Join(m.acmeDir(), keyName)
	var key *ecdsa.PrivateKey
	data, err := os.ReadFile(keyPath)
	if err != nil && !os.IsNotExist(err) {
		// CLOUD-16 故障入口一：读取错误（权限/IO/临时失败）不当作不存在——
		// 生成并覆盖新密钥会造成「新 key＋旧账户 URI」的失配组合。
		return nil, fmt.Errorf("读取 ACME 账户密钥失败（%v）——为避免覆盖既有账户已中止，请人工检查 %s", err, keyPath)
	}
	if err == nil {
		block, _ := pem.Decode(data)
		if block == nil {
			return nil, fmt.Errorf("ACME 账户密钥损坏")
		}
		key, err = x509.ParseECPrivateKey(block.Bytes)
		if err != nil {
			return nil, err
		}
	} else {
		var err error
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		der, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}), 0o600); err != nil {
			return nil, err
		}
	}
	u := &acmeUser{email: email, key: key}
	if raw, err := os.ReadFile(filepath.Join(m.acmeDir(), regName)); err == nil {
		var reg registration.Resource
		// CLOUD-16 故障入口三：解析成功但 URI 为空（如 {} 残片）不算有效注册
		// 资源——走注册/恢复分支重新取得身份。
		if json.Unmarshal(raw, &reg) == nil && reg.URI != "" {
			u.reg = &reg
		}
	}
	return u, nil
}

func (m *Module) saveAccount(dirURL string, u *acmeUser) error {
	_, regName := accountFiles(dirURL)
	if u.reg == nil || u.reg.URI == "" {
		// CLOUD-16 故障入口三：注册资源缺失/无效不写文件（调用方继续签发前必须拿到有效身份）
		return fmt.Errorf("注册资源为空，拒绝写入账户文件（%s）", regName)
	}
	raw, err := json.Marshal(u.reg)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(m.acmeDir(), regName), raw, 0o600); err != nil {
		// CLOUD-16：写入失败必须传播——此前静默忽略，调用方以为已持久化
		return fmt.Errorf("保存 ACME 账户注册资源失败: %w", err)
	}
	return nil
}

// IssuePublicCert 面板 HTTPS 用：HTTP-01 给域名或 IP 签发公共免费 CA 证书（Let's Encrypt），
// 返回证书/私钥目录。签发标记 panel_tls：自动续期成功后经 panelHook 回写面板证书文件（免重启）。
// 独立于「SSL 证书」页的常规签发（那边支持多 CA/DNS-01/泛域名/测试环境）。
// IP 证书走 LE shortlived profile（约 6 天有效期），面板自动续期。
func (m *Module) IssuePublicCert(domain, email string) (string, error) {
	// CLOUD-18：面板签发入口写权威绑定记录（单一事实来源）——此后仅该域名的
	// 续期可以回写面板，历史托管标记的迟到续期被核验拒绝。
	if err := os.MkdirAll(m.acmeDir(), 0o700); err == nil {
		core.SetSetting(m.db, core.KPanelTLSBinding, domain)
	}
	return m.issueDomains("letsencrypt", []string{domain}, email, false, nil, "", "", "http01", true)
}

// certIntents 同域签发意图版本（CLOUD-17）：发布前核验发起请求仍是当前意图——
// HTTP 等待超时重试后，旧执行者的迟到结果不再覆盖同域目录。
var certIntents sync.Map // domain → 最新意图序号
var certIntentSeq atomic.Uint64

func takeCertIntent(domain string) uint64 {
	n := certIntentSeq.Add(1)
	certIntents.Store(domain, n)
	return n
}

func currentCertIntent(domain string) uint64 {
	v, _ := certIntents.Load(domain)
	if v == nil {
		return 0
	}
	return v.(uint64)
}

// nginxMu 串行化 HTTP-01 签发期间的 nginx 让位（stop→签发→start），避免并发续期交错启停。
var nginxMu sync.Mutex

// yieldNginx80 nginx 正在运行时临时停止以释放 80 端口（HTTP-01 挑战需要）；
// 返回恢复函数（未运行或停止失败时返回 nil，无需恢复）。
// CLOUD-05：is-active --quiet 在服务活跃时退出码 0 且**无任何 stdout**——必须依据
// 退出码判断；此前误判"stdout != active"会把正常运行中的 nginx 判为未运行，
// 让位失败导致独占监听的 HTTP-01 挑战必然失败。
func yieldNginx80(tag string) func() {
	_, _, err := execx.RunShell(tag, 10*time.Second, "systemctl is-active --quiet nginx")
	if err != nil {
		// 退出码非 0（inactive/failed）或执行失败：无需让位
		return nil
	}
	if _, _, err := execx.RunShell(tag, 30*time.Second, "systemctl stop nginx"); err != nil {
		return nil
	}
	slog.Info("ACME HTTP-01：临时停止 nginx 释放 80 端口")
	return func() {
		// 此前 _,_,_ 吞错：start 失败（或面板进程在签发中途死亡致 defer 丢失）
		// 后 nginx 停摆无人知晓，站点/反代持续不可用（2026-12-09 现场 nginx
		// 停摆近一小时）。必须显式告警。
		_, code, err := execx.RunShell(tag, 30*time.Second, "systemctl start nginx")
		if err != nil || code != 0 {
			slog.Warn("ACME HTTP-01 结束后恢复 nginx 失败，服务未启动，需人工检查", "exit", code, "err", err)
			return
		}
		// start 返回 0 不代表服务真 active（空 pid 文件残留等发行版怪癖），复验。
		if _, rcode, rerr := execx.RunShell(tag, 10*time.Second, "systemctl is-active --quiet nginx"); rerr != nil || rcode != 0 {
			slog.Warn("ACME HTTP-01 结束后 systemctl start nginx 已执行但服务未进入 active，需人工检查")
			return
		}
		slog.Info("ACME HTTP-01 完成，nginx 已恢复")
	}
}

// issueDomains 申请证书（阻塞，HTTP-01 需 80 端口可达面板所在服务器）。
// ca 为空默认 Let's Encrypt；EAB（kid/hmac）仅注册新账户时使用，已注册账户自动忽略。
// challenge：http01（默认，占 80）/ tlsalpn01（占 443）/ dns01（仅域名，不支持 IP）。
// IP 证书：仅 Let's Encrypt，强制 shortlived profile（短有效期 ~6 天），不支持 DNS 验证。
// panelTLS：面板 HTTPS 用证书（自动续期后回写面板证书文件）。
func (m *Module) issueDomains(ca string, domains []string, email string, staging bool, dns *dnsCfg, eabKid, eabHmac, challenge string, panelTLS bool) (string, error) {
	// DNS-01 凭据不可用拦截：CLOUD-08 引用制 DNS-01 证书续期时账户凭据读取失败且
	// 无签发时快照，renewDnsCfg 返回 nil——不拦截会退化走 HTTP-01：泛域名 HTTP-01
	// 必败，且 nginx 80 让位白折腾。显式报错走续期失败通知 + 30 分钟退避重试。
	if challenge == "dns01" && (dns == nil || dns.Provider == "") {
		return "", fmt.Errorf("DNS-01 验证凭据不可用（账户凭据读取失败且无签发时快照），请检查「域名解析」模块账户")
	}
	// CLOUD-17：登记本次签发意图——同域并发/超时重试后，旧执行者发布前核验失败
	// 即放弃发布，迟到结果不再覆盖同域目录。
	primary := domains[0]
	intent := takeCertIntent(primary)
	spec := FindCA(ca)
	ipCert := hasIPCert(domains)
	if ipCert {
		if spec.ID != "letsencrypt" {
			return "", fmt.Errorf("IP 证书目前仅 Let's Encrypt 支持，请将 CA 切换为 Let's Encrypt")
		}
		if dns != nil && dns.Provider != "" {
			return "", fmt.Errorf("IP 证书不支持 DNS 验证，请使用 HTTP-01（80 端口）或 TLS-ALPN-01（443 端口）")
		}
	}
	// HTTP-01 挑战占 80：nginx 反代 vhost 若正占用则临时让位（含自动续期路径——IP 证书
	// 短期续期必然走 http01，nginx 不让位时续期必然失败）。
	if dns == nil && challenge != "tlsalpn01" {
		nginxMu.Lock()
		restore := yieldNginx80("cert:http01")
		if restore != nil {
			defer func() {
				restore()
				nginxMu.Unlock()
			}()
		} else {
			nginxMu.Unlock()
		}
	}
	// CLOUD-15：先确定实际生效目录，账户文件按该目录分区——staging/生产/Google
	// 两套目录各自独立账户，测试账户 URI 不再被复用到生产目录。
	caDir := spec.Dir
	if staging && spec.DirStage != "" {
		caDir = spec.DirStage
	}
	// CLOUD-16：账户加载/注册/保存全程串行——并发首次创建会分叉账户身份
	//（仅在写 json 时加锁不能恢复已分叉的身份）；锁不含后续证书签发。
	acmeMu.Lock()
	u, err := m.ensureAccount(caDir, email, eabKid, eabHmac)
	if err != nil {
		acmeMu.Unlock()
		return "", err
	}
	cfg := lego.NewConfig(u)
	cfg.CADirURL = caDir
	// 证书私钥统一 RSA-4096：规避 P-256 潜在密码学安全风险（Chrome 拟自 2027-03-15 起
	// 不再信任 P-256 密钥的 CA 证书）。签发与自动续期共用本函数，一处即覆盖全部
	// ACME 路径（SSL 证书页 / 建站 DNS-01 / 面板 HTTPS 托管 / IP 证书）。
	cfg.Certificate.KeyType = certcrypto.RSA4096
	// LE 的 IP 证书拒绝 CSR 的 CommonName 含 IP（badCSR: "CSR contains IP address in
	// Common Name"，finalize 阶段才报、挑战已通过）——IP 证书置空 CN（IP 只进 SAN）；
	// 域名证书保持 CN=主域 不变，不影响存量签发。
	if ipCert {
		cfg.Certificate.DisableCommonName = true
	}
	client, err := lego.NewClient(cfg)
	if err != nil {
		acmeMu.Unlock() // CLOUD-16 锁纪律：acmeMu 持锁段内任一 error return 必须先解锁——漏一次即永久锁死
		return "", err
	}
	// 挑战类型：dns01（支持泛域名，经 DNS 服务商 API）；http01（占 80）；tlsalpn01（占 443）
	if dns != nil && dns.Provider != "" {
		p, cleanup, err := dnsProvider(dns)
		if err != nil {
			acmeMu.Unlock()
			return "", err
		}
		if err := client.Challenge.SetDNS01Provider(p, dns01.AddRecursiveNameservers([]string{"119.29.29.29:53", "223.5.5.5:53"})); err != nil {
			cleanup()
			acmeMu.Unlock()
			return "", err
		}
		defer cleanup()
	} else if challenge == "tlsalpn01" {
		if err := client.Challenge.SetTLSALPN01Provider(tlsalpn01.NewProviderServer("", "443")); err != nil {
			acmeMu.Unlock()
			return "", err
		}
	} else {
		if err := client.Challenge.SetHTTP01Provider(http01.NewProviderServer("", "80")); err != nil {
			acmeMu.Unlock()
			return "", err
		}
	}
	if u.reg == nil {
		var reg *registration.Resource
		var err error
		if eabKid != "" && eabHmac != "" {
			reg, err = client.Registration.RegisterWithExternalAccountBinding(registration.RegisterEABOptions{
				TermsOfServiceAgreed: true, Kid: eabKid, HmacEncoded: eabHmac,
			})
		} else {
			reg, err = client.Registration.Register(registration.RegisterOptions{TermsOfServiceAgreed: true})
		}
		if err != nil {
			// 密钥已注册过账户时改用解析
			if strings.Contains(strings.ToLower(err.Error()), "already exist") {
				if reg2, err2 := client.Registration.ResolveAccountByKey(); err2 == nil {
					reg = reg2
					err = nil
				}
			}
			if err != nil {
				acmeMu.Unlock()
				return "", fmt.Errorf("ACME 注册失败: %w", err)
			}
		}
		u.reg = reg
		// CLOUD-16：注册资源保存失败必须传播——静默忽略会让调用方以为已持久化
		if err := m.saveAccount(caDir, u); err != nil {
			acmeMu.Unlock()
			return "", err
		}
	}
	acmeMu.Unlock()
	res, err := client.Certificate.Obtain(certificate.ObtainRequest{Domains: domains, Bundle: true,
		Profile: profileStr(ipCert)})
	if err != nil {
		return "", fmt.Errorf("签发失败: %w", err)
	}
	// CLOUD-17：发布前意图核验——HTTP 等待已超时重试后，本次迟到结果不发布
	if currentCertIntent(primary) != intent {
		slog.Warn("证书签发结果因意图过期不发布（已有更新的签发请求）", "domain", primary, "ca", spec.ID)
		return "", fmt.Errorf("该域名的签发已被更新的请求取代，本次结果不发布")
	}
	meta := certMeta{Domains: domains, Source: "acme", Email: email, Staging: staging,
		CA: spec.ID, EABKid: eabKid, EABHmac: eabHmac, PanelTLS: panelTLS}
	if dns != nil && dns.Provider != "" {
		meta.Challenge = "dns01"
		meta.DNSProvider = dns.Provider
		meta.DNSAPIKey = dns.APIKey
		meta.DNSAPISecret = dns.APISecret
		meta.DNSFields = dns.Fields
		meta.DnsAccountID = dns.AccountID // CLOUD-08：账户引用（续期运行时取当前凭据）
	} else if challenge == "tlsalpn01" {
		meta.Challenge = "tlsalpn01"
	} else {
		meta.Challenge = "http01"
	}
	certDir, err := m.saveCert(primary, res.Certificate, res.PrivateKey, meta)
	if err != nil {
		return "", err
	}
	// 面板 HTTPS 证书：续期出的新证书立即回写面板路径（TLS 握手按 mtime 动态加载，免重启）
	if meta.PanelTLS && m.panelHook != nil {
		// CLOUD-18：权威绑定核验——仅当前面板仍绑定该证书时才回写；历史托管
		// 标记（切换后残留）的迟到续期不得覆盖当前选择。绑定缺失时惰性迁移。
		bound := core.GetSetting(m.db, core.KPanelTLSBinding)
		if bound == "" {
			if found := m.PanelManagedCert(); found != nil && len(found.Domains) > 0 {
				core.SetSetting(m.db, core.KPanelTLSBinding, found.Domains[0])
				bound = found.Domains[0]
			}
		}
		if bound == "" || bound != primary {
			slog.Warn("证书带面板托管标记但权威绑定已变更，跳过面板回写（CLOUD-18）", "cert", primary, "bound", bound)
		} else {
			m.panelHook(res.Certificate, res.PrivateKey)
		}
	}
	slog.Info("证书签发成功", "ca", spec.ID, "domains", strings.Join(domains, ","), "staging", staging)
	return certDir, nil
}

func (m *Module) issue(c *gin.Context) {
	var req struct {
		Domains      []string `binding:"required"`
		Email        string   `binding:"required,email"`
		Staging      bool     `json:"staging"`
		CA           string   `json:"ca"` // letsencrypt（默认）| zerossl | google | sslcom | litessl
		EABKid       string   `json:"eab_kid"`
		EABHmac      string   `json:"eab_hmac"`
		Challenge    string   `json:"challenge"` // http01（默认，占 80）| tlsalpn01（占 443）| dns01（不支持 IP）
		DNSProvider  string            `json:"dns_provider"`
		DNSAPIKey    string            `json:"dns_api_key"`
		DNSAPISecret string            `json:"dns_api_secret"`
		DNSFields    map[string]string `json:"dns_fields"`
		DNSAccountID uint              `json:"dns_account_id"` // 引用「域名解析」模块账户（CLOUD-08），优先于手填凭据
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	caSpec := FindCA(req.CA)
	if caSpec.EAB == "required" && (strings.TrimSpace(req.EABKid) == "" || strings.TrimSpace(req.EABHmac) == "") {
		core.Err(c, 400, caSpec.Name+" 需要填写 EAB KeyID 与 EAB HMAC Key（"+caSpec.Doc+"）")
		return
	}
	if req.EABKid != "" && req.EABHmac != "" {
		if err := decodeEABHmac(req.EABHmac); err != nil {
			core.Err(c, 400, err.Error())
			return
		}
	}
	// IP 证书前置校验：仅 LE、仅 http01/tlsalpn01（签发时双重校验，提前给出明确提示）
	if hasIPCert(req.Domains) {
		if caSpec.ID != "letsencrypt" {
			core.Err(c, 400, "IP 证书目前仅 Let's Encrypt 支持，请将 CA 切换为 Let's Encrypt")
			return
		}
		if req.Challenge == "dns01" {
			core.Err(c, 400, "IP 证书不支持 DNS 验证，请使用 HTTP-01（80 端口）或 TLS-ALPN-01（443 端口）")
			return
		}
	}
	for i := range req.Domains {
		req.Domains[i] = strings.ToLower(strings.TrimSpace(req.Domains[i]))
	}
	if err := validDomains(req.Domains); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Minute)
	defer cancel()
	done := make(chan struct{})
	var dir string
	var issueErr error
	// DNS-01 凭据在进签发 goroutine 前组装：账户引用读取失败可立即 400 反馈，
	// 不必等挑战流程走完才报错。
	var dns *dnsCfg
	if req.Challenge == `dns01` {
		if req.DNSAccountID > 0 {
			// CLOUD-08 引用制：凭据运行时取自「域名解析」模块账户（签发不落盘，
			// meta 记录 DnsAccountID——账户轮换密钥后自动续期仍取当前凭据）。
			var derr error
			if dns, derr = m.dnsCfgFromAccount(req.DNSAccountID); derr != nil {
				core.Err(c, 400, derr.Error())
				return
			}
		} else {
			dns = &dnsCfg{Provider: req.DNSProvider, APIKey: req.DNSAPIKey, APISecret: req.DNSAPISecret, Fields: req.DNSFields}
		}
	}
	go func() {
		defer close(done)
		dir, issueErr = m.issueDomains(req.CA, req.Domains, req.Email, req.Staging, dns, req.EABKid, req.EABHmac, req.Challenge, false)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		core.Err(c, 500, "签发超时")
		return
	}
	if issueErr != nil {
		core.Err(c, 500, issueErr.Error())
		return
	}
	core.OK(c, gin.H{"domain": req.Domains[0], "dir": absPath(dir)})
}

// ---- 建站自动签发（复用域名解析模块账户，DNS-01 验证） ----

// dnsAccountToLego 「域名解析」模块账户凭据 → lego DNS 服务商（重叠厂商键名映射，
// 对齐 cert 模块 dnsSpec.Fields 键名）。仅签发期间注入进程环境，凭据不落盘。
func dnsAccountToLego(provider string, f map[string]string) (string, map[string]string, error) {
	g := func(k string) string { return strings.TrimSpace(f[k]) }
	switch provider {
	case "aliyun":
		return "alidns", map[string]string{"api_key": g("access_key"), "api_secret": g("secret_key")}, nil
	case "tencentcloud":
		return "tencentcloud", map[string]string{"secret_id": g("secret_id"), "secret_key": g("secret_key")}, nil
	case "huaweicloud":
		m := map[string]string{"access_key": g("access_key"), "secret_key": g("secret_key")}
		if v := g("region"); v != "" {
			m["region"] = v
		} else {
			m["region"] = "cn-north-4" // lego 华为云 provider 必填 region（缺省报 HUAWEICLOUD_REGION missing），与解析模块默认一致
		}
		return "huaweicloud", m, nil
	case "baiducloud":
		return "baiducloud", map[string]string{"access_key": g("access_key"), "secret_key": g("secret_key")}, nil
	case "volcengine":
		return "volcengine", map[string]string{"access_key": g("access_key"), "secret_key": g("secret_key")}, nil
	case "cloudflare":
		return "cloudflare", map[string]string{"api_token": g("api_token")}, nil
	case "route53":
		m := map[string]string{"access_key": g("access_key"), "secret_key": g("secret_key")}
		if v := g("region"); v != "" {
			m["region"] = v
		}
		return "route53", m, nil
	case "azure":
		return "azuredns", map[string]string{
			"tenant_id": g("tenant_id"), "client_id": g("client_id"),
			"client_secret": g("client_secret"), "subscription_id": g("subscription_id"),
		}, nil
	}
	return "", nil, fmt.Errorf("DNS 服务商 %s 暂不支持证书自动签发（京东云等可在「SSL 证书」页手动签发）", provider)
}

// dnsCfgFromAccount 按「域名解析」模块账户 ID 组装 DNS-01 凭据（CLOUD-08 引用制）：
// 运行时解密账户当前凭据并映射为 lego 服务商；dnsCfg 携带账户引用（meta 记录
// DnsAccountID），后续自动续期仍运行时取凭据——账户轮换密钥后继续可用，
// 无需在证书侧重新配置。凭据不落盘、不回传前端。
func (m *Module) dnsCfgFromAccount(accountID uint) (*dnsCfg, error) {
	providerID, fields, err := dnsm.New(m.db, "").AccountCredentials(accountID)
	if err != nil {
		return nil, fmt.Errorf("读取 DNS 账户失败: %w", err)
	}
	legoID, vals, err := dnsAccountToLego(providerID, fields)
	if err != nil {
		return nil, err
	}
	return &dnsCfg{Provider: legoID, Fields: vals, AccountID: accountID}, nil
}

// issueAccount 建站流程自动签发：用「域名解析」模块的 DNS 账户凭据走 DNS-01 验证申请
// Let's Encrypt 证书——不占 80/443（nginx 不停机）、支持泛域名、与接入方式无关
// （CDN 加速下域名解析指向 CDN 也同样可用）。签发后凭据存 certMeta 供自动续期沿用。
func (m *Module) issueAccount(c *gin.Context) {
	var req struct {
		Domains      []string `binding:"required"`
		Email        string   `json:"email"`
		DnsAccountID uint     `json:"dns_account_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	var domains []string
	for _, d := range req.Domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" || net.ParseIP(d) != nil {
			continue // DNS-01 不支持 IP 记录（IP 证书仅 HTTP-01/TLS-ALPN-01）
		}
		domains = append(domains, d)
	}
	if len(domains) == 0 {
		core.Err(c, 400, "没有可签发的域名（DNS 验证不支持 IP，泛域名请写 *.example.com）")
		return
	}
	if err := validDomains(domains); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	// CLOUD-08：dnsCfg 携带账户引用（meta 记录 DnsAccountID，续期运行时取当前凭据）
	dns, err := m.dnsCfgFromAccount(req.DnsAccountID)
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()
	done := make(chan struct{})
	var dir string
	var issueErr error
	go func() {
		defer close(done)
		dir, issueErr = m.issueDomains("letsencrypt", domains, strings.TrimSpace(req.Email), false, dns, "", "", "dns01", false)
	}()
	select {
	case <-done:
	case <-ctx.Done():
			core.Err(c, 500, "签发已受理并转入后台继续执行；完成后可在证书列表查看结果（DNS 记录生效较慢时可能延迟数分钟，请勿重复发起同域签发）")
		return
	}
	if issueErr != nil {
		core.Err(c, 500, issueErr.Error())
		return
	}
	core.OK(c, gin.H{"domain": domains[0], "dir": absPath(dir), "domains": domains})
}

// ---- 到期监控与自动续期 ----

// renewDnsCfg 续期凭据解析（CLOUD-08）：优先按 meta.DnsAccountID 引用运行时取
// 「域名解析」模块当前凭据（账户轮换后继续可用）；引用缺失/读取失败回退签发时
// 快照（存量证书兼容，续期不中断）。返回 nil 表示非 DNS-01 续期。
func (m *Module) renewDnsCfg(meta certMeta) *dnsCfg {
	if meta.DnsAccountID > 0 {
		dm := dnsm.New(m.db, "")
		providerID, fields, err := dm.AccountCredentials(meta.DnsAccountID)
		if err == nil {
			if legoID, vals, lerr := dnsAccountToLego(providerID, fields); lerr == nil {
				return &dnsCfg{Provider: legoID, Fields: vals, AccountID: meta.DnsAccountID}
			}
		}
		slog.Warn("续期按账户引用取当前凭据失败，回退签发时快照", "account", meta.DnsAccountID, "err", err)
	}
	// 存量证书（仅快照）或引用失效：回退快照字段
	if meta.DNSProvider == "" {
		return nil
	}
	return &dnsCfg{Provider: meta.DNSProvider, APIKey: meta.DNSAPIKey, APISecret: meta.DNSAPISecret, Fields: meta.DNSFields}
}

// renewThresholdDays N13：续期阈值随有效期缩放——普通证书剩余 ≤30 天续期；短有效期
// 证书（如 IP 证书 ≈6 天）按有效期的 2/3（至少 1 天）触发，避免签完即处于"待续期"状态。
func renewThresholdDays(info Info) int {
	const fixed = 30
	if info.NotBefore.IsZero() || !info.NotAfter.After(info.NotBefore) {
		return fixed
	}
	lifetime := info.NotAfter.Sub(info.NotBefore)
	if d := int(lifetime.Hours() * 2 / 3 / 24); d > 0 && d < fixed {
		return d
	}
	return fixed
}

// needsRenew ACME 托管证书续期判定：剩余天数**低于或等于**阈值即触发。
// 此前为严格小于（<）：DaysLeft 是整数天数截断，剩 4 天整恰好等于 IP 证书
// 2/3 阈值时不满足 <，整个"剩 4 天"窗口（一天、4 轮巡检）都空转，拖到剩
// 3 天才续——即截图报障"剩 4 天没自动续"的根因。口径为 ≤阈值即续。
func needsRenew(info Info) bool {
	return info.DaysLeft <= renewThresholdDays(info) && info.DaysLeft > -30
}

func (m *Module) checkExpiry() {
	infos, metas := m.scan()
	for i, info := range infos {
		meta := metas[i]
		switch {
		case meta.Source == "acme" && needsRenew(info):
			// N13：续期尝试 24h 去重——短有效期证书（如 IP 证书 ≈6 天）签完即满足旧阈值 30 天，
			// 不去重时每次扫描（每 6 小时）都重签一次，既浪费也易触发 ACME 速率限制。
			if last, ok := m.alerted["renew:"+info.Domain]; ok && time.Since(last) < 24*time.Hour {
				continue
			}
			m.alerted["renew:"+info.Domain] = time.Now()
			slog.Info("证书即将到期，尝试自动续期", "domain", info.Domain, "days_left", info.DaysLeft)
			// 续期凭据（CLOUD-08）：优先按 meta.DnsAccountID 引用运行时取「域名解析」
			// 模块当前凭据（账户轮换后继续可用，不依赖长期明文快照）；引用缺失或
			// 读取失败时回退签发时快照（存量证书兼容，续期不中断）。
			var dns *dnsCfg
			if meta.DNSProvider != "" || meta.DnsAccountID > 0 {
				dns = m.renewDnsCfg(meta)
			}
			if _, err := m.issueDomains(meta.CA, meta.Domains, meta.Email, meta.Staging, dns, meta.EABKid, meta.EABHmac, meta.Challenge, meta.PanelTLS); err != nil {
				slog.Warn("证书自动续期失败", "domain", info.Domain, "err", err)
				// CLOUD-08：失败短退避——续期尝试去重键回拨，30 分钟后可重试
				//（短暂故障恢复后及时重试；成功续期仍维持 24h 去重防 ACME 速率限制）。
				m.alerted["renew:"+info.Domain] = time.Now().Add(-24*time.Hour + 30*time.Minute)
				// N13：失败通知 24h 去重，避免每轮扫描重复推送
				if last, ok := m.alerted["fail:"+info.Domain]; ok && time.Since(last) < 24*time.Hour {
					continue
				}
				m.alerted["fail:"+info.Domain] = time.Now()
				notify.Send(m.db, "证书续期失败: "+info.Domain,
					fmt.Sprintf("域名 %s 证书剩余 %d 天，自动续期失败: %v（30 分钟后自动重试）", info.Domain, info.DaysLeft, err))
			}
		case info.DaysLeft <= 15 && info.DaysLeft > -15:
			if last, ok := m.alerted[info.Domain]; ok && time.Since(last) < 7*24*time.Hour {
				continue
			}
			m.alerted[info.Domain] = time.Now()
			notify.Send(m.db, "证书即将到期: "+info.Domain,
				fmt.Sprintf("域名 %s 证书将于 %s 到期（剩余 %d 天），请及时更新", info.Domain,
					info.NotAfter.Format("2006-01-02"), info.DaysLeft))
		}
	}
}
