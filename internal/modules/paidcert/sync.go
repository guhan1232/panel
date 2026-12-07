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
		if isIssued(row.Status) && row.CertDir == "" {
			if dir, err := m.doImport(cl, row); err == nil {
				slog.Info("付费证书已签发并自动导入托管证书库", "order", row.OrderID, "dir", dir)
			} else {
				slog.Warn("付费证书自动导入失败", "order", row.OrderID, "err", err)
			}
		}
	}
}
