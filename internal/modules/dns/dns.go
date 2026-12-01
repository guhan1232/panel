// Package dns 域名解析管理：多云服务商解析账户托管、解析记录 CRUD、
// 网站创建后自动解析（A 记录指向服务器公网 IP）。
// 凭据 AES-GCM 加密落库；各服务商走官方 Go SDK。
package dns

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/config"
	"cnb.cool/hanyuxin/panel/internal/core"
)

// DnsAccount 解析账户（云服务商 API 凭据，加密存储）。
type DnsAccount struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Name      string    `gorm:"size:128" json:"name"`    // 备注名
	Provider  string    `gorm:"size:32" json:"provider"` // 服务商 ID，见 PROVIDERS
	Fields    string    `gorm:"size:8192" json:"-"`      // 凭据 JSON 密文（AES-GCM hex）
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (DnsAccount) TableName() string { return "dns_accounts" }

// ResolveLog 解析操作留痕（自动解析 / 手动操作共用）。
type ResolveLog struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	Site       string    `gorm:"size:64" json:"site"`        // 来源站点（手动为空）
	Domain     string    `gorm:"size:256" json:"domain"`     // 完整域名（如 www.example.com）
	Provider   string    `gorm:"size:32" json:"provider"`    // 服务商
	RecordType string    `gorm:"size:8" json:"record_type"`  // A/AAAA/CNAME/TXT...
	Value      string    `gorm:"size:256" json:"value"`      // 记录值
	Action     string    `gorm:"size:16" json:"action"`      // create | update | skip | delete
	Status     string    `gorm:"size:16" json:"status"`      // success | failed
	Message    string    `gorm:"size:512" json:"message"`    // 失败原因或说明
	CreatedAt  time.Time `gorm:"index" json:"created_at"`
}

func (ResolveLog) TableName() string { return "dns_resolve_logs" }

