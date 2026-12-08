// sync.go 后台任务：未完成订单状态自动同步 + 官方价格定时同步。
package paidcert

import (
	"encoding/json"
	"log/slog"
	"time"

)

// loopOrderSync 订单自动同步：延迟 2 分钟后每 10 分钟刷新未终态订单，
// 已签发且未导入的自动导入托管证书库。
func (m *Module) loopOrderSync() {
	time.Sleep(2 * time.Minute)
	for {
		m.autoSync()
		time.Sleep(10 * time.Minute)
	}
}

// loopPriceSync 官方价格定时同步：启动 3 分钟后首次，此后每 12 小时一次。
// 未配置上游密钥时静默跳过（client() 报错）。
func (m *Module) loopPriceSync() {
	time.Sleep(3 * time.Minute)
	for {
		if cl, err := m.client(); err == nil {
			if n, err := m.syncOfficialPrices(cl); err != nil {
				slog.Warn("官方价格自动同步失败", "err", err)
			} else {
				slog.Info("官方价格已自动同步", "products", n)
			}
		}
		time.Sleep(12 * time.Hour)
	}
}

// syncCancelledStatuses / syncIssuedStatuses 与 isFinal/isIssued 保持一致
//（SQL 层按 LOWER(status) 比对，小写列表）。
var (
	syncCancelledStatuses = []string{"cancel", "cancelled", "canceled", "refund", "refunded", "failed", "rejected", "expired"}
	syncIssuedStatuses    = []string{"issued", "complete", "completed", "active", "success"}
)

func (m *Module) autoSync() {
	// CLOUD-03：资格条件在 SQL 层拆分且公平——① 非终态订单需要状态同步；
	// ② 已签发且未导入的需要导入（导入失败每轮可重试，不能被终态判断跳过）。
	// 终态且无需导入的订单不占窗口（原实现「最新 50 条」会被终态占满饿死旧
	// 待处理订单）；按 id ASC 公平轮转，最老待处理优先。
	var rows []PaidOrder
	if err := m.db.Where("cert_dir = '' AND (LOWER(status) NOT IN ? OR LOWER(status) IN ?)",
		syncCancelledStatuses, syncIssuedStatuses).Order("id ASC").Limit(50).Find(&rows).Error; err != nil {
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
		needSync := !isFinal(row.Status)
		needImport := isIssued(row.Status) && row.CertDir == ""
		if !needSync && !needImport {
			continue
		}
		if needSync {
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
			if a := asString(dm, "amount", "price", "total"); a != "" && row.Amount == "" {
				updates["amount"] = a
				updates["sale_amount"] = a // 成交口径：签发按官方价（不加价）
				row.Amount = a
			}
			if ch, err := cl.GetChallenge(row.OrderID); err == nil {
				if raw, err := json.Marshal(ch); err == nil {
					updates["challenge"] = string(raw)
				}
			}
			if len(updates) > 0 {
				m.db.Model(row).Updates(updates)
			}
		}
		// 已签发未导入：每轮重试导入（同步到 issued 后同样立即尝试导入）
		if isIssued(row.Status) && row.CertDir == "" {
			if dir, err := m.doImport(cl, row); err == nil {
				slog.Info("付费证书已签发并自动导入托管证书库", "order", row.OrderID, "dir", dir)
			} else {
				slog.Warn("付费证书自动导入失败", "order", row.OrderID, "err", err)
			}
		}
	}
}
