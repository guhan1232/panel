// Package cdn CDN 加速（恒枢云 SCDN）：网站创建时一键上 CDN。
// 自动创建 CDN 站点（回源本机/自定义）、上传绑定面板托管证书、
// 委托 DNS 模块把加速域名 CNAME 到 CDN 分配值（清理同名 A 记录）。
// API 密钥 AES-GCM 加密落库（模式与 DNS 模块一致）。
// API 文档：https://www.hscsdn.cn/api/index.html
package cdn

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/config"
	"cnb.cool/hanyuxin/panel/internal/core"
	dnsm "cnb.cool/hanyuxin/panel/internal/modules/dns"
	"cnb.cool/hanyuxin/panel/internal/selfcert"
)

// CdnSite CDN 站点绑定：面板站点域名 ↔ 恒枢云 CDN 站点。
type CdnSite struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	SiteID        uint      `gorm:"index" json:"site_id"`             // 面板站点 ID（sites.id）
	Domain        string    `gorm:"size:256" json:"domain"`           // 加速域名
	CdnSiteID     int64     `json:"cdn_site_id"`                      // 恒枢云站点 ID（0=创建失败待重试）
	Cname         string    `gorm:"size:256" json:"cname"`            // 系统分配的 CNAME 目标
	PackageID     int64     `gorm:"default:0" json:"package_id"`      // 基础套餐 ID（0=系统自动选取套餐）
	SoldPackageID int64     `gorm:"default:0" json:"sold_package_id"` // 本次购买记录 ID（同款多份购买消歧，0=未指定）
	Enabled       bool      `json:"enabled"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func (CdnSite) TableName() string { return "cdn_sites" }

// panelSite sites 表只读投影（避免反向依赖 website 模块）。
type panelSite struct {
	ID      uint   `gorm:"primaryKey"`
	Name    string
	Domains string
	SSLCert string
	SSLKey  string
}

func (panelSite) TableName() string { return "sites" }

// ---- AES-GCM 加密（模式与 DNS 模块一致：server.secret 优先，缺省落 dataDir/.cdn.key） ----

var cryptKey []byte

func initCrypt(cfg *config.Config) {
	if cfg.Server.Secret != "" {
		if k, err := hex.DecodeString(cfg.Server.Secret); err == nil && len(k) >= 32 {
			cryptKey = k[:32]
			return
		}
	}
	keyPath := cfg.DataDir + "/.cdn.key"
	if b, err := os.ReadFile(keyPath); err == nil && len(b) >= 32 {
		cryptKey = b[:32]
		return
	}
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	_ = os.WriteFile(keyPath, k, 0o600)
	cryptKey = k
	slog.Info("已生成 CDN 凭据加密密钥", "path", keyPath)
}

func encryptSecret(s string) string {
	raw, _ := json.Marshal(map[string]string{"key": s})
	if len(cryptKey) == 0 {
		return ""
	}
	block, err := aes.NewCipher(cryptKey)
	if err != nil {
		return ""
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return ""
	}
	nonce := make([]byte, gcm.NonceSize())
	_, _ = io.ReadFull(rand.Reader, nonce)
	return hex.EncodeToString(gcm.Seal(nonce, nonce, raw, nil))
}

func decryptSecret(s string) string {
	if s == "" || len(cryptKey) == 0 {
		return ""
	}
	b, err := hex.DecodeString(s)
	if err != nil || len(b) < 12 {
		return ""
	}
	block, _ := aes.NewCipher(cryptKey)
	gcm, _ := cipher.NewGCM(block)
	ns := gcm.NonceSize()
	plain, err := gcm.Open(nil, b[:ns], b[ns:], nil)
	if err != nil {
		return ""
	}
	var out map[string]string
	if json.Unmarshal(plain, &out) != nil {
		return ""
	}
	return out["key"]
}

type Module struct {
	db      *gorm.DB
	dataDir string
}

func New(db *gorm.DB, dataDir string) *Module { return &Module{db: db, dataDir: dataDir} }

// InitCrypt 由主程序在模块组装时调用（需 config）。
func (m *Module) InitCrypt(cfg *config.Config) { initCrypt(cfg) }

func (m *Module) Start() error { return m.db.AutoMigrate(&CdnSite{}) }

func (m *Module) Register(api gin.IRouter) {
	g := api.Group("/cdn")
	g.GET("/status", m.status)
	g.POST("/key", m.saveKey)
	g.DELETE("/key", m.clearKey)
	g.GET("/bindings", m.allBindings)
	g.GET("/sites/:siteID", m.siteBindings)
	g.POST("/sites/:siteID", m.configure)
	g.POST("/sites/:siteID/cname", m.syncCname)
	g.POST("/sites/:siteID/push-cert", m.pushCert)
	g.POST("/sites/:siteID/refresh", m.refresh)
	g.DELETE("/sites/:siteID", m.destroy)
}

// ---- 密钥 ----

func (m *Module) apiKey() string {
	return decryptSecret(core.GetSetting(m.db, core.KCdnKey))
}

// status CDN 服务状态：密钥配置/有效性、账号、已购套餐、服务器公网 IP（默认回源）。
func (m *Module) status(c *gin.Context) {
	out := gin.H{"configured": false, "valid": false, "server_ip": publicIPv4()}
	key := m.apiKey()
	if key == "" {
		core.OK(c, out)
		return
	}
	out["configured"] = true
	cl := NewClient(key)
	u, err := cl.Me()
	if err != nil {
		out["error"] = err.Error()
		core.OK(c, out)
		return
	}
	out["valid"] = true
	out["username"] = u["username"]
	if pkgs, err := cl.Packages(); err == nil {
		out["packages"] = pkgs
	}
	core.OK(c, out)
}

func (m *Module) saveKey(c *gin.Context) {
	var req struct {
		Key string `binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	key := strings.TrimSpace(req.Key)
	cl := NewClient(key)
	u, err := cl.Me()
	if err != nil {
		core.Err(c, 400, "密钥校验失败: "+err.Error())
		return
	}
	if err := core.SetSetting(m.db, core.KCdnKey, encryptSecret(key)); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"username": u["username"]})
}

