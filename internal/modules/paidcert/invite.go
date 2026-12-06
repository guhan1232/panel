// invite.go 兑换码（邀请码）机制：
// 用户必须先验证一个有效兑换码，才能签发付费 SSL 证书。
//   - 一次性：兑换码默认 max_uses=1，一个码只能被使用一次（且同一用户对同一码仅可兑换一次）
//   - 签发窗口：兑换成功起 valid_days 天内（默认 7 天）可完成证书签发验证；到期资格失效，需兑换新码
//   - 兑换校验：存在性 / 未禁用 / 未过期 / 兑换次数未达上限
//   - 兑换记录：InviteRedemption 以 (code, user_id) 唯一；资格按「未过期兑换记录」判定
//   - 购买拦截：createOrder 前置调用 purchaseEligible，无有效资格直接拒绝（错误码 4030）
//   - 管理接口（admin）：批量生成、列表（含兑换明细）、删除
package paidcert

import (
	"crypto/rand"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// inviteCodeAlphabet 邀请码字符集（剔除 0/O/1/I 易混淆字符）。
const inviteCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// inviteCodeLen 邀请码长度（不含显示分组连字符）。
const inviteCodeLen = 16

// DefaultInviteValidDays 兑换码默认签发窗口（天）：兑换成功起 7 天内可完成一次证书签发验证。
const DefaultInviteValidDays = 7

// InviteCode 兑换码（邀请码）。
type InviteCode struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	Code      string     `gorm:"size:64;uniqueIndex" json:"code"` // 无连字符存储（如 X7K2M9PQ…）
	Note      string     `gorm:"size:128" json:"note"`            // 备注（批次 / 用途）
	MaxUses   int        `json:"max_uses"`                        // 可兑换人数上限（0 = 不限；配套工具默认 1 = 一次性）
	UsedCount int        `json:"used_count"`
	Disabled  bool       `json:"disabled"`
	ValidDays int        `json:"valid_days"` // 兑换后签发资格有效天数（0 = 永久；配套工具默认 7）
	ExpiresAt *time.Time `json:"expires_at"` // 码本身过期时间（nil = 永不过期）
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

func (InviteCode) TableName() string { return "paid_invite_codes" }

// InviteRedemption 兑换记录：(code, user_id) 唯一 —— 同一用户对同一码只能兑换一次（一次性保障）。
// 资格判定按「未过期兑换记录」：ExpiresAt = 兑换时间 + 码的 ValidDays 天；nil = 永久（兼容旧记录）。
type InviteRedemption struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	Code      string     `gorm:"size:64;uniqueIndex:idx_invite_code_user" json:"code"`
	UserID    uint       `gorm:"uniqueIndex:idx_invite_code_user" json:"user_id"`
	Username  string     `gorm:"size:64" json:"username"`
	ExpiresAt *time.Time `json:"expires_at"` // 签发资格到期时间（nil = 永久）
	CreatedAt time.Time  `json:"created_at"`
}

func (InviteRedemption) TableName() string { return "paid_invite_redemptions" }

// randomInviteCode 生成随机邀请码（crypto/rand）。
func randomInviteCode() string {
	b := make([]byte, inviteCodeLen)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = inviteCodeAlphabet[int(b[i])%len(inviteCodeAlphabet)]
	}
	return string(b)
}

// formatInviteCode 显示分组（XXXX-XXXX-XXXX-XXXX）。
func formatInviteCode(code string) string {
	if len(code) != inviteCodeLen {
		return code
	}
	parts := make([]string, 0, 4)
	for i := 0; i < len(code); i += 4 {
		parts = append(parts, code[i:i+4])
	}
	return strings.Join(parts, "-")
}

// normalizeInviteCode 归一化用户输入：去空白与分组连字符、统一大写。
func normalizeInviteCode(s string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "", "　", "").Replace(strings.TrimSpace(s)))
}

// usable 兑换码当前是否可验证（nil = 可验证）。
func (ic *InviteCode) usable() error {
	switch {
	case ic.ID == 0:
		return fmt.Errorf("兑换码不存在，请核对后重试")
	case ic.Disabled:
		return fmt.Errorf("兑换码已被禁用")
	case ic.ExpiresAt != nil && time.Now().After(*ic.ExpiresAt):
		return fmt.Errorf("兑换码已过期")
	case ic.MaxUses > 0 && ic.UsedCount >= ic.MaxUses:
		return fmt.Errorf("兑换码使用名额已用完")
	}
	return nil
}

