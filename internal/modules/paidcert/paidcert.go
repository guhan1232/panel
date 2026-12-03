// Package paidcert XinSSL 付费 SSL 证书：账户配置（API Key AES-GCM 加密落库）、
// 产品浏览与询价、下单（扣账户余额）、DNS/文件/邮箱验证挑战管理、
// 签发后一键导入托管证书库（联动 nginx reload 与 CDN 推送）。
// 上游接口经内嵌 SDK（internal/xinssl，/api/open/v1/paid）。
package paidcert

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
	certm "cnb.cool/hanyuxin/panel/internal/modules/cert"
	dnsm "cnb.cool/hanyuxin/panel/internal/modules/dns"
	"cnb.cool/hanyuxin/panel/internal/xinssl"
)

// KXinSSLCfg Setting 键：XinSSL 账户配置（AES-GCM 加密后的 hex）。
const KXinSSLCfg = "paidcert_xinssl_json"

// defaultBaseURL XinSSL 站点根地址缺省值（可在配置中覆盖）。
// 注意：www.xinssl.com 无 DNS 解析记录，站点与开放接口都在主域 xinssl.com。
const defaultBaseURL = "https://xinssl.com"

// defaultAPIKey 内置付费接口密钥（私有仓库分发，开箱即用；可在 /paidcert/config 覆盖）。
const defaultAPIKey = "xssl_f3bd45fe65bc457e57f99cfa363d46c196c97420ae9030a9"

type xinsslCfg struct {
	APIKey  string `json:"api_key"`
	BaseURL string `json:"base_url"`
}

// PaidOrder 本地订单跟踪表（上游订单的本地镜像，状态经「同步」刷新）。
type PaidOrder struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	OrderID     string    `gorm:"size:64;uniqueIndex" json:"order_id"` // XinSSL 证书编号（如 PCxxxx）
	ProductID   int       `json:"product_id"`
	ProductName string    `gorm:"size:128" json:"product_name"`
	Brand       string    `gorm:"size:64" json:"brand"`
	AuditType   string    `gorm:"size:16" json:"audit_type"` // DV | OV | EV
	Domains     string    `gorm:"size:1024" json:"domains"`  // JSON 数组
	Months      int       `json:"months"`
	Validate    string    `gorm:"size:16" json:"validate"`  // dns | file | email
	Status      string    `gorm:"size:32" json:"status"`    // 上游状态（pending/issued/...）
	Amount      string    `gorm:"size:32" json:"amount"`    // 实际扣费金额（尽力提取）
	CertDir     string    `gorm:"size:256" json:"cert_dir"` // 导入托管证书库后的目录
	Challenge   string    `gorm:"type:text" json:"-"`       // 最近一次验证挑战快照（JSON）
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (PaidOrder) TableName() string { return "paid_cert_orders" }

type certImporter interface {
	ImportCert(certPEM, keyPEM []byte, source string) (*certm.ImportResult, error)
}

type Module struct {
	db      *gorm.DB
	dataDir string
	cert    certImporter
}

func New(db *gorm.DB, dataDir string, certMod *certm.Module) *Module {
	initCrypt(dataDir)
	return &Module{db: db, dataDir: dataDir, cert: certMod}
}

func (m *Module) Register(api gin.IRouter) {
	g := api.Group("/paidcert")
	g.GET("/config", m.getConfig)
	g.POST("/config", m.saveConfig)
	g.GET("/balance", m.balance)
	g.GET("/products", m.products)
	g.POST("/quote", m.quote)
	g.GET("/domain-emails", m.domainEmails)
	g.GET("/orders", m.listOrders)
	g.POST("/orders", m.createOrder)
	g.DELETE("/orders/:id", m.removeOrder)
	g.GET("/orders/:id/challenge", m.challenge)
	g.POST("/orders/:id/sync", m.syncOrder)
	g.POST("/orders/:id/verify", m.verifyOrder)
	g.POST("/orders/:id/cancel", m.cancelOrder)
	g.POST("/orders/:id/check-way", m.changeCheckWay)
	g.POST("/orders/:id/resend-email", m.resendEmail)
	g.POST("/orders/:id/dns-record", m.addDNSRecord)
	g.POST("/orders/:id/import", m.importCert)
	g.GET("/orders/:id/download", m.downloadZip)
}

