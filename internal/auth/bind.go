// bind.go —— 面板与 APP 的一对一绑定模型（docs/APP.md）。
//   - 管理员在 Web 生成「绑定密钥」（64 hex，持久存储，可重新生成顶替）
//   - APP 扫绑定二维码（host+入口码+密钥）或手动输入密钥 → bind/login 免账号密码换取会话
//   - 一个面板同时只绑定一台设备：新设备 bind/login 自动顶替旧设备（吊销旧会话）
//   - 会话 30 天滑动续期（复用 client=app 续期逻辑），APP 打开即用无需账号密码
//   - Web 弹窗轮询 bind/status 感知绑定完成（自动回调，二维码不再刷新）
package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// 绑定信息（settings KV 持久化）。
type bindDevice struct {
	UID          uint      `json:"uid"`         // 生成密钥的管理员（APP 以其身份获得会话）
	DeviceName   string    `json:"device_name"` // APP 上报的设备名
	DeviceModel  string    `json:"device_model"`
	BoundAt      time.Time `json:"bound_at"`
	SessionToken string    `json:"session_token"` // 绑定会话令牌（新设备顶替时吊销）
}

// bindKeyRec 绑定密钥记录（B13）：只存哈希，带生成时间与最近使用时间，
// 有效期 90 天——过期后须重新生成（长期有效的管理员凭据风险过高）。
type bindKeyRec struct {
	KeyHash   string    `json:"key_hash,omitempty"` // SHA-256 hex
	Legacy    string    `json:"legacy_key,omitempty"` // 旧明文密钥（兼容读取，成功使用后升级为哈希）
	CreatedAt time.Time `json:"created_at"`
	LastUsed  time.Time `json:"last_used,omitempty"`
}

const (
	kBindKey    = "app_bind_key"    // 绑定密钥记录（JSON，空=未生成/未启用）
	kBindDevice = "app_bind_device" // 绑定设备 JSON

	bindKeyTTL = 90 * 24 * time.Hour // 绑定密钥有效期
)

// parseBindKey 解析 kBindKey 存储值（哈希结构 / 旧明文 hex 兼容）。
func parseBindKey(raw string) *bindKeyRec {
	if raw == "" {
		return nil
	}
	rec := &bindKeyRec{}
	if json.Unmarshal([]byte(raw), rec) == nil && (rec.KeyHash != "" || rec.Legacy != "") {
		return rec
	}
	// 旧格式：明文 64hex。CreatedAt 未知，从本版本起算宽限期
	return &bindKeyRec{Legacy: raw, CreatedAt: time.Now()}
}

// bindMatchKey 恒定时间校验输入密钥；返回是否匹配。
func (rec *bindKeyRec) bindMatchKey(input string) bool {
	if rec.KeyHash != "" {
		sum := sha256.Sum256([]byte(input))
		return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(rec.KeyHash)) == 1
	}
	if rec.Legacy != "" {
		return subtle.ConstantTimeCompare([]byte(input), []byte(rec.Legacy)) == 1
	}
	return false
}

// bindRate 绑定登录限频（IP 级滑动窗口，防密钥爆破；与扫码限频器同实现）。
var bindRate = newQRStore()

// bindMu 绑定实体串行化（SEC-05）：生成/解绑/登录互斥，防止并发交错留下
// 与设备记录不匹配的有效会话。settings/sessions 同库单实例，进程内互斥足够。
var bindMu sync.Mutex

// bindGenerate POST /auth/bind/generate（仅 admin）：生成/重新生成绑定密钥。
// 重新生成 = 旧密钥作废 + 旧绑定设备解绑（吊销其会话）。密钥仅生成时展示一次，
// 服务端只存 SHA-256（B13）。
func (s *Service) bindGenerate(c *gin.Context) {
	if c.GetString("role") != "admin" {
		core.Err(c, 403, "仅管理员可生成绑定密钥")
		return
	}
	bindMu.Lock() // SEC-05：与解绑/登录互斥，避免吊销旧会话与新登录交错
	defer bindMu.Unlock()
	uid := c.GetUint("uid")
	key := randomToken(32)
	if raw := core.GetSetting(s.db, kBindDevice); raw != "" {
		var dev bindDevice
		if json.Unmarshal([]byte(raw), &dev) == nil && dev.SessionToken != "" {
			s.db.Table("sessions").Where("token = ?", dev.SessionToken).Delete(nil)
		}
	}
	sum := sha256.Sum256([]byte(key))
	rec, _ := json.Marshal(bindKeyRec{KeyHash: hex.EncodeToString(sum[:]), CreatedAt: time.Now()})
	if err := core.SetSetting(s.db, kBindKey, string(rec)); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	// 记录生成者身份：APP 凭密钥绑定后以该账号身份获得会话（失败则密钥无归属，报错回滚说明）
	newDev, _ := json.Marshal(bindDevice{UID: uid, BoundAt: time.Now()})
	if err := core.SetSetting(s.db, kBindDevice, string(newDev)); err != nil {
		core.Err(c, 500, "绑定密钥已生成但设备归属写入失败，请重新生成: "+err.Error())
		return
	}
	slog.Info("绑定密钥已生成", "uid", uid, "ip", c.ClientIP())
	core.OK(c, gin.H{"key": key, "expires_at": time.Now().Add(bindKeyTTL).Format("2006-01-02 15:04")})
}