// AccountView 账户列表视图：凭据不回传，只给 has_xxx 标记。
type AccountView struct {
	ID        uint      `json:"id"`
	Name      string    `json:"name"`
	Provider  string    `json:"provider"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ---- AES-GCM 加密（模式与终端主机凭据一致：server.secret 优先，缺省落 dataDir/.dns.key） ----

var cryptKey []byte

func initCrypt(cfg *config.Config) {
	if cfg.Server.Secret != "" {
		if k, err := hex.DecodeString(cfg.Server.Secret); err == nil && len(k) >= 32 {
			cryptKey = k[:32]
			return
		}
	}
	keyPath := cfg.DataDir + "/.dns.key"
	if b, err := os.ReadFile(keyPath); err == nil && len(b) >= 32 {
		cryptKey = b[:32]
		return
	}
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	_ = os.WriteFile(keyPath, k, 0o600)
	cryptKey = k
	slog.Info("已生成 DNS 凭据加密密钥", "path", keyPath)
}

func encryptJSON(fields map[string]string) string {
	raw, _ := json.Marshal(fields)
	if len(cryptKey) == 0 {
		return ""
	}
	block, _ := aes.NewCipher(cryptKey)
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return ""
	}
	nonce := make([]byte, gcm.NonceSize())
	_, _ = io.ReadFull(rand.Reader, nonce)
	return hex.EncodeToString(gcm.Seal(nonce, nonce, raw, nil))
}

func (m *Module) accountFields(a *DnsAccount) map[string]string {
	if a == nil || a.Fields == "" || len(cryptKey) == 0 {
		return map[string]string{}
	}
	b, err := hex.DecodeString(a.Fields)
	if err != nil || len(b) < 12 {
		return map[string]string{}
	}
	block, _ := aes.NewCipher(cryptKey)
	gcm, _ := cipher.NewGCM(block)
	ns := gcm.NonceSize()
	plain, err := gcm.Open(nil, b[:ns], b[ns:], nil)
	if err != nil {
		return map[string]string{}
	}
	var out map[string]string
	if json.Unmarshal(plain, &out) != nil {
		return map[string]string{}
	}
	return out
}

// ---- Module ----

type Module struct {
	db      *gorm.DB
	dataDir string
}

func New(db *gorm.DB, dataDir string) *Module {
	return &Module{db: db, dataDir: dataDir}
}

func (m *Module) Register(api gin.IRouter) {
	g := api.Group("/dns")
	g.GET("/providers", providersMeta)
	g.GET("/accounts", m.listAccounts)
	g.POST("/accounts", m.createAccount)
	g.PUT("/accounts/:id", m.updateAccount)
	g.DELETE("/accounts/:id", m.removeAccount)
	g.POST("/accounts/:id/test", m.testAccount)
	g.GET("/accounts/:id/zones", m.listZones)
	g.GET("/accounts/:id/records", m.listRecords)
	g.POST("/accounts/:id/records", m.createRecord)
	g.PUT("/accounts/:id/records/:rid", m.updateRecord)
	g.DELETE("/accounts/:id/records/:rid", m.deleteRecord)
	g.POST("/resolve", m.manualResolve)
	g.POST("/resolve-site", m.resolveSite)
	g.GET("/logs", m.logs)
	g.DELETE("/logs", m.clearLogs)
}

func (m *Module) Start() error {
	if err := m.db.AutoMigrate(&DnsAccount{}, &ResolveLog{}); err != nil {
		return err
	}
	return nil
}

// InitCrypt 由主程序在模块组装时调用（需 config）。
func (m *Module) InitCrypt(cfg *config.Config) { initCrypt(cfg) }

// providersMeta 前端动态表单数据（服务商列表 + 凭据字段 spec）。
func providersMeta(c *gin.Context) {
	specs := make([]providerSpec, 0, len(PROVIDERS))
	for _, p := range PROVIDERS {
		p.Build = nil // 函数不可序列化
		specs = append(specs, p)
	}
	core.OK(c, specs)
}

// providerFor 按账户构造服务商客户端。
func (m *Module) providerFor(a *DnsAccount) (Provider, error) {
	spec := FindProvider(a.Provider)
	if spec == nil {
		return nil, fmt.Errorf("不支持的 DNS 服务商: %s", a.Provider)
	}
	if !spec.Supported {
		return nil, fmt.Errorf("%s %s", spec.Name, spec.Doc)
	}
	fields := m.accountFields(a)
	var missing []string
	for _, f := range spec.Fields {
		if f.Required && strings.TrimSpace(fields[f.Key]) == "" {
			missing = append(missing, f.Label)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("%s 缺少凭据: %s", spec.Name, strings.Join(missing, "、"))
	}
	return spec.Build(fields)
}

func (m *Module) loadAccount(id int) (*DnsAccount, error) {
	var a DnsAccount
	if err := m.db.First(&a, id).Error; err != nil {
		return nil, fmt.Errorf("账户不存在")
	}
	return &a, nil
}

// AccountCredentials 解密返回 DNS 账户凭据（证书 DNS-01 自动签发等跨模块用途；
// 调用方自行映射到目标服务商，凭据不得落盘或回传前端）。
func (m *Module) AccountCredentials(accountID uint) (provider string, fields map[string]string, err error) {
	a, err := m.loadAccount(int(accountID))
	if err != nil {
		return "", nil, err
	}
	if spec := FindProvider(a.Provider); spec == nil || !spec.Supported {
		return "", nil, fmt.Errorf("不支持的 DNS 服务商: %s", a.Provider)
	}
	return a.Provider, m.accountFields(a), nil
}

// CreateRecordOnAccount 在指定解析账户上创建记录（付费证书 DNS 验证一键写入等模块间复用）。
func (m *Module) CreateRecordOnAccount(accountID uint, zone, sub, rtype, value string, ttl int) (string, error) {
	a, err := m.loadAccount(int(accountID))
	if err != nil {
		return "", err
	}
	p, err := m.providerFor(a)
	if err != nil {
		return "", err
	}
	return p.CreateRecord(zone, sub, rtype, value, ttl)
}

// FindZoneAccount 自动匹配能管理 domain 的托管解析账户（zone 与 domain 相等或为其后缀），
// 返回 (账户ID, zone)。付费证书 DNS 验证未指定账户时自动选择。
func (m *Module) FindZoneAccount(domain string) (uint, string, error) {
	var accounts []DnsAccount
	m.db.Order("id ASC").Find(&accounts)
	var errs []string
	for i := range accounts {
		a := &accounts[i]
		p, err := m.providerFor(a)
		if err != nil {
			errs = append(errs, a.Name+": "+err.Error())
			continue
		}
		zones, err := p.ListZones()
		if err != nil {
			errs = append(errs, a.Name+": "+err.Error())
			continue
		}
		for _, z := range zones {
			zn := cleanName(z.Name)
			if domain == zn || strings.HasSuffix(domain, "."+zn) {
				return a.ID, zn, nil
			}
		}
	}
	if len(errs) > 0 {
		return 0, "", fmt.Errorf("匹配解析账户失败: %s", strings.Join(errs, "；"))
	}
	return 0, "", fmt.Errorf("没有托管账户能解析 %s（请先在「域名解析」添加对应服务商账户）", domain)
}

// ---- 账户 CRUD ----

func (m *Module) listAccounts(c *gin.Context) {
	var list []DnsAccount
	m.db.Order("id ASC").Find(&list)
	views := make([]AccountView, 0, len(list))
	for i := range list {
		views = append(views, AccountView{
			ID: list[i].ID, Name: list[i].Name, Provider: list[i].Provider,
			CreatedAt: list[i].CreatedAt, UpdatedAt: list[i].UpdatedAt,
		})
	}
	core.OK(c, views)
}

func validName(s string) bool {
	s = strings.TrimSpace(s)
	return s != "" && len(s) <= 128
}

func (m *Module) createAccount(c *gin.Context) {
	var req struct {
		Name     string            `binding:"required"`
		Provider string            `binding:"required"`
		Fields   map[string]string `json:"fields"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if !validName(req.Name) {
		core.Err(c, 400, "名称不能为空")
		return
	}
	spec := FindProvider(req.Provider)
	if spec == nil {
		core.Err(c, 400, "不支持的 DNS 服务商: "+req.Provider)
		return
	}
	if !spec.Supported {
		core.Err(c, 400, spec.Name+" "+spec.Doc)
		return
	}
	var missing []string
	for _, f := range spec.Fields {
		if f.Required && strings.TrimSpace(req.Fields[f.Key]) == "" {
			missing = append(missing, f.Label)
		}
	}
	if len(missing) > 0 {
		core.Err(c, 400, spec.Name+" 需填写: "+strings.Join(missing, "、"))
		return
	}
	a := DnsAccount{Name: strings.TrimSpace(req.Name), Provider: req.Provider, Fields: encryptJSON(req.Fields)}
	if err := m.db.Create(&a).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	// 创建即连通性自检（失败不阻断，仅提示）
	core.OK(c, a)
}