func (m *Module) Start() error {
	if err := m.db.AutoMigrate(&PaidOrder{}); err != nil {
		return err
	}
	// 后台自动同步：每 10 分钟刷新未终态订单状态；已签发且未导入的自动导入托管证书库
	go func() {
		time.Sleep(2 * time.Minute)
		for {
			m.autoSync()
			time.Sleep(10 * time.Minute)
		}
	}()
	return nil
}

// ---- AES-GCM 加密（与 DNS 模块同模式：密钥文件 dataDir/.paidcert.key，0600） ----

var cryptKey []byte

func initCrypt(dataDir string) {
	keyPath := filepath.Join(dataDir, ".paidcert.key")
	if b, err := os.ReadFile(keyPath); err == nil && len(b) >= 32 {
		cryptKey = b[:32]
		return
	}
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	_ = os.WriteFile(keyPath, k, 0o600)
	cryptKey = k
	slog.Info("已生成 XinSSL 配置加密密钥", "path", keyPath)
}

func encryptString(plain string) string {
	if len(cryptKey) == 0 || plain == "" {
		return ""
	}
	block, _ := aes.NewCipher(cryptKey)
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return ""
	}
	nonce := make([]byte, gcm.NonceSize())
	_, _ = io.ReadFull(rand.Reader, nonce)
	return hex.EncodeToString(gcm.Seal(nonce, nonce, []byte(plain), nil))
}

func decryptString(hexStr string) string {
	if hexStr == "" || len(cryptKey) == 0 {
		return ""
	}
	b, err := hex.DecodeString(hexStr)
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
	return string(plain)
}

// loadCfg 读取（解密）XinSSL 账户配置；未配置时回退内置默认密钥（开箱即用）。
func (m *Module) loadCfg() xinsslCfg {
	var cfg xinsslCfg
	raw := core.GetSetting(m.db, KXinSSLCfg)
	if raw != "" {
		if plain := decryptString(raw); plain != "" {
			_ = json.Unmarshal([]byte(plain), &cfg)
		}
	}
	if cfg.APIKey == "" {
		cfg.APIKey = defaultAPIKey
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	// 存量兼容：www.xinssl.com 无 DNS 解析记录（历史默认值），统一归一化到主域
	if strings.Contains(cfg.BaseURL, "//www.xinssl.com") {
		cfg.BaseURL = strings.Replace(cfg.BaseURL, "//www.xinssl.com", "//xinssl.com", 1)
	}
	return cfg
}

// saveCfg 加密持久化 XinSSL 账户配置。
func (m *Module) saveCfg(cfg xinsslCfg) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return core.SetSetting(m.db, KXinSSLCfg, encryptString(string(raw)))
}

// ---- 配置 ----

func (m *Module) client() (*xinssl.Client, error) {
	cfg := m.loadCfg()
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("尚未配置 XinSSL API Key（请先填写账户密钥并保存）")
	}
	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		base = defaultBaseURL
	}
	return xinssl.NewClient(cfg.APIKey, base), nil
}

func (m *Module) getConfig(c *gin.Context) {
	cfg := m.loadCfg()
	out := gin.H{"has_key": cfg.APIKey != "", "base_url": cfg.BaseURL, "default_base_url": defaultBaseURL}
	if cfg.APIKey != "" {
		k := cfg.APIKey
		if len(k) > 12 {
			out["api_key_masked"] = k[:8] + "****" + k[len(k)-4:]
		} else {
			out["api_key_masked"] = "****"
		}
	}
	core.OK(c, out)
}

type saveCfgReq struct {
	APIKey  string `json:"api_key"`
	BaseURL string `json:"base_url"`
}