// activeRedemptionCond 未过期兑换记录的查询条件（资格判定共用）。
func activeRedemptionCond() string {
	return "expires_at IS NULL OR expires_at > ?"
}

// purchaseEligible 用户是否持有有效签发资格（存在未过期的兑换记录）。
// uid==0 为 API Token / MCP（等效 admin 的自动化调用，无用户维度），豁免。
func (m *Module) purchaseEligible(uid uint) bool {
	if uid == 0 {
		return true
	}
	var n int64
	m.db.Model(&InviteRedemption{}).Where(activeRedemptionCond(), time.Now()).Where("user_id = ?", uid).Count(&n)
	return n > 0
}

// activeRedemption 用户最近一条未过期的兑换记录（无有效资格时返回 false）。
func (m *Module) activeRedemption(uid uint) (InviteRedemption, bool) {
	var rec InviteRedemption
	if err := m.db.Where(activeRedemptionCond(), time.Now()).Where("user_id = ?", uid).Order("id DESC").First(&rec).Error; err != nil {
		return rec, false
	}
	return rec, true
}

// hasAnyRedemption 用户是否兑换过任意码（含已过期，用于区分「从未兑换」与「资格已过期」文案）。
func (m *Module) hasAnyRedemption(uid uint) bool {
	var n int64
	m.db.Model(&InviteRedemption{}).Where("user_id = ?", uid).Count(&n)
	return n > 0
}

// lastRedeemedCode 用户最近一次成功兑换的兑换码（订单溯源用；未兑换返回空）。
func (m *Module) lastRedeemedCode(uid uint) string {
	if uid == 0 {
		return ""
	}
	var rec InviteRedemption
	if err := m.db.Where("user_id = ?", uid).Order("id DESC").First(&rec).Error; err != nil {
		return ""
	}
	return rec.Code
}

// ---- 登录态接口 ----

// inviteStatus GET /paidcert/invite/status：当前用户的兑换状态（资格 + 兑换码 + 窗口剩余时间）。
func (m *Module) inviteStatus(c *gin.Context) {
	uid := c.GetUint("uid")
	out := gin.H{"eligible": m.purchaseEligible(uid)}
	if rec, ok := m.activeRedemption(uid); ok {
		out["code"] = rec.Code
		out["code_formatted"] = formatInviteCode(rec.Code)
		out["redeemed_at"] = rec.CreatedAt
		out["expires_at"] = rec.ExpiresAt
		if rec.ExpiresAt != nil {
			days := int(time.Until(*rec.ExpiresAt).Hours()/24) + 1 // 剩余天数向上取整
			if days < 1 {
				days = 1
			}
			out["expires_in_days"] = days
		}
	} else if m.hasAnyRedemption(uid) {
		// 有历史兑换但均已过期：提示需兑换新码
		out["expired"] = true
	}
	core.OK(c, out)
}

type redeemReq struct {
	Code string `json:"code" binding:"required"`
}

// inviteRedeem POST /paidcert/invite/redeem：验证兑换码（成功即激活签发窗口）。
// 幂等：资格仍有效（未过期）时重复兑换直接返回既有资格，不消耗名额；
// 资格已过期后可兑换新码开启新窗口；同一码同一用户仅可兑换一次（唯一索引兜底）。
func (m *Module) inviteRedeem(c *gin.Context) {
	uid := c.GetUint("uid")
	if uid == 0 {
		core.Err(c, 400, "API Token / MCP 调用无需验证兑换码（默认已具备资格）")
		return
	}
	username := c.GetString("user")
	var req redeemReq
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	code := normalizeInviteCode(req.Code)
	if code == "" {
		core.Err(c, 400, "请填写兑换码")
		return
	}
	// 幂等：仍持有有效资格则直接返回
	if exist, ok := m.activeRedemption(uid); ok {
		out := gin.H{"eligible": true, "code": exist.Code, "code_formatted": formatInviteCode(exist.Code), "redeemed_at": exist.CreatedAt, "expires_at": exist.ExpiresAt, "already": true}
		if exist.ExpiresAt != nil {
			days := int(time.Until(*exist.ExpiresAt).Hours()/24) + 1
			if days < 1 {
				days = 1
			}
			out["expires_in_days"] = days
		}
		core.OK(c, out)
		return
	}
	var ic InviteCode
	if err := m.db.Where("code = ?", code).First(&ic).Error; err != nil {
		core.Err(c, 404, "兑换码不存在，请核对后重试")
		return
	}
	if err := ic.usable(); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	// 事务：行级重读复查（防并发超发）→ 写兑换记录（含签发窗口）→ 累计使用次数
	var expires *time.Time
	if ic.ValidDays > 0 {
		t := time.Now().Add(time.Duration(ic.ValidDays) * 24 * time.Hour)
		expires = &t
	}
	err := m.db.Transaction(func(tx *gorm.DB) error {
		var cur InviteCode
		if err := tx.Where("code = ?", code).First(&cur).Error; err != nil {
			return fmt.Errorf("兑换码不存在")
		}
		if err := cur.usable(); err != nil {
			return err
		}
		if err := tx.Create(&InviteRedemption{Code: code, UserID: uid, Username: username, ExpiresAt: expires}).Error; err != nil {
			return err
		}
		return tx.Model(&cur).UpdateColumn("used_count", gorm.Expr("used_count + 1")).Error
	})
	if err != nil {
		core.Err(c, 400, "兑换失败: "+err.Error())
		return
	}
	slog.Info("兑换码验证成功", "user", username, "uid", uid, "code", code, "valid_days", ic.ValidDays, "ip", c.ClientIP())
	out := gin.H{"eligible": true, "code": code, "code_formatted": formatInviteCode(code), "valid_days": ic.ValidDays, "expires_at": expires}
	if ic.ValidDays > 0 {
		out["expires_in_days"] = ic.ValidDays
	}
	core.OK(c, out)
}

