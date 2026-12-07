// invitecode.go 48 位离线兑换码：
// 码由配套签发工具（ssldhmqf）本地生成，面板只负责解析验真——工具与面板互不连接、
// 面板端不再维护码库。码内自证（HMAC-SHA256 截断签名）：
//
//	30 字节 = 版本(1) + 签发窗口天数(1) + 随机 ID(12) + 签名(16)
//	经 Base32（RFC 4648 无填充）编码为 48 字符，展示分组 XXXX-…（12 组）
//
// 一次性与签发窗口由面板在兑换时落库防重放并计算到期实现；HMAC 密钥由工具生成，
// admin 一次性录入面板（AES 加密落库），换钥即作废全部旧码。
package paidcert

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// KInviteKey Setting 键：离线兑换码 HMAC 密钥（64 位 hex = 32 字节，AES 加密落库）。
const KInviteKey = "paidcert_invite_key"

// inviteCodeLen 离线兑换码字符长度（不含分组连字符）。
const inviteCodeLen = 48

// b32 标准 Base32 编解码（字母表 A-Z2-7：无 0/1/8/9，天然避开易混淆字符），无填充。
var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// 码内字段布局（字节偏移与长度）。
const (
	invVerOff     = 0  // 版本
	invDaysOff    = 1  // 签发窗口天数（0 = 永久）
	invRandOff    = 2  // 随机 ID 起（12 字节）
	invSigOff     = 14 // HMAC 签名起（16 字节）
	invPayloadLen = 14 // 参与签名的长度
	invTotalLen   = 30 // 码总字节数（= 48 Base32 字符）
	invCodeVer    = 0x01
)

// formatInviteCode 展示分组：48 字符码分 12 组 XXXX-…；16 字符历史码按旧 4 组展示。
func formatInviteCode(code string) string {
	groups := 0
	switch len(code) {
	case inviteCodeLen:
		groups = 12
	case 16:
		groups = 4
	default:
		return code
	}
	parts := make([]string, 0, groups)
	for i := 0; i < len(code); i += 4 {
		parts = append(parts, code[i:i+4])
	}
	return strings.Join(parts, "-")
}

// normalizeInviteCode 归一化用户输入：去空白与分组连字符、统一大写。
func normalizeInviteCode(s string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "", "　", "").Replace(strings.TrimSpace(s)))
}

// generateCode 用密钥签发一个离线兑换码（validDays：0 = 永久，1-255）。
func generateCode(key []byte, validDays int) (string, error) {
	if len(key) != 32 {
		return "", errors.New("兑换码密钥必须为 32 字节")
	}
	if validDays < 0 || validDays > 255 {
		return "", errors.New("签发窗口天数须在 0-255 之间（0 = 永久）")
	}
	payload := make([]byte, invTotalLen)
	payload[invVerOff] = invCodeVer
	payload[invDaysOff] = byte(validDays)
	if _, err := rand.Read(payload[invRandOff:invSigOff]); err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(payload[:invPayloadLen])
	copy(payload[invSigOff:], mac.Sum(nil)[:16])
	return b32.EncodeToString(payload), nil
}

// decodeCode 验证并解析兑换码：返回签发窗口天数；长度 / 字符 / 版本 / 签名任一不符即拒绝。
func decodeCode(key []byte, code string) (int, error) {
	if len(key) != 32 {
		return 0, errors.New("兑换码密钥未正确配置")
	}
	if len(code) != inviteCodeLen {
		return 0, errors.New("兑换码格式不正确（应为 48 位）")
	}
	payload, err := b32.DecodeString(code)
	if err != nil || len(payload) != invTotalLen {
		return 0, errors.New("兑换码字符无效")
	}
	if payload[invVerOff] != invCodeVer {
		return 0, errors.New("兑换码版本不受支持")
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(payload[:invPayloadLen])
	sum := mac.Sum(nil)
	if subtle.ConstantTimeCompare(payload[invSigOff:], sum[:16]) != 1 {
		return 0, errors.New("兑换码无效")
	}
	return int(payload[invDaysOff]), nil
}

// loadInviteKey 读取（解密）兑换码 HMAC 密钥；未配置 / 损坏时返回错误（兑换不可用）。
func (m *Module) loadInviteKey() ([]byte, error) {
	raw := core.GetSetting(m.db, KInviteKey)
	if raw == "" {
		return nil, errors.New("面板尚未配置兑换码密钥，请联系管理员在「兑换码密钥」中录入")
	}
	plain := decryptString(raw)
	if plain == "" {
		return nil, errors.New("兑换码密钥损坏，请重新录入")
	}
	key, err := hex.DecodeString(strings.TrimSpace(plain))
	if err != nil || len(key) != 32 {
		return nil, errors.New("兑换码密钥格式错误（应为 64 位 hex），请重新录入")
	}
	return key, nil
}

// inviteKeyGet GET /paidcert/invite-key（admin）：密钥配置状态（只回掩码，不回明文）。
func (m *Module) inviteKeyGet(c *gin.Context) {
	raw := core.GetSetting(m.db, KInviteKey)
	out := gin.H{"configured": raw != ""}
	if raw != "" {
		if plain := decryptString(raw); len(plain) >= 12 {
			out["key_masked"] = plain[:6] + "****" + plain[len(plain)-4:]
		}
	}
	core.OK(c, out)
}

// inviteKeySave POST /paidcert/invite-key（admin）：录入 / 更换密钥（64 位 hex，工具生成后复制）。
func (m *Module) inviteKeySave(c *gin.Context) {
	var req struct {
		Key string `json:"key"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	key := strings.ToLower(strings.TrimSpace(req.Key))
	if _, err := hex.DecodeString(key); err != nil || len(key) != 64 {
		core.Err(c, 400, "密钥需为 64 位 hex（32 字节），由配套签发工具生成并复制")
		return
	}
	if err := core.SetSetting(m.db, KInviteKey, encryptString(key)); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"ok": true})
}