func (m *Module) clearKey(c *gin.Context) {
	if err := core.SetSetting(m.db, core.KCdnKey, ""); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, nil)
}

// ---- 绑定 ----

func (m *Module) allBindings(c *gin.Context) {
	var list []CdnSite
	m.db.Order("id ASC").Find(&list)
	core.OK(c, list)
}

func (m *Module) siteBindings(c *gin.Context) {
	siteID, _ := strconv.Atoi(c.Param("siteID"))
	var list []CdnSite
	m.db.Where("site_id = ?", siteID).Order("id ASC").Find(&list)
	core.OK(c, list)
}

// ---- 一键配置 ----

type configItem struct {
	Domain    string   `json:"domain"`
	Action    string   `json:"action"` // created | exists | failed
	CdnSiteID int64    `json:"cdn_site_id"`
	Cname     string   `json:"cname"`
	Error     string   `json:"error,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
}

// configure 站点一键上 CDN（幂等：已有绑定的域名跳过）：
// 每个绑定域名创建恒枢云站点 →（站点配了托管证书时）上传证书并绑定 →
// 选了 DNS 账户时后台自动写 CNAME（异步，结果见解析日志）。
func (m *Module) configure(c *gin.Context) {
	siteID, _ := strconv.Atoi(c.Param("siteID"))
	var req struct {
		PackageID      int64  `json:"package_id"`       // 基础套餐 ID（0=系统自动选取套餐）
		SoldPackageID  int64  `json:"sold_package_id"`  // 本次购买记录 ID（同款多份购买时必须指定其一）
		OriginAddr     string `json:"origin_addr"`
		OriginProtocol string `json:"origin_protocol"` // http | https | follow（空=follow）
		ForceHTTPS     bool   `json:"force_https"`
		DnsAccountID   uint   `json:"dns_account_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	var ps panelSite
	if err := m.db.First(&ps, siteID).Error; err != nil {
		core.Err(c, 404, "站点不存在")
		return
	}
	key := m.apiKey()
	if key == "" {
		core.Err(c, 400, "未配置恒枢云 API 密钥")
		return
	}
	proto := strings.TrimSpace(req.OriginProtocol)
	if proto == "" {
		proto = "follow"
	}
	if proto != "http" && proto != "https" && proto != "follow" {
		core.Err(c, 400, "回源协议仅支持 http / https / follow")
		return
	}
	addr := strings.TrimSpace(req.OriginAddr)
	if addr == "" {
		addr = publicIPv4()
	}
	if addr == "" {
		core.Err(c, 400, "未探测到服务器公网 IPv4，请手动填写回源地址（如服务器有公网 IPv4 直填即可）")
		return
	}
	domains := cdnDomains(ps.Domains)
	if len(domains) == 0 {
		core.Err(c, 400, "站点没有可加速的域名（泛域名/纯 IP 不支持）")
		return
	}
	if len(domains) > 20 {
		core.Err(c, 400, fmt.Sprintf("域名数超过上限（%d 个），请精简后重试", len(domains)))
		return
	}

	cl := NewClient(key)
	items := make([]configItem, 0, len(domains))
	var pairs []dnsm.CnamePair
	var certPEM, keyPEM string
	if ps.SSLCert != "" && ps.SSLKey != "" {
		// 站点已配托管证书：读出后按域名上传绑定，保证 CDN 边缘 HTTPS 可用
		if b, err := os.ReadFile(ps.SSLCert); err == nil {
			certPEM = string(b)
		}
		if b, err := os.ReadFile(ps.SSLKey); err == nil {
			keyPEM = string(b)
		}
	}
	for _, d := range domains {
		item := configItem{Domain: d}
		// 幂等：已有绑定重跑只补建新域名/修 DNS；用户改选套餐/购买记录时换绑
		// （上游文档：修改接口支持 package_id+sold_package_id 双字段改绑，无需删站重建
		// ——2026-12-10 用户 #28 建成后想换 #43 的场景）。
		var exist CdnSite
		if err := m.db.Where("site_id = ? AND domain = ?", siteID, d).First(&exist).Error; err == nil && exist.CdnSiteID > 0 {
			item.Action, item.CdnSiteID, item.Cname = "exists", exist.CdnSiteID, exist.Cname
			if needsRebound(exist, req.PackageID, req.SoldPackageID) {
				updates := map[string]any{"package_id": req.PackageID}
				if req.SoldPackageID > 0 {
					updates["sold_package_id"] = req.SoldPackageID
				}
				if _, uerr := cl.UpdateSite(exist.CdnSiteID, updates); uerr != nil {
					item.Warnings = append(item.Warnings, "换绑套餐失败（站点保留原绑定）: "+uerr.Error())
				} else if detail, derr := cl.SiteDetail(exist.CdnSiteID); derr != nil {
					// 详情读不到：按所选值落本地，下次应用时再次核对
					m.db.Model(&exist).Updates(map[string]any{"package_id": req.PackageID, "sold_package_id": req.SoldPackageID})
					item.Warnings = append(item.Warnings, "已提交换绑（上游核验失败，下次应用时自动重核）")
				} else {
					bound := toInt64(detail["sold_package_id"])
					if bound > 0 && req.SoldPackageID > 0 && bound != req.SoldPackageID {
						item.Warnings = append(item.Warnings, fmt.Sprintf("上游实际绑定购买记录 #%d 与所选 #%d 不一致，请到恒枢云控制台核对", bound, req.SoldPackageID))
					} else {
						item.Warnings = append(item.Warnings, fmt.Sprintf("已换绑到购买记录 #%d（套餐 #%d，CNAME 不变）", bound, req.PackageID))
						m.db.Model(&exist).Updates(map[string]any{"package_id": req.PackageID, "sold_package_id": bound})
					}
				}
			}
			items = append(items, item)
			pairs = append(pairs, dnsm.CnamePair{Domain: d, Cname: exist.Cname})
			continue
		}
		payload := map[string]any{
			"domain":          d,
			"origins":         []map[string]any{{"addr": addr, "weight": 1, "status": true}},
			"origin_protocol": proto,
			"https_enabled":   true,
			"force_https":     req.ForceHTTPS,
		}
		if req.PackageID > 0 {
			payload["package_id"] = req.PackageID
			// 同款套餐多份购买记录时上游仅在唯一候选时自动绑定，其余必须明确选择（2026-12-10 报障）；
			// 文档语义：package_id=基础套餐，sold_package_id=本次购买记录，两值须对应。
			if req.SoldPackageID > 0 {
				payload["sold_package_id"] = req.SoldPackageID
			}
		}
		site, ignored, err := cl.CreateSite(payload)
		if err != nil {
			item.Action, item.Error = "failed", err.Error()
			items = append(items, item)
			continue
		}
		item.Action = "created"
		item.CdnSiteID = toInt64(site["id"])
		item.Cname = str(site["cname"], "")
		if len(ignored) > 0 {
			item.Warnings = append(item.Warnings, "未生效字段: "+strings.Join(ignored, "、"))
		}
		// 上传站点证书（幂等，按域名替换）并绑定到 CDN 站点
		if certPEM != "" && keyPEM != "" {
			certID, cerr := cl.UploadCert(d, certPEM, keyPEM)
			if cerr != nil {
				item.Warnings = append(item.Warnings, "证书上传失败（CDN 站点已创建，HTTPS 需在上游控制台绑定证书）: "+cerr.Error())
			} else if item.CdnSiteID > 0 {
				if ig, uerr := cl.UpdateSite(item.CdnSiteID, map[string]any{"cert_id": certID, "https_enabled": true}); uerr != nil {
					item.Warnings = append(item.Warnings, "证书绑定失败: "+uerr.Error())
				} else if len(ig) > 0 {
					item.Warnings = append(item.Warnings, "证书绑定未生效字段: "+strings.Join(ig, "、"))
				}
			}
		}
		// 以保存响应核对实际绑定（文档要求：HTTP 成功不能替代对所选购买记录的核验）
		if req.SoldPackageID > 0 {
			if bound := toInt64(site["sold_package_id"]); bound > 0 && bound != req.SoldPackageID {
				item.Warnings = append(item.Warnings, fmt.Sprintf("上游实际绑定购买记录 #%d 与所选 #%d 不一致，请到恒枢云控制台核对", bound, req.SoldPackageID))
			}
		}
		row := CdnSite{SiteID: uint(siteID), Domain: d, CdnSiteID: item.CdnSiteID, Cname: item.Cname, PackageID: req.PackageID, SoldPackageID: req.SoldPackageID, Enabled: true}
		if err := m.db.Create(&row).Error; err != nil {
			item.Warnings = append(item.Warnings, "绑定记录保存失败: "+err.Error())
		}
		items = append(items, item)
		if item.Cname != "" {
			pairs = append(pairs, dnsm.CnamePair{Domain: d, Cname: item.Cname})
		}
	}
	// DNS 接入解析（同步执行，失败不阻断 CDN 站点开通）：CNAME 指向 CDN 分配值，清理同名 A/AAAA 记录
	var dnsItems []dnsm.ResolveItem
	if req.DnsAccountID > 0 && len(pairs) > 0 {
		dnsItems = dnsm.CnameForSiteSync(m.db, req.DnsAccountID, ps.Name, pairs)
	}
	core.OK(c, gin.H{"items": items, "dns": dnsItems})
}