// ---- 管理接口（admin）----

// invitesList GET /paidcert/invites：兑换码列表 + 兑换明细。
func (m *Module) invitesList(c *gin.Context) {
	var rows []InviteCode
	m.db.Order("id DESC").Limit(500).Find(&rows)
	var redemptions []InviteRedemption
	m.db.Order("id DESC").Limit(1000).Find(&redemptions)
	core.OK(c, gin.H{"list": rows, "redemptions": redemptions})
}

type createInvitesReq struct {
	Count     int        `json:"count"`      // 生成数量（1-50）
	MaxUses   int        `json:"max_uses"`   // 每码可兑换人数上限（0 = 不限；配套工具传 1 = 一次性）
	ValidDays int        `json:"valid_days"` // 兑换后签发资格有效天数（0 = 永久；配套工具默认 7）
	ExpiresAt *time.Time `json:"expires_at"` // 码本身过期时间（可空 = 永不过期）
	Note      string     `json:"note"`
}

// invitesCreate POST /paidcert/invites：批量生成兑换码。
func (m *Module) invitesCreate(c *gin.Context) {
	var req createInvitesReq
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if req.Count <= 0 {
		req.Count = 1
	}
	if req.Count > 50 {
		req.Count = 50
	}
	if req.MaxUses < 0 {
		req.MaxUses = 0
	}
	if req.ValidDays < 0 {
		req.ValidDays = DefaultInviteValidDays
	}
	if req.ExpiresAt != nil && req.ExpiresAt.Before(time.Now()) {
		core.Err(c, 400, "过期时间必须晚于当前时间")
		return
	}
	rows := make([]InviteCode, 0, req.Count)
	seen := map[string]bool{}
	for len(rows) < req.Count {
		code := randomInviteCode()
		if seen[code] {
			continue
		}
		// 与库中已有码去重
		var n int64
		m.db.Model(&InviteCode{}).Where("code = ?", code).Count(&n)
		if n > 0 {
			continue
		}
		seen[code] = true
		rows = append(rows, InviteCode{Code: code, Note: req.Note, MaxUses: req.MaxUses, ValidDays: req.ValidDays, ExpiresAt: req.ExpiresAt})
	}
	if err := m.db.Create(&rows).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	slog.Info("兑换码已生成", "count", len(rows), "max_uses", req.MaxUses, "valid_days", req.ValidDays, "by", c.GetString("user"), "ip", c.ClientIP())
	core.OK(c, rows)
}

// invitesRemove DELETE /paidcert/invites/:id：删除兑换码（兑换记录保留，不影响历史窗口判定）。
func (m *Module) invitesRemove(c *gin.Context) {
	id, _ := atoi64(c.Param("id"))
	if id <= 0 {
		core.Err(c, 400, "无效的兑换码 ID")
		return
	}
	res := m.db.Delete(&InviteCode{}, id)
	if res.Error != nil {
		core.Err(c, 500, res.Error.Error())
		return
	}
	if res.RowsAffected == 0 {
		core.Err(c, 404, "兑换码不存在")
		return
	}
	core.OK(c, nil)
}