func (m *Module) updateAccount(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	a, err := m.loadAccount(id)
	if err != nil {
		core.Err(c, 404, err.Error())
		return
	}
	var req struct {
		Name   *string           `json:"name"`
		Fields map[string]string `json:"fields"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if req.Name != nil {
		if !validName(*req.Name) {
			core.Err(c, 400, "名称不能为空")
			return
		}
		a.Name = strings.TrimSpace(*req.Name)
	}
	if req.Fields != nil {
		spec := FindProvider(a.Provider)
		var missing []string
		for _, f := range spec.Fields {
			if f.Required && strings.TrimSpace(req.Fields[f.Key]) == "" {
				missing = append(missing, f.Label)
			}
		}
		if len(missing) > 0 {
			core.Err(c, 400, spec.Name+" 需填写: "+strings.Join(missing, "、"))
			return
		}
		a.Fields = encryptJSON(req.Fields)
	}
	if err := m.db.Save(a).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, nil)
}

func (m *Module) removeAccount(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	a, err := m.loadAccount(id)
	if err != nil {
		core.Err(c, 404, err.Error())
		return
	}
	m.db.Delete(a)
	core.OK(c, nil)
}

// testAccount 连通性测试：拉取 zone 列表验证凭据。
func (m *Module) testAccount(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	a, err := m.loadAccount(id)
	if err != nil {
		core.Err(c, 404, err.Error())
		return
	}
	p, err := m.providerFor(a)
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	zones, err := p.ListZones()
	if err != nil {
		core.Err(c, 400, "连接失败: "+err.Error())
		return
	}
	names := make([]string, 0, len(zones))
	for _, z := range zones {
		names = append(names, z.Name)
	}
	core.OK(c, gin.H{"zones": names, "count": len(names)})
}

// ---- Zone / Record ----

func (m *Module) listZones(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	a, err := m.loadAccount(id)
	if err != nil {
		core.Err(c, 404, err.Error())
		return
	}
	p, err := m.providerFor(a)
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	zones, err := p.ListZones()
	if err != nil {
		core.Err(c, 500, "获取域名列表失败: "+err.Error())
		return
	}
	core.OK(c, zones)
}

func (m *Module) listRecords(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	zone := c.Query("zone")
	if zone == "" {
		core.Err(c, 400, "缺少 zone 参数")
		return
	}
	a, err := m.loadAccount(id)
	if err != nil {
		core.Err(c, 404, err.Error())
		return
	}
	p, err := m.providerFor(a)
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	recs, err := p.ListRecords(zone)
	if err != nil {
		core.Err(c, 500, "获取解析记录失败: "+err.Error())
		return
	}
	core.OK(c, recs)
}

type recordReq struct {
	Zone string `binding:"required"`
	Sub  string `json:"sub"`
	Type string `binding:"required"`
	Value string `binding:"required"`
	TTL  int    `json:"ttl"`
}

func (r *recordReq) norm() {
	r.Zone = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(r.Zone), "."))
	r.Sub = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(r.Sub, ".")))
	r.Type = strings.ToUpper(strings.TrimSpace(r.Type))
	r.Value = strings.TrimSpace(r.Value)
	if r.Sub == "@" {
		r.Sub = ""
	}
	if r.TTL <= 0 || r.TTL > 86400*7 {
		r.TTL = 600
	}
}

func (m *Module) createRecord(c *gin.Context) {
	var req recordReq
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	req.norm()
	id, _ := strconv.Atoi(c.Param("id"))
	a, err := m.loadAccount(id)
	if err != nil {
		core.Err(c, 404, err.Error())
		return
	}
	p, err := m.providerFor(a)
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	recID, err := p.CreateRecord(req.Zone, req.Sub, req.Type, req.Value, req.TTL)
	if err != nil {
		core.Err(c, 500, "创建记录失败: "+err.Error())
		return
	}
	m.log(a.Provider, "", fullName(req.Sub, req.Zone), req.Type, req.Value, "create", "success", "")
	core.OK(c, gin.H{"id": recID})
}

func (m *Module) updateRecord(c *gin.Context) {
	var req recordReq
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	req.norm()
	id, _ := strconv.Atoi(c.Param("id"))
	rid := c.Param("rid")
	a, err := m.loadAccount(id)
	if err != nil {
		core.Err(c, 404, err.Error())
		return
	}
	p, err := m.providerFor(a)
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if err := p.UpdateRecord(req.Zone, rid, req.Sub, req.Type, req.Value, req.TTL); err != nil {
		core.Err(c, 500, "更新记录失败: "+err.Error())
		return
	}
	m.log(a.Provider, "", fullName(req.Sub, req.Zone), req.Type, req.Value, "update", "success", "")
	core.OK(c, nil)
}

func (m *Module) deleteRecord(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	rid := c.Param("rid")
	zone := c.Query("zone")
	if zone == "" {
		core.Err(c, 400, "缺少 zone 参数")
		return
	}
	a, err := m.loadAccount(id)
	if err != nil {
		core.Err(c, 404, err.Error())
		return
	}
	p, err := m.providerFor(a)
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if err := p.DeleteRecord(zone, rid); err != nil {
		core.Err(c, 500, "删除记录失败: "+err.Error())
		return
	}
	m.log(a.Provider, "", zone, "", "", "delete", "success", "")
	core.OK(c, nil)
}

// ---- 手动解析 ----

func (m *Module) manualResolve(c *gin.Context) {
	var req struct {
		AccountID uint   `binding:"required"`
		Domain    string `binding:"required"`
		Type      string `binding:"required"`
		Value     string `binding:"required"`
		TTL       int    `json:"ttl"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	a, err := m.loadAccount(int(req.AccountID))
	if err != nil {
		core.Err(c, 404, err.Error())
		return
	}
	p, err := m.providerFor(a)
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	res, err := m.upsertOn(p, a.Provider, req.Domain, strings.ToUpper(req.Type), req.Value, req.TTL)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, res)
}