// needsRebound 判断已有 CDN 绑定是否需要按本次所选换绑（套餐/购买记录任一变化）。
// 未选套餐（packageID<=0）时保持原绑定不动。
func needsRebound(exist CdnSite, packageID, soldPackageID int64) bool {
	if packageID <= 0 {
		return false
	}
	return exist.PackageID != packageID || (soldPackageID > 0 && exist.SoldPackageID != soldPackageID)
}

// cdnDomains 站点绑定域名里可加速的部分：跳过泛域名/纯 IP/非法形态。
func cdnDomains(raw string) []string {

	fields := strings.FieldsFunc(raw, func(r rune) bool { return r == ' ' || r == ',' || r == ';' || r == '\n' })
	var out []string
	seen := map[string]bool{}
	for _, f := range fields {
		d := strings.ToLower(strings.TrimSpace(f))
		if d == "" || !strings.Contains(d, ".") || strings.HasPrefix(d, "*.") || net.ParseIP(d) != nil || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}

// syncCname 重新同步 CNAME 解析（选 DNS 账户，后台执行）。
func (m *Module) syncCname(c *gin.Context) {
	siteID, _ := strconv.Atoi(c.Param("siteID"))
	var req struct {
		DnsAccountID uint `binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	var list []CdnSite
	m.db.Where("site_id = ? AND cdn_site_id > 0", siteID).Find(&list)
	if len(list) == 0 {
		core.Err(c, 400, "该站点还没有生效的 CDN 绑定")
		return
	}
	ps := panelSite{Name: fmt.Sprintf("site-%d", siteID)}
	_ = m.db.First(&ps, siteID).Error // 名字仅用于解析日志留痕，查不到用占位
	pairs := make([]dnsm.CnamePair, 0, len(list))
	for _, b := range list {
		pairs = append(pairs, dnsm.CnamePair{Domain: b.Domain, Cname: b.Cname})
	}
	res := dnsm.CnameForSiteSync(m.db, req.DnsAccountID, ps.Name, pairs)
	failed := 0
	for _, it := range res {
		if it.Status == "failed" {
			failed++
		}
	}
	core.OK(c, gin.H{"synced": len(res), "failed": failed, "items": res})
}

// pushCert 将站点当前托管证书上传恒枢云并绑定到全部 CDN 绑定
// （建站接入、证书签发/续期/手动上传后的链路同步共用入口，见 PushCertForSite）。
func (m *Module) pushCert(c *gin.Context) {
	siteID, _ := strconv.Atoi(c.Param("siteID"))
	items, err := PushCertForSite(m.db, uint(siteID))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	okCount := 0
	for _, it := range items {
		if v, _ := it["ok"].(bool); v {
			okCount++
		}
	}
	core.OK(c, gin.H{"items": items, "ok": okCount})
}

// PushCertForSite 证书链路同步的可复用入口：读取站点托管证书上传恒枢云并绑定到
// 全部 CDN 绑定（上传按域名幂等，同域名原地替换）。供 Web 流程与证书模块
// （续期/手动上传后自动推送边缘）共用。无绑定/无证书时返回空结果。
func PushCertForSite(db *gorm.DB, siteID uint) ([]gin.H, error) {
	m := New(db, "")
	var ps panelSite
	if err := m.db.First(&ps, siteID).Error; err != nil {
		return nil, fmt.Errorf("站点不存在")
	}
	if ps.SSLCert == "" || ps.SSLKey == "" {
		return []gin.H{}, nil // 站点未配证书：无事可做（不算错误）
	}
	certPEM, err1 := os.ReadFile(ps.SSLCert)
	keyPEM, err2 := os.ReadFile(ps.SSLKey)
	if err1 != nil || err2 != nil {
		return nil, fmt.Errorf("读取证书文件失败（证书可能已被删除）")
	}
	key := m.apiKey()
	if key == "" {
		return nil, fmt.Errorf("未配置恒枢云 API 密钥")
	}
	var list []CdnSite
	m.db.Where("site_id = ? AND cdn_site_id > 0", siteID).Find(&list)
	if len(list) == 0 {
		return []gin.H{}, nil // 未接入 CDN：无事可做
	}
	return m.uploadBindCert(string(certPEM), string(keyPEM), list), nil
}

// uploadBindCert 证书 PEM 上传恒枢云并绑定到给定 CDN 绑定（幂等）。
func (m *Module) uploadBindCert(certPEM, keyPEM string, list []CdnSite) []gin.H {
	key := m.apiKey()
	if key == "" {
		out := make([]gin.H, 0, len(list))
		for _, b := range list {
			out = append(out, gin.H{"domain": b.Domain, "ok": false, "error": "未配置恒枢云 API 密钥"})
		}
		return out
	}
	cl := NewClient(key)
	items := make([]gin.H, 0, len(list))
	for _, b := range list {
		certID, err := cl.UploadCert(b.Domain, certPEM, keyPEM)
		if err == nil {
			var ig []string
			ig, err = cl.UpdateSite(b.CdnSiteID, map[string]any{"cert_id": certID, "https_enabled": true})
			if err == nil {
				item := gin.H{"domain": b.Domain, "ok": true}
				if len(ig) > 0 {
					item["warn"] = "绑定未生效字段: " + strings.Join(ig, "、")
				}
				items = append(items, item)
				continue
			}
		}
		items = append(items, gin.H{"domain": b.Domain, "ok": false, "error": err.Error()})
	}
	return items
}

// refresh 缓存刷新：urls 为空时默认刷新各绑定域名首页（https://<domain>/）。
func (m *Module) refresh(c *gin.Context) {
	siteID, _ := strconv.Atoi(c.Param("siteID"))
	var req struct {
		Urls []string `json:"urls"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	key := m.apiKey()
	if key == "" {
		core.Err(c, 400, "未配置恒枢云 API 密钥")
		return
	}
	urls := req.Urls
	if len(urls) == 0 {
		var list []CdnSite
		m.db.Where("site_id = ? AND cdn_site_id > 0", siteID).Find(&list)
		for _, b := range list {
			urls = append(urls, "https://"+b.Domain+"/")
		}
	}
	if len(urls) == 0 {
		core.Err(c, 400, "没有可刷新的域名")
		return
	}
	if err := NewClient(key).RefreshCache(urls); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"count": len(urls)})
}

