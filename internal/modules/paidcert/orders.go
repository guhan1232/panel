// orders.go 订单全流程：下单（邀请码资格拦截 + 售价记录）、同步、验证挑战、
// 验证方式切换、取消、DNS 一键写入、签发导入托管证书库、下载。
package paidcert

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"

	dnsm "cnb.cool/hanyuxin/panel/internal/modules/dns"
	"cnb.cool/hanyuxin/panel/internal/xinssl"
)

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

// createOrder POST /paidcert/orders：下单。
// 购买资格前置拦截：必须先成功兑换有效邀请码（invite.go）；uid==0 为 API Token / MCP
// 等效 admin 的自动化调用，豁免资格校验。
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
	uid := c.GetUint("uid")
	if !m.purchaseEligible(uid) {
		if m.hasAnyRedemption(uid) {
			core.Err(c, 4030, "签发资格已过期：每个兑换码验证后 7 天内有效，请验证新的兑换码后再下单")
		} else {
			core.Err(c, 4030, "尚未验证兑换码：请先在「付费证书」面板验证有效兑换码（一码一次，激活 7 天签发资格）")
		}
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
	amount := asString(dm, "amount", "price", "total")
	row := PaidOrder{
		OrderID: orderID, ProductID: req.ProductID, ProductName: req.ProductName,
		Brand: req.Brand, AuditType: req.AuditType, Domains: string(domJSON),
		Months: req.Months, Validate: req.Validate, Status: status,
		Amount: amount, SaleAmount: amount, InviteCode: m.lastRedeemedCode(uid),
	}
	if err := m.db.Create(&row).Error; err != nil {
		// CLOUD-02：本地写入失败不能无条件按已存在处理——补查命中才算已存在；
		// 查不到说明上游已受理但本地未落库（结果未知），如实报错并给出对账指引，
		// 不伪装成功（用户凭成功响应重试会重复计费或留下孤儿订单）。
		var existing PaidOrder
		if qerr := m.db.Where("order_id = ?", orderID).First(&existing).Error; qerr != nil {
			core.Err(c, 500, fmt.Sprintf("上游订单 %s 已受理，但本地记录写入失败：%v。请勿重复下单；"+
				"请稍后在订单页执行「同步」对账补录，或联系管理员核对。", orderID, err))
			return
		}
		row = existing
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
		// 成交口径：签发按官方价（不加价）；sale_amount 仅作展示价溯源历史字段保留
		updates["sale_amount"] = a
		row.SaleAmount = a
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