func (m *Module) saveConfig(c *gin.Context) {
	var req saveCfgReq
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	cfg := m.loadCfg()
	if key := strings.TrimSpace(req.APIKey); key != "" {
		if !strings.HasPrefix(key, "xssl_") {
			core.Err(c, 400, "API Key 格式应为 xssl_ 开头（XinSSL 密钥）")
			return
		}
		cfg.APIKey = key
	}
	if req.BaseURL != "" || req.APIKey != "" {
		// 传空且是显式保存时保留原值；非空时 trim
		if strings.TrimSpace(req.BaseURL) != "" {
			cfg.BaseURL = strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
		}
	}
	if err := m.saveCfg(cfg); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	// 保存后立即验证可用性（拉余额）
	if cl, err := m.client(); err == nil {
		if _, err := cl.GetBalance(); err != nil {
			core.OK(c, gin.H{"saved": true, "check": "failed", "check_msg": err.Error()})
			return
		}
		core.OK(c, gin.H{"saved": true, "check": "ok"})
		return
	}
	core.OK(c, gin.H{"saved": true})
}

// ---- 上游查询 ----

func (m *Module) balance(c *gin.Context) {
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	data, err := cl.GetBalance()
	if err != nil {
		core.Err(c, 500, apiErrMsg(err))
		return
	}
	core.OK(c, data)
}

func (m *Module) products(c *gin.Context) {
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	query := map[string]string{}
	for _, k := range []string{"page", "page_size", "audit_type", "brand_key", "keyword"} {
		if v := c.Query(k); v != "" {
			query[k] = v
		}
	}
	// 上游限制 page_size ≤ 50（超出返回 422），这里统一钳制
	if ps, err := strconv.Atoi(query["page_size"]); err != nil || ps <= 0 || ps > 50 {
		query["page_size"] = "50"
	}
	data, err := cl.ListProducts(query)
	if err != nil {
		core.Err(c, 500, apiErrMsg(err))
		return
	}
	core.OK(c, data)
}

type quoteReq struct {
	ProductID int      `json:"product_id" binding:"required"`
	Domains   []string `json:"domains" binding:"required"`
	Months    int      `json:"months"`
}

func (m *Module) quote(c *gin.Context) {
	var req quoteReq
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if req.Months <= 0 {
		req.Months = 12
	}
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	data, err := cl.Quote(req.ProductID, req.Domains, req.Months)
	if err != nil {
		core.Err(c, 500, apiErrMsg(err))
		return
	}
	core.OK(c, data)
}

func (m *Module) domainEmails(c *gin.Context) {
	domain := c.Query("domain")
	if domain == "" {
		core.Err(c, 400, "缺少 domain 参数")
		return
	}
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	data, err := cl.GetDomainEmails(domain)
	if err != nil {
		core.Err(c, 500, apiErrMsg(err))
		return
	}
	core.OK(c, data)
}

// ---- 订单 ----

func (m *Module) listOrders(c *gin.Context) {
	var rows []PaidOrder
	m.db.Order("id DESC").Limit(200).Find(&rows)
	core.OK(c, rows)
}

// removeOrder 仅删除本地订单记录（不影响 XinSSL 账户中的订单）。
func (m *Module) removeOrder(c *gin.Context) {
	row, ok := m.loadOrder(c)
	if !ok {
		return
	}
	m.db.Delete(row)
	core.OK(c, nil)
}

type createOrderReq struct {
	ProductID   int            `json:"product_id" binding:"required"`
	ProductName string         `json:"product_name"`
	Brand       string         `json:"brand"`
	AuditType   string         `json:"audit_type"`
	Domains     []string       `json:"domains" binding:"required"`
	Validate    string         `json:"validate" binding:"required"`
	Months      int            `json:"months"`
	EmailSuffix string         `json:"email_suffix"`
	Extra       map[string]any `json:"extra"` // OV/EV 联系人与公司信息等字段透传
}