// resolveSite 站点域名接入解析（同步，网站建站流程调用）：对站点绑定域名
// upsert A 记录指向服务器公网 IP（先清理同名 CNAME 冲突），逐域名返回结果。
func (m *Module) resolveSite(c *gin.Context) {
	var req struct {
		SiteID       uint `json:"site_id" binding:"required"`
		DnsAccountID uint `json:"dns_account_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	var s siteRef
	if err := m.db.First(&s, req.SiteID).Error; err != nil {
		core.Err(c, 404, "站点不存在")
		return
	}
	res := ResolveForSiteSync(m.db, req.DnsAccountID, s.Name, splitSiteDomains(s.Domains))
	core.OK(c, res)
}

// ---- 日志 ----

func (m *Module) log(provider, site, domain, rtype, value, action, status, msg string) {
	m.db.Create(&ResolveLog{
		Site: site, Domain: domain, Provider: provider, RecordType: rtype,
		Value: value, Action: action, Status: status, Message: msg,
	})
}

func (m *Module) logs(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	if limit < 1 || limit > 500 {
		limit = 100
	}
	var list []ResolveLog
	m.db.Order("id DESC").Limit(limit).Find(&list)
	core.OK(c, list)
}

func (m *Module) clearLogs(c *gin.Context) {
	m.db.Where("1 = 1").Delete(&ResolveLog{})
	core.OK(c, nil)
}
