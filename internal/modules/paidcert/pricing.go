// pricing.go 官方价格同步与售价体系：
//   - 定时 / 手动从 XinSSL 官方拉取产品价格，作为参考基准落库（PaidProductPrice）
//   - 展示售价 = 官方价 + 服务费（PriceMarkup，固定 10 元人民币）——仅对外展示口径；
//     签发成交按官方价（不加价，见 orders.go / sync.go）
//   - 询价返回同时给出官方金额与展示售价，前端做对比展示
package paidcert

import (
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/xinssl"
)

// KPricingSyncedAt Setting 键：官方价格最近同步时间（RFC3339）。
const KPricingSyncedAt = "paidcert_pricing_synced_at"

// PriceMarkup 服务费（元）：售价 = 官方价 + 10 元人民币（统一加价）。
const PriceMarkup = 10.0

// priceKeys 产品对象中价格字段的候选键（与前端 productField('price') 口径一致）。
var priceKeys = []string{"price", "sale_price", "amount", "current_price"}

// PaidProductPrice 产品价格表（官方参考价 + 加价后售价，每产品一行，同步时刷新）。
type PaidProductPrice struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	ProductID     int       `gorm:"uniqueIndex" json:"product_id"`
	ProductName   string    `gorm:"size:128" json:"product_name"`
	Brand         string    `gorm:"size:64" json:"brand"`
	AuditType     string    `gorm:"size:16" json:"audit_type"`     // DV | OV | EV
	OfficialPrice string    `gorm:"size:32" json:"official_price"` // 官方参考价（元）
	SalePrice     string    `gorm:"size:32" json:"sale_price"`     // 售价 = 官方价 + 10（元）
	Currency      string    `gorm:"size:8;default:CNY" json:"currency"`
	SyncedAt      time.Time `json:"synced_at"`
}

func (PaidProductPrice) TableName() string { return "paid_product_prices" }

// salePriceOf 官方价 → 售价（官方价 + PriceMarkup）；无法解析时返回空串。
func salePriceOf(official string) string {
	f, err := strconv.ParseFloat(strings.TrimSpace(official), 64)
	if err != nil || f < 0 {
		return ""
	}
	return trimAmount(f + PriceMarkup)
}

// trimAmount 金额格式化：两位小数并去除无意义的尾零（30.00 → 30，12.50 → 12.5）。
func trimAmount(f float64) string {
	s := strconv.FormatFloat(f, 'f', 2, 64)
	s = strings.TrimRight(s, "0")
	return strings.TrimRight(s, ".")
}

// extractProductList 从上游产品列表响应中提取产品数组（兼容多种包装结构）。
func extractProductList(data any) []any {
	switch t := data.(type) {
	case []any:
		return t
	case map[string]any:
		for _, k := range []string{"list", "items", "data", "products", "rows"} {
			if v, ok := t[k].([]any); ok {
				return v
			}
		}
	}
	return nil
}

// productIDOf 提取产品 ID（无有效 ID 返回 0，跳过该条）。
func productIDOf(dm map[string]any) int {
	if id, err := strconv.Atoi(strings.TrimSpace(asString(dm, "id", "product_id"))); err == nil {
		return id
	}
	return 0
}

// syncOfficialPrices 分页拉取上游全量产品并刷新价格表（官方参考价 + 加价后售价）。
// 返回本次同步的产品数；上游无价格字段的产品落库为空价（仅同步元数据）。
func (m *Module) syncOfficialPrices(cl *xinssl.Client) (int, error) {
	total := 0
	now := time.Now()
	for page := 1; page <= 20; page++ {
		data, err := cl.ListProducts(map[string]string{"page": strconv.Itoa(page), "page_size": "50"})
		if err != nil {
			return total, err
		}
		list := extractProductList(data)
		if len(list) == 0 {
			break
		}
		for _, raw := range list {
			dm, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			id := productIDOf(dm)
			if id <= 0 {
				continue
			}
			row := PaidProductPrice{ProductID: id, Currency: "CNY"}
			if err := m.db.Where("product_id = ?", id).First(&row).Error; err != nil {
				row = PaidProductPrice{ProductID: id, Currency: "CNY"}
			}
			row.OfficialPrice = asString(dm, priceKeys...)
			row.SalePrice = salePriceOf(row.OfficialPrice)
			if v := asString(dm, "name", "title", "product_name"); v != "" {
				row.ProductName = v
			}
			if v := asString(dm, "brand", "brand_name"); v != "" {
				row.Brand = v
			}
			if v := asString(dm, "audit_type", "type", "dv_type"); v != "" {
				row.AuditType = strings.ToUpper(v)
			}
			row.SyncedAt = now
			if err := m.db.Save(&row).Error; err != nil {
				return total, err
			}
			total++
		}
		if len(list) < 50 {
			break
		}
	}
	_ = core.SetSetting(m.db, KPricingSyncedAt, now.Format(time.RFC3339))
	return total, nil
}

// pricing GET /paidcert/pricing：价格表（官方参考价与售价对比展示用）。
func (m *Module) pricing(c *gin.Context) {
	var rows []PaidProductPrice
	m.db.Order("product_id ASC").Limit(1000).Find(&rows)
	core.OK(c, gin.H{
		"list":      rows,
		"markup":    PriceMarkup,
		"currency":  "CNY",
		"synced_at": core.GetSetting(m.db, KPricingSyncedAt),
	})
}

// pricingSync POST /paidcert/pricing/sync（admin）：手动同步官方价格。
func (m *Module) pricingSync(c *gin.Context) {
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	n, err := m.syncOfficialPrices(cl)
	if err != nil {
		core.Err(c, 500, "同步官方价格失败: "+apiErrMsg(err))
		return
	}
	slog.Info("官方价格已手动同步", "products", n, "by", c.GetString("user"), "ip", c.ClientIP())
	core.OK(c, gin.H{"synced": n, "synced_at": core.GetSetting(m.db, KPricingSyncedAt)})
}