func (m *Module) createOrder(c *gin.Context) {
	var req createOrderReq
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	req.Validate = strings.ToLower(strings.TrimSpace(req.Validate))
	switch req.Validate {
	case "dns", "file", "email":
	default:
		core.Err(c, 400, "验证方式仅支持 dns / file / email")
		return
	}
	if req.Months <= 0 {
		req.Months = 12
	}
	for i := range req.Domains {
		req.Domains[i] = strings.ToLower(strings.TrimSpace(req.Domains[i]))
	}
	if len(req.Domains) == 0 {
		core.Err(c, 400, "请填写域名")
		return
	}
	extra := req.Extra
	if extra == nil {
		extra = map[string]any{}
	}
	// CSR 默认由平台托管生成（签发后可直接取回证书与私钥）
	if _, ok := extra["csr_mode"]; !ok {
		extra["csr_mode"] = "auto"
	}
	if req.EmailSuffix != "" {
		extra["email_suffix"] = req.EmailSuffix
	}
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	data, err := cl.CreateOrder(req.ProductID, req.Domains, req.Validate, req.Months, extra)
	if err != nil {
		core.Err(c, 500, apiErrMsg(err))
		return
	}
	dm, _ := data.(map[string]any)
	orderID := asString(dm, "order_id", "id", "order_no")
	if orderID == "" {
		core.Err(c, 500, "上游未返回订单号")
		return
	}
	status := asString(dm, "status", "order_status")
	if status == "" {
		status = "pending"
	}
	domJSON, _ := json.Marshal(req.Domains)
	row := PaidOrder{
		OrderID: orderID, ProductID: req.ProductID, ProductName: req.ProductName,
		Brand: req.Brand, AuditType: req.AuditType, Domains: string(domJSON),
		Months: req.Months, Validate: req.Validate, Status: status, Amount: asString(dm, "amount", "price", "total"),
	}
	if err := m.db.Create(&row).Error; err != nil {
		// 本地已存在（历史重复下单）：更新并继续
		m.db.Where("order_id = ?", orderID).First(&row)
	}
	// 立即拉取一次验证挑战快照
	if data2, err := cl.GetChallenge(orderID); err == nil {
		if raw, err := json.Marshal(data2); err == nil {
			row.Challenge = string(raw)
			m.db.Model(&row).Updates(map[string]any{"challenge": row.Challenge})
		}
	}
	core.OK(c, gin.H{"order": row, "data": dm})
}

func (m *Module) loadOrder(c *gin.Context) (*PaidOrder, bool) {
	id, _ := atoi64(c.Param("id"))
	var row PaidOrder
	if err := m.db.First(&row, id).Error; err != nil {
		core.Err(c, 404, "订单不存在")
		return nil, false
	}
	return &row, true
}

// syncOrder 同步上游订单状态与验证挑战快照。
func (m *Module) syncOrder(c *gin.Context) {
	row, ok := m.loadOrder(c)
	if !ok {
		return
	}
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	data, err := cl.GetOrder(row.OrderID)
	if err != nil {
		core.Err(c, 500, apiErrMsg(err))
		return
	}
	dm, _ := data.(map[string]any)
	updates := map[string]any{}
	if s := asString(dm, "status", "order_status"); s != "" && s != row.Status {
		updates["status"] = s
		row.Status = s
	}
	if a := asString(dm, "amount", "price", "total"); a != "" && row.Amount == "" {
		updates["amount"] = a
		row.Amount = a
	}
	if ch, err := cl.GetChallenge(row.OrderID); err == nil {
		if raw, err := json.Marshal(ch); err == nil {
			updates["challenge"] = string(raw)
			row.Challenge = string(raw)
		}
	}
	if len(updates) > 0 {
		m.db.Model(row).Updates(updates)
	}
	// 已签发且未导入 → 自动导入托管证书库
	if isIssued(row.Status) && row.CertDir == "" {
		if dir, err := m.doImport(cl, row); err == nil {
			slog.Info("付费证书已签发并导入托管证书库", "order", row.OrderID, "dir", dir)
		} else {
			slog.Warn("付费证书签发后自动导入失败", "order", row.OrderID, "err", err)
		}
	}
	core.OK(c, gin.H{"order": row, "data": dm})
}

func (m *Module) challenge(c *gin.Context) {
	row, ok := m.loadOrder(c)
	if !ok {
		return
	}
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	data, err := cl.GetChallenge(row.OrderID)
	if err != nil {
		core.Err(c, 500, apiErrMsg(err))
		return
	}
	if raw, err := json.Marshal(data); err == nil {
		m.db.Model(row).Update("challenge", string(raw))
	}
	core.OK(c, data)
}

