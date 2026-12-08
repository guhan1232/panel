// Package paidcert 付费 SSL 证书（XinSSL 上游对接）：
//   - 账户配置：API Key 内置默认密钥开箱即用，加密落库（config.go，更换账户功能已取消）
//   - 官方价格同步：定时拉取官方价格作参考基准（pricing.go）；展示售价 = 官方价 + 服务费 10 元，
//     签发成交按官方价（不加价）
//   - 邀请码：用户须先兑换有效离线兑换码获得购买资格，未兑换下单被拦截（invite.go / invitecode.go）
//   - 产品浏览 / 询价 / 下单 / 验证挑战管理 / 签发导入托管证书库（products.go / orders.go / pem.go / sync.go）
//
// 上游接口经内嵌 SDK（internal/xinssl，/api/open/v1/paid）。
package paidcert

import (
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	certm "cnb.cool/hanyuxin/panel/internal/modules/cert"
	"cnb.cool/hanyuxin/panel/internal/xinssl"
)

// PaidOrder 本地订单跟踪表（上游订单的本地镜像，状态经「同步」刷新）。
type PaidOrder struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	OrderID     string    `gorm:"size:64;uniqueIndex" json:"order_id"` // XinSSL 证书编号（如 PCxxxx）
	ProductID   int       `json:"product_id"`
	ProductName string    `gorm:"size:128" json:"product_name"`
	Brand       string    `gorm:"size:64" json:"brand"`
	AuditType   string    `gorm:"size:16" json:"audit_type"`  // DV | OV | EV
	Domains     string    `gorm:"size:1024" json:"domains"`   // JSON 数组
	Months      int       `json:"months"`
	Validate    string    `gorm:"size:16" json:"validate"`    // dns | file | email
	Status      string    `gorm:"size:32" json:"status"`      // 上游状态（pending/issued/...）
	Amount      string    `gorm:"size:32" json:"amount"`      // 官方扣费金额（参考基准，尽力提取）
	SaleAmount  string    `gorm:"size:32" json:"sale_amount"` // 成交金额（官方价，签发不加价；展示口径另见 pricing.SalePrice）
	InviteCode  string    `gorm:"size:64" json:"invite_code"` // 下单用户兑换的邀请码（溯源）
	CertDir     string    `gorm:"size:256" json:"cert_dir"`   // 导入托管证书库后的目录
	Challenge   string    `gorm:"type:text" json:"-"`         // 最近一次验证挑战快照（JSON）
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

// Register 登录态路由：余额 / 产品 / 询价 / 价格表 / 邀请码兑换 / 订单全流程。
func (m *Module) Register(api gin.IRouter) {
	g := api.Group("/paidcert")
	g.GET("/balance", m.balance)
	g.GET("/products", m.products)
	g.POST("/quote", m.quote)
	g.GET("/domain-emails", m.domainEmails)
	g.GET("/pricing", m.pricing)
	g.GET("/invite/status", m.inviteStatus)
	g.POST("/invite/redeem", m.inviteRedeem)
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

// RegisterAdmin 管理路由：离线兑换码密钥录入、官方价格手动同步。
func (m *Module) RegisterAdmin(api gin.IRouter) {
	g := api.Group("/paidcert")
	g.GET("/invite-key", m.inviteKeyGet)
	g.POST("/invite-key", m.inviteKeySave)
	g.POST("/pricing/sync", m.pricingSync)
}

func (m *Module) Start() error {
	if err := m.db.AutoMigrate(&PaidOrder{}, &PaidProductPrice{}, &InviteRedemption{}); err != nil {
		return err
	}
	go m.loopOrderSync()
	go m.loopPriceSync()
	return nil
}

// client 构建 XinSSL 上游客户端（按加密落库的账户配置；CLOUD-01：未配置时
// 明确报错引导管理员配置，不再回退内置共享凭据——编译常量随二进制分发不受
// AES-GCM 保护）。
func (m *Module) client() (*xinssl.Client, error) {
	cfg := m.loadCfg()
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("尚未配置 XinSSL API Key（付费证书服务需要管理员在 /paidcert/config 填写账户密钥并保存；内置共享凭据已按安全要求移除）")
	}
	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		base = defaultBaseURL
	}
	return xinssl.NewClient(cfg.APIKey, base), nil
}

// ---- 通用工具 ----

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

