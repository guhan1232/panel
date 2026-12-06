// invite.go 邀请码（兑换码）机制：
// 用户必须先成功兑换一个有效邀请码，才获得购买付费 SSL 服务的资格。
//   - 兑换校验：存在性 / 未禁用 / 未过期 / 兑换次数未达上限
//   - 兑换记录：InviteRedemption 以 (code, user_id) 唯一；用户兑换过任意码即获得资格
//   - 购买拦截：createOrder 前置调用 purchaseEligible，未兑换直接拒绝（错误码 4030）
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

// InviteCode 邀请码。
type InviteCode struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	Code      string     `gorm:"size:64;uniqueIndex" json:"code"` // 无连字符存储（如 X7K2M9PQ…）
	Note      string     `gorm:"size:128" json:"note"`            // 备注（批次 / 用途）
	MaxUses   int        `json:"max_uses"`                        // 可兑换人数上限（0 = 不限）
	UsedCount int        `json:"used_count"`
	Disabled  bool       `json:"disabled"`
	ExpiresAt *time.Time `json:"expires_at"` // 过期时间（nil = 永不过期）
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

func (InviteCode) TableName() string { return "paid_invite_codes" }

// InviteRedemption 兑换记录：(code, user_id) 唯一 —— 同一用户对同一码只记一次；
// 资格判定按 user_id 存在任意兑换记录即可（一人一码一次，一人可被多个码邀请但资格唯一）。
type InviteRedemption struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Code      string    `gorm:"size:64;uniqueIndex:idx_invite_code_user" json:"code"`
	UserID    uint      `gorm:"uniqueIndex:idx_invite_code_user" json:"user_id"`
	Username  string    `gorm:"size:64" json:"username"`
	CreatedAt time.Time `json:"created_at"`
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

// usable 邀请码当前是否可兑换（nil = 可兑换）。
func (ic *InviteCode) usable() error {
	switch {
	case ic.ID == 0:
		return fmt.Errorf("邀请码不存在，请核对后重试")
	case ic.Disabled:
		return fmt.Errorf("邀请码已被禁用")
	case ic.ExpiresAt != nil && time.Now().After(*ic.ExpiresAt):
		return fmt.Errorf("邀请码已过期")
	case ic.MaxUses > 0 && ic.UsedCount >= ic.MaxUses:
		return fmt.Errorf("邀请码兑换名额已用完")
	}
	return nil
}

// purchaseEligible 用户是否已获得购买资格（兑换过任意邀请码）。
// uid==0 为 API Token / MCP（等效 admin 的自动化调用，无用户维度），豁免。
func (m *Module) purchaseEligible(uid uint) bool {
	if uid == 0 {
		return true
	}
	var n int64
	m.db.Model(&InviteRedemption{}).Where("user_id = ?", uid).Count(&n)
	return n > 0
}

// lastRedeemedCode 用户最近一次成功兑换的邀请码（订单溯源用；未兑换返回空）。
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

// inviteStatus GET /paidcert/invite/status：当前用户的兑换状态（资格 + 兑换码 + 时间）。
func (m *Module) inviteStatus(c *gin.Context) {
	uid := c.GetUint("uid")
	out := gin.H{"eligible": m.purchaseEligible(uid)}
	var rec InviteRedemption
	if err := m.db.Where("user_id = ?", uid).Order("id DESC").First(&rec).Error; err == nil {
		out["code"] = rec.Code
		out["code_formatted"] = formatInviteCode(rec.Code)
		out["redeemed_at"] = rec.CreatedAt
	}
	core.OK(c, out)
}

type redeemReq struct {
	Code string `json:"code" binding:"required"`
}

// inviteRedeem POST /paidcert/invite/redeem：兑换邀请码（成功即获得购买资格）。
// 幂等：已兑换过任意有效码的用户重复兑换直接返回既有资格，不消耗名额。
func (m *Module) inviteRedeem(c *gin.Context) {
	uid := c.GetUint("uid")
	if uid == 0 {
		core.Err(c, 400, "API Token / MCP 调用无需兑换邀请码（默认已具备资格）")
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
		core.Err(c, 400, "请填写邀请码")
		return
	}
	// 幂等：已兑换过任意码则直接返回既有资格
	var exist InviteRedemption
	if err := m.db.Where("user_id = ?", uid).Order("id DESC").First(&exist).Error; err == nil {
		core.OK(c, gin.H{"eligible": true, "code": exist.Code, "code_formatted": formatInviteCode(exist.Code), "redeemed_at": exist.CreatedAt, "already": true})
		return
	}
	var ic InviteCode
	if err := m.db.Where("code = ?", code).First(&ic).Error; err != nil {
		core.Err(c, 404, "邀请码不存在，请核对后重试")
		return
	}
	if err := ic.usable(); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	// 事务：行级重读复查（防并发超发）→ 写兑换记录 → 累计使用次数
	err := m.db.Transaction(func(tx *gorm.DB) error {
		var cur InviteCode
		if err := tx.Where("code = ?", code).First(&cur).Error; err != nil {
			return fmt.Errorf("邀请码不存在")
		}
		if err := cur.usable(); err != nil {
			return err
		}
		if err := tx.Create(&InviteRedemption{Code: code, UserID: uid, Username: username}).Error; err != nil {
			return err
		}
		return tx.Model(&cur).UpdateColumn("used_count", gorm.Expr("used_count + 1")).Error
	})
	if err != nil {
		core.Err(c, 400, "兑换失败: "+err.Error())
		return
	}
	slog.Info("邀请码兑换成功", "user", username, "uid", uid, "code", code, "ip", c.ClientIP())
	core.OK(c, gin.H{"eligible": true, "code": code, "code_formatted": formatInviteCode(code)})
}

// ---- 管理接口（admin）----

// invitesList GET /paidcert/invites：邀请码列表 + 兑换明细。
func (m *Module) invitesList(c *gin.Context) {
	var rows []InviteCode
	m.db.Order("id DESC").Limit(500).Find(&rows)
	var redemptions []InviteRedemption
	m.db.Order("id DESC").Limit(1000).Find(&redemptions)
	core.OK(c, gin.H{"list": rows, "redemptions": redemptions})
}

type createInvitesReq struct {
	Count     int        `json:"count"`      // 生成数量（1-50）
	MaxUses   int        `json:"max_uses"`   // 每码可兑换人数上限（0 = 不限）
	ExpiresAt *time.Time `json:"expires_at"` // 过期时间（可空 = 永不过期）
	Note      string     `json:"note"`
}

// invitesCreate POST /paidcert/invites：批量生成邀请码。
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
		rows = append(rows, InviteCode{Code: code, Note: req.Note, MaxUses: req.MaxUses, ExpiresAt: req.ExpiresAt})
	}
	if err := m.db.Create(&rows).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	slog.Info("邀请码已生成", "count", len(rows), "by", c.GetString("user"), "ip", c.ClientIP())
	core.OK(c, rows)
}

// invitesRemove DELETE /paidcert/invites/:id：删除邀请码（兑换记录保留，不影响已获资格）。
func (m *Module) invitesRemove(c *gin.Context) {
	id, _ := atoi64(c.Param("id"))
	if id <= 0 {
		core.Err(c, 400, "无效的邀请码 ID")
		return
	}
	res := m.db.Delete(&InviteCode{}, id)
	if res.Error != nil {
		core.Err(c, 500, res.Error.Error())
		return
	}
	if res.RowsAffected == 0 {
		core.Err(c, 404, "邀请码不存在")
		return
	}
	core.OK(c, nil)
}