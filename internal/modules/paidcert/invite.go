// invite.go 兑换码（邀请码）资格机制：
// 用户必须先验证一个有效兑换码，才能签发付费 SSL 证书。
//   - 码来源：配套签发工具（ssldhmqf）离线生成的 48 位自证码（编解码与验签见 invitecode.go），
//     面板只负责解析验真，不再维护码库、不依赖工具在线
//   - 一次性：同一兑换码全局仅可兑换一次（防重放落库判定，事务内复查防并发双花）
//   - 签发窗口：兑换成功起码内 valid_days 天内（默认 7 天，0 = 永久）可完成证书签发验证；
//     到期资格失效，需兑换新码
//   - 兑换记录：InviteRedemption 以 (code, user_id) 唯一；资格按「未过期兑换记录」判定
//   - 购买拦截：createOrder 前置调用 purchaseEligible，无有效资格直接拒绝（错误码 4030）
package paidcert

import (
	"errors"

	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// InviteRedemption 兑换记录：(code, user_id) 唯一 —— 同一用户对同一码只能兑换一次。
// 一次性由「码全局只允许一条兑换记录」保障（见 inviteRedeem 防重放复查）；
// 资格判定按「未过期兑换记录」：ExpiresAt = 兑换时间 + 码内签发窗口天数；nil = 永久（兼容旧记录）。
type InviteRedemption struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	Code      string     `gorm:"size:64;uniqueIndex:idx_invite_code_user" json:"code"`
	UserID    uint       `gorm:"uniqueIndex:idx_invite_code_user" json:"user_id"`
	Username  string     `gorm:"size:64" json:"username"`
	ExpiresAt *time.Time `json:"expires_at"` // 签发资格到期时间（nil = 永久）
	CreatedAt time.Time  `json:"created_at"`
}

func (InviteRedemption) TableName() string { return "paid_invite_redemptions" }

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
// 幂等：资格仍有效（未过期）时重复兑换直接返回既有资格，不消耗码；
// 资格已过期后可兑换新码开启新窗口。码为离线自证码：本地验签后落库防重放。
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
	key, err := m.loadInviteKey()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	days, err := decodeCode(key, code)
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	var expires *time.Time
	if days > 0 {
		t := time.Now().Add(time.Duration(days) * 24 * time.Hour)
		expires = &t
	}
	// 事务：码全局一次性复查（防并发双花）→ 写兑换记录
	err = m.db.Transaction(func(tx *gorm.DB) error {
		var n int64
		if err := tx.Model(&InviteRedemption{}).Where("code = ?", code).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return errors.New("兑换码已被使用")
		}
		return tx.Create(&InviteRedemption{Code: code, UserID: uid, Username: username, ExpiresAt: expires}).Error
	})
	if err != nil {
		core.Err(c, 400, "兑换失败: "+err.Error())
		return
	}
	slog.Info("兑换码验证成功", "user", username, "uid", uid, "code", code, "valid_days", days, "ip", c.ClientIP())
	out := gin.H{"eligible": true, "code": code, "code_formatted": formatInviteCode(code), "expires_at": expires}
	if days > 0 {
		out["valid_days"] = days
		out["expires_in_days"] = days
	}
	core.OK(c, out)
}