func (m *Module) verifyOrder(c *gin.Context) {
	row, ok := m.loadOrder(c)
	if !ok {
		return
	}
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	data, err := cl.VerifyOrder(row.OrderID)
	if err != nil {
		core.Err(c, 500, apiErrMsg(err))
		return
	}
	// 触发后立即同步一次状态
	if od, err := cl.GetOrder(row.OrderID); err == nil {
		if dm, _ := od.(map[string]any); dm != nil {
			if s := asString(dm, "status", "order_status"); s != "" {
				m.db.Model(row).Update("status", s)
				row.Status = s
			}
		}
	}
	core.OK(c, gin.H{"order": row, "data": data})
}

func (m *Module) cancelOrder(c *gin.Context) {
	row, ok := m.loadOrder(c)
	if !ok {
		return
	}
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	data, err := cl.CancelOrder(row.OrderID)
	if err != nil {
		core.Err(c, 500, apiErrMsg(err))
		return
	}
	if od, err := cl.GetOrder(row.OrderID); err == nil {
		if dm, _ := od.(map[string]any); dm != nil {
			if s := asString(dm, "status", "order_status"); s != "" {
				m.db.Model(row).Update("status", s)
			}
		}
	}
	core.OK(c, data)
}

type checkWayReq struct {
	Validate    string `json:"validate" binding:"required"`
	EmailSuffix string `json:"email_suffix"`
	Domain      string `json:"domain"`
}

func (m *Module) changeCheckWay(c *gin.Context) {
	row, ok := m.loadOrder(c)
	if !ok {
		return
	}
	var req checkWayReq
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	data, err := cl.ChangeCheckWay(row.OrderID, req.Validate, req.EmailSuffix, req.Domain)
	if err != nil {
		core.Err(c, 500, apiErrMsg(err))
		return
	}
	m.db.Model(row).Update("validate", strings.ToLower(strings.TrimSpace(req.Validate)))
	core.OK(c, data)
}

type resendEmailReq struct {
	EmailSuffix string `json:"email_suffix"`
}

func (m *Module) resendEmail(c *gin.Context) {
	row, ok := m.loadOrder(c)
	if !ok {
		return
	}
	var req resendEmailReq
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	data, err := cl.ResendEmail(row.OrderID, req.EmailSuffix)
	if err != nil {
		core.Err(c, 500, apiErrMsg(err))
		return
	}
	core.OK(c, data)
}

// addDNSRecord DNS 验证一键写入：把验证记录写入面板托管的解析账户。
// dns_account_id=0 时自动匹配能解析该域名的账户。
func (m *Module) addDNSRecord(c *gin.Context) {
	var req struct {
		DnsAccountID uint   `json:"dns_account_id"`
		Host         string `json:"host" binding:"required"` // 如 _acme-challenge.example.com
		Value        string `json:"value" binding:"required"`
		Zone         string `json:"zone"` // 可选显式指定
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(req.Host), "."), "."))
	dm := dnsm.New(m.db, "")
	zone := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(req.Zone), "."))
	accountID := req.DnsAccountID
	if accountID == 0 || zone == "" {
		accID, z, err := dm.FindZoneAccount(host)
		if err != nil {
			core.Err(c, 400, err.Error())
			return
		}
		if accountID == 0 {
			accountID = accID
		}
		if zone == "" {
			zone = z
		}
	}
	sub := strings.TrimSuffix(host, "."+zone)
	if sub == zone || sub == "" {
		sub = ""
	}
	recID, err := dm.CreateRecordOnAccount(accountID, zone, sub, "TXT", req.Value, 600)
	if err != nil {
		core.Err(c, 500, "写入 DNS 记录失败: "+err.Error())
		return
	}
	core.OK(c, gin.H{"record_id": recID, "zone": zone, "sub": sub, "host": host, "account_id": accountID})
}

// ---- 证书导入 ----

func (m *Module) importCert(c *gin.Context) {
	row, ok := m.loadOrder(c)
	if !ok {
		return
	}
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	dir, err := m.doImport(cl, row)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"order": row, "dir": dir})
}