// destroy 删除该站点的全部 CDN 绑定（恒枢云侧站点一并删除，不可撤销）。
// 密钥失效/删除失败时仅删本地绑定并逐条返回原因。
func (m *Module) destroy(c *gin.Context) {
	siteID, _ := strconv.Atoi(c.Param("siteID"))
	deleted, errs := DestroyForSite(m.db, uint(siteID))
	core.OK(c, gin.H{"deleted": deleted, "errors": errs})
}

// DestroyForSite 删除链路的可复用入口：删除面板站点对应的全部恒枢云 CDN 站点并清除本地绑定。
// 供 CDN 管理端点与网站删除链路共用。未配置密钥时仅清本地绑定并把原因计入 errs。
func DestroyForSite(db *gorm.DB, siteID uint) (deleted int, errs []string) {
	m := New(db, "")
	var list []CdnSite
	m.db.Where("site_id = ?", siteID).Find(&list)
	if len(list) == 0 {
		return 0, nil
	}
	if key := m.apiKey(); key != "" {
		cl := NewClient(key)
		for _, b := range list {
			if b.CdnSiteID <= 0 {
				// 无远端资源（创建失败待重试的本地残留）：直接清除，无孤儿风险
				m.db.Delete(&b)
				continue
			}
			// 实测语义（恒枢云）：证书被站点占用时删证书报 cert_in_use；删站点不受证书影响
			// 且会自动解绑。故顺序=先读绑定证书 ID → 删站点 → 删证书（避免账户残留孤儿证书）。
			var certID int64
			if d, err := cl.SiteDetail(b.CdnSiteID); err == nil {
				certID = toInt64(d["cert_id"])
			} else {
				slog.Warn("CDN 清理：读取站点详情失败（直接删站点）", "site", b.CdnSiteID, "err", err)
			}
			if err := cl.DeleteSite(b.CdnSiteID); err != nil {
				errs = append(errs, b.Domain+": "+err.Error())
				// CLOUD-10：远端删除失败保留绑定（remote ID/归属/域名）作为待清理依据，
				// 下次清理重试——此前无条件清空本地绑定，远端孤儿从此无从追踪。
				continue
			}
			deleted++
			m.db.Delete(&b) // CLOUD-10：远端确认删除成功才清除本地绑定
			if certID > 0 {
				if derr := cl.DeleteCert(certID); derr != nil {
					// cert_in_use（证书被其他站点共用）等场景仅告警：站点已删，不影响删除结果
					slog.Warn("CDN 清理：删除证书失败", "site", b.CdnSiteID, "cert", certID, "err", derr)
				}
			}
		}
	} else {
		errs = append(errs, "未配置 API 密钥，恒枢云侧站点未删除——本地清理依据已保留，配置密钥后重新删除站点或清理即可重试")
	}
	return deleted, errs
}

// ---- 辅助 ----

// publicIPv4 回源默认地址：严格公网 IPv4（用户指定默认 IPv4；CDN 回源走 v4 兼容性最好，
// 探测链路含外部服务出口探测，NAT 云机同样能拿到真实公网 IPv4）。探测不到返回空串，绝不回退 IPv6。
func publicIPv4() string {
	for _, ip := range selfcert.PublicIPs() {
		if ip.To4() != nil {
			return ip.String()
		}
	}
	return ""
}