// bindStatus GET /auth/bind/status（登录态）：绑定状态（Web 弹窗轮询感知绑定完成）。
func (s *Service) bindStatus(c *gin.Context) {
	out := gin.H{"enabled": core.GetSetting(s.db, kBindKey) != "", "bound": false}
	if rec := parseBindKey(core.GetSetting(s.db, kBindKey)); rec != nil {
		expired := time.Since(rec.CreatedAt) > bindKeyTTL
		out["expired"] = expired
		if !rec.CreatedAt.IsZero() {
			out["created_at"] = rec.CreatedAt.Format("2006-01-02 15:04")
			out["expires_at"] = rec.CreatedAt.Add(bindKeyTTL).Format("2006-01-02 15:04")
		}
		if !rec.LastUsed.IsZero() {
			out["last_used"] = rec.LastUsed.Format("2006-01-02 15:04")
		}
	}
	if raw := core.GetSetting(s.db, kBindDevice); raw != "" {
		var dev bindDevice
		if json.Unmarshal([]byte(raw), &dev) == nil {
			out["bound"] = true
			out["device_name"] = dev.DeviceName
			out["device_model"] = dev.DeviceModel
			out["bound_at"] = dev.BoundAt.Format("2006-01-02 15:04")
			out["uid"] = dev.UID
		}
	}
	core.OK(c, out)
}

// bindUnbind POST /auth/bind/unbind（仅 admin）：解绑（吊销设备会话 + 清密钥）。
func (s *Service) bindUnbind(c *gin.Context) {
	if c.GetString("role") != "admin" {
		core.Err(c, 403, "仅管理员可解绑")
		return
	}
	bindMu.Lock() // SEC-05：与登录互斥，防止吊销与建会话交错
	defer bindMu.Unlock()
	if raw := core.GetSetting(s.db, kBindDevice); raw != "" {
		var dev bindDevice
		if json.Unmarshal([]byte(raw), &dev) == nil && dev.SessionToken != "" {
			s.db.Table("sessions").Where("token = ?", dev.SessionToken).Delete(nil)
		}
	}
	if err := core.SetSetting(s.db, kBindDevice, ""); err != nil {
		core.Err(c, 500, "设备记录清除失败: "+err.Error())
		return
	}
	if err := core.SetSetting(s.db, kBindKey, ""); err != nil {
		core.Err(c, 500, "密钥记录清除失败: "+err.Error())
		return
	}
	slog.Info("APP 绑定已解绑", "ip", c.ClientIP())
	core.OK(c, gin.H{"ok": true})
}