// doImport 拉取上游签发的证书并导入托管证书库（复用 cert 模块校验与联动链路）。
func (m *Module) doImport(cl *xinssl.Client, row *PaidOrder) (string, error) {
	data, err := cl.GetCertificate(row.OrderID)
	if err != nil {
		return "", fmt.Errorf("%s", apiErrMsg(err))
	}
	certPEM, keyPEM, err := extractPEMBundle(data)
	if err != nil {
		return "", fmt.Errorf("上游证书 PEM 损坏: %w", err)
	}
	if certPEM == "" {
		return "", fmt.Errorf("上游响应中未找到证书 PEM")
	}
	if keyPEM == "" {
		return "", fmt.Errorf("上游响应中未找到私钥 PEM（订单若使用自带 CSR 请改为手动下载 zip 导入）")
	}
	res, err := m.cert.ImportCert([]byte(certPEM), []byte(keyPEM), "xinssl")
	if err != nil {
		return "", err
	}
	row.CertDir = res.Dir
	m.db.Model(row).Updates(map[string]any{"cert_dir": res.Dir, "status": "issued"})
	return res.Dir, nil
}

func (m *Module) downloadZip(c *gin.Context) {
	row, ok := m.loadOrder(c)
	if !ok {
		return
	}
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	raw, err := cl.DownloadZip(row.OrderID)
	if err != nil {
		core.Err(c, 500, apiErrMsg(err))
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"xinssl-%s.zip\"", row.OrderID))
	c.Data(http.StatusOK, "application/zip", raw)
}

// ---- 后台自动同步 ----

func (m *Module) autoSync() {
	var rows []PaidOrder
	if err := m.db.Where("cert_dir = ''").Order("id DESC").Limit(50).Find(&rows).Error; err != nil {
		return
	}
	if len(rows) == 0 {
		return
	}
	cl, err := m.client()
	if err != nil {
		return // 未配置时静默
	}
	for i := range rows {
		row := &rows[i]
		if isFinal(row.Status) {
			continue
		}
		od, err := cl.GetOrder(row.OrderID)
		if err != nil {
			continue
		}
		dm, _ := od.(map[string]any)
		s := asString(dm, "status", "order_status")
		updates := map[string]any{}
		if s != "" && s != row.Status {
			updates["status"] = s
			row.Status = s
		}
		if ch, err := cl.GetChallenge(row.OrderID); err == nil {
			if raw, err := json.Marshal(ch); err == nil {
				updates["challenge"] = string(raw)
			}
		}
		if len(updates) > 0 {
			m.db.Model(row).Updates(updates)
		}
		if isIssued(row.Status) && row.CertDir == "" {
			if dir, err := m.doImport(cl, row); err == nil {
				slog.Info("付费证书已签发并自动导入托管证书库", "order", row.OrderID, "dir", dir)
			} else {
				slog.Warn("付费证书自动导入失败", "order", row.OrderID, "err", err)
			}
		}
	}
}

// ---- 工具 ----

func apiErrMsg(err error) string {
	if ae, ok := err.(*xinssl.APIError); ok {
		if ae.Code != 0 && ae.Code != ae.HTTPStatus {
			return fmt.Sprintf("XinSSL 错误(%d): %s", ae.Code, ae.Message)
		}
		return "XinSSL: " + ae.Message
	}
	return err.Error()
}

func asString(dm map[string]any, keys ...string) string {
	if dm == nil {
		return ""
	}
	for _, k := range keys {
		if v, ok := dm[k]; ok {
			switch t := v.(type) {
			case string:
				if t != "" {
					return t
				}
			case float64:
				return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", t), "0"), ".")
			case map[string]any, []any:
				continue
			default:
				return fmt.Sprintf("%v", v)
			}
		}
	}
	return ""
}

func isIssued(status string) bool {
	switch strings.ToLower(status) {
	case "issued", "complete", "completed", "active", "success":
		return true
	}
	return false
}

func isFinal(status string) bool {
	s := strings.ToLower(status)
	if isIssued(s) {
		return true
	}
	switch s {
	case "cancel", "cancelled", "canceled", "refund", "refunded", "failed", "rejected", "expired":
		return true
	}
	return false
}

func atoi64(s string) (int64, int) {
	var n int64
	var neg bool
	if s == "" {
		return 0, 0
	}
	for i, ch := range s {
		if i == 0 && ch == '-' {
			neg = true
			continue
		}
		if ch < '0' || ch > '9' {
			return n, 0
		}
		n = n*10 + int64(ch-'0')
	}
	if neg {
		n = -n
	}
	return n, len(s)
}