// bindLogin POST /auth/bind/login（匿名，安全入口之后）：绑定密钥换取会话。
// 请求：{bind_key, device_name, device_model, set_cookie}
// 校验通过 → 以密钥生成者身份签发 client=app 的 30 天会话（新设备顶替旧设备）。
// set_cookie=true 时额外用 Set-Cookie 下发 wm_session（供 Windows 桌面客户端
// 内置浏览器免密登录——JS 无法覆盖 profile 里残留的 HttpOnly 会话 Cookie，
// 必须由服务端下发才能覆盖），与 qrExchange 的 Cookie 语义一致。
func (s *Service) bindLogin(c *gin.Context) {
	ip := c.ClientIP()
	if !bindRate.allow("bind:"+ip, 5, time.Minute) {
		core.Err(c, 429, "尝试次数过多，请 1 分钟后再试")
		return
	}
	var req struct {
		BindKey     string `json:"bind_key" binding:"required"`
		DeviceName  string `json:"device_name"`
		DeviceModel string `json:"device_model"`
		SetCookie   bool   `json:"set_cookie"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	key := core.GetSetting(s.db, kBindKey)
	rec := parseBindKey(key)
	if rec == nil {
		core.Err(c, 404, "面板尚未生成绑定密钥（请在 Web 端系统设置生成）")
		return
	}
	// B13：有效期校验（90 天），过期须重新生成
	if time.Since(rec.CreatedAt) > bindKeyTTL {
		core.Err(c, 401, "绑定密钥已过期（有效期 90 天），请在 Web 端重新生成")
		return
	}
	input := strings.TrimSpace(req.BindKey)
	if !rec.bindMatchKey(input) {
		slog.Warn("绑定密钥校验失败", "ip", ip)
		core.Err(c, 401, "绑定密钥错误")
		return
	}
	// SEC-05：按绑定实体串行化——锁内重查密钥版本并完成吊销/建会话/设备更新的
	// 跨步骤一致，防止并发登录、解绑、重新生成密钥交错留下不匹配的有效会话。
	bindMu.Lock()
	defer bindMu.Unlock()
	keyNow := core.GetSetting(s.db, kBindKey)
	recNow := parseBindKey(keyNow)
	if recNow == nil || !recNow.CreatedAt.Equal(rec.CreatedAt) {
		core.Err(c, 409, "绑定密钥已更新，请使用最新密钥重试")
		return
	}
	// 旧明文记录就地升级为哈希存储
	if recNow.Legacy != "" {
		sum := sha256.Sum256([]byte(input))
		upgraded, _ := json.Marshal(bindKeyRec{KeyHash: hex.EncodeToString(sum[:]), CreatedAt: recNow.CreatedAt, LastUsed: time.Now()})
		core.SetSetting(s.db, kBindKey, string(upgraded))
	} else {
		recNow.LastUsed = time.Now()
		if updated, err := json.Marshal(recNow); err == nil {
			core.SetSetting(s.db, kBindKey, string(updated))
		}
	}
	var token string
	var boundUser core.User
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var dev bindDevice
		if raw := core.GetSetting(tx, kBindDevice); raw != "" {
			_ = json.Unmarshal([]byte(raw), &dev)
		}
		// 绑定者身份（生成密钥的管理员）
		var u core.User
		if err := tx.First(&u, dev.UID).Error; err != nil {
			return errors.New("绑定密钥的生成账号已不存在，请在 Web 端重新生成密钥")
		}
		if u.Disabled {
			return errors.New("绑定密钥的生成账号已被禁用")
		}
		boundUser = u
		// 一对一顶替：吊销旧绑定会话（与建会话同事务，任一失败整体回滚）
		if dev.SessionToken != "" {
			if err := tx.Table("sessions").Where("token = ?", dev.SessionToken).Delete(nil).Error; err != nil {
				return fmt.Errorf("吊销旧绑定会话失败: %w", err)
			}
		}
		token = randomToken(32)
		sess := core.Session{
			Token: token, UserID: u.ID, IP: ip, UA: c.Request.UserAgent(),
			Client:     SessionClientApp,
			DeviceName: strings.TrimSpace(req.DeviceName),
			ExpiresAt:  time.Now().Add(appSessionTTL),
		}
		if err := tx.Create(&sess).Error; err != nil {
			return fmt.Errorf("创建会话失败: %w", err)
		}
		// 更新绑定设备信息（一对一；与旧会话吊销、新会话创建同事务提交）
		newDev, _ := json.Marshal(bindDevice{
			UID: u.ID, DeviceName: strings.TrimSpace(req.DeviceName),
			DeviceModel: strings.TrimSpace(req.DeviceModel),
			BoundAt:     time.Now(), SessionToken: token,
		})
		return core.SetSetting(tx, kBindDevice, string(newDev))
	})
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	slog.Info("APP 绑定登录成功", "username", boundUser.Username, "device", req.DeviceName, "ip", ip)
	// 桌面客户端内置浏览器免密登录：服务端直接下发会话 Cookie，
	// Set-Cookie 可覆盖残留的旧 HttpOnly Cookie（JS document.cookie 做不到）。
	if req.SetCookie {
		http.SetCookie(c.Writer, &http.Cookie{
			Name: CookieSession, Value: token, Path: "/", HttpOnly: true,
			SameSite: http.SameSiteLaxMode, MaxAge: int(appSessionTTL.Seconds()),
			Secure: s.secureCookies(),
		})
	}
	core.OK(c, gin.H{
		"token":      token,
		"expires_at": time.Now().Add(appSessionTTL).Unix(),
		"username":   boundUser.Username,
		"role":       boundUser.Role,
	})
}