// extractPEMBundle 从上游证书响应的任意结构中提取证书链与私钥 PEM：
// 兼容 map（常见键 cert/certificate/fullchain/private_key/key 等）、纯 PEM 字符串、嵌套结构。
func extractPEMBundle(v any) (certPEM, keyPEM string, err error) {
	var texts []string
	collectTexts(v, &texts, 0)
	seenCerts := map[string]bool{}
	for _, t := range texts {
		c, k, err := splitPEMBundle(t)
		if err != nil {
			return "", "", err
		}
		// 上游可能把叶子、链分开，也可能同时返回 cert 和 fullchain。
		for rest := []byte(c); len(rest) > 0; {
			block, remaining := pem.Decode(rest)
			encoded := string(pem.EncodeToMemory(block))
			if !seenCerts[encoded] {
				certPEM += encoded
				seenCerts[encoded] = true
			}
			rest = remaining
		}
		if k != "" && keyPEM == "" {
			keyPEM = k
		}
	}
	return certPEM, keyPEM, nil
}

func collectTexts(v any, out *[]string, depth int) {
	if depth > 6 || v == nil {
		return
	}
	switch t := v.(type) {
	case string:
		if strings.Contains(t, "-----BEGIN") {
			*out = append(*out, t)
		}
	case map[string]any:
		// 完整链优先，确定性遍历，避免 map 顺序随机及同字段重复收集。
		seen := map[string]bool{}
		for _, k := range []string{"fullchain", "fullchain_pem", "cert", "certificate", "cert_pem", "chain", "ca_bundle", "pem",
			"key", "private_key", "key_pem", "privkey", "privkey_pem"} {
			collectTexts(t[k], out, depth+1)
			seen[k] = true
		}
		var keys []string
		for k := range t {
			if !seen[k] {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			collectTexts(t[k], out, depth+1)
		}
	case []any:
		for _, vv := range t {
			collectTexts(vv, out, depth+1)
		}
	}
}

// splitPEMBundle 把含混合 PEM 块的文本拆分为证书链与私钥（保持原顺序拼接证书）。
func splitPEMBundle(s string) (certPEM, keyPEM string, err error) {
	rest := bytes.TrimSpace([]byte(s))
	begin := []byte("-----BEGIN ")
	for len(rest) > 0 {
		if !bytes.HasPrefix(rest, begin) {
			return "", "", fmt.Errorf("PEM 块外存在无效内容")
		}
		// pem.Decode 会跳过损坏块寻找下一个有效块，因此一次只给它一个候选块。
		end := len(rest)
		if next := bytes.Index(rest[len(begin):], begin); next >= 0 {
			end = len(begin) + next
		}
		block, trailing := pem.Decode(rest[:end])
		if block == nil || len(bytes.TrimSpace(trailing)) != 0 {
			return "", "", fmt.Errorf("PEM 块不完整或编码无效")
		}
		encoded := string(pem.EncodeToMemory(block))
		switch block.Type {
		case "CERTIFICATE":
			if _, err := x509.ParseCertificate(block.Bytes); err != nil {
				return "", "", fmt.Errorf("证书解析失败: %w", err)
			}
			certPEM += encoded
		case "RSA PRIVATE KEY", "EC PRIVATE KEY", "PRIVATE KEY":
			var err error
			switch block.Type {
			case "RSA PRIVATE KEY":
				_, err = x509.ParsePKCS1PrivateKey(block.Bytes)
			case "EC PRIVATE KEY":
				_, err = x509.ParseECPrivateKey(block.Bytes)
			case "PRIVATE KEY":
				_, err = x509.ParsePKCS8PrivateKey(block.Bytes)
			}
			if err != nil {
				return "", "", fmt.Errorf("私钥解析失败 (%s): %w", block.Type, err)
			}
			if keyPEM == "" {
				keyPEM = encoded
			}
		default:
			if strings.Contains(block.Type, "PRIVATE KEY") {
				return "", "", fmt.Errorf("不支持的私钥类型: %s", block.Type)
			}
			// 公钥、CSR 等其它完整 PEM 块不作为证书或私钥导入。
		}
		rest = bytes.TrimSpace(rest[end:])
	}
	return certPEM, keyPEM, nil
}
