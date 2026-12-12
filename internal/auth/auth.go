// Package auth 登录认证、会话管理、安全入口与防爆破锁定。
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/config"
	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/ipinfo"
)

const (
	CookieSession  = "wm_session"
	CookieEntrance = "wm_entrance"
)

// 会话客户端类型（docs/APP.md §4.2）：web 走 Cookie 24h；app 走 Bearer 30 天滑动续期。
const (
	SessionClientWeb = "web"
	SessionClientApp = "app"

	appSessionTTL = 30 * 24 * time.Hour // APP 会话有效期
	appRenewBelow = 15 * 24 * time.Hour // 剩余寿命低于此值时自动续期
	webSessionTTL = 24 * time.Hour      // Web 会话有效期
	webRenewBelow = 12 * time.Hour      // 剩余寿命低于此值时自动续期
)

// Role 面板角色：admin 全权限；operator 可操作全部功能（无用户管理）；viewer 只读。
type Role string

const (
	RoleAdmin    Role = "admin"
	RoleOperator Role = "operator"
	RoleViewer   Role = "viewer"
)

var validRoles = map[Role]bool{RoleAdmin: true, RoleOperator: true, RoleViewer: true}

func ValidRole(r string) bool { return validRoles[Role(r)] }

type Service struct {
	db    *gorm.DB
	cfg   *config.Config
	mu    sync.Mutex
	fails map[string][]time.Time
	// totpUsed 已使用的 TOTP 时间步（uid:step → 使用时间）：拒绝同一验证码在
	// 有效窗口内重放；容量超限时按时间清理，无长期增长。
	totpUsed map[string]int64
	qr       *qrStore
	oau      *oauthStore
	captcha  *captchaStore
}

func New(db *gorm.DB, cfg *config.Config) *Service {
	s := &Service{db: db, cfg: cfg, fails: map[string][]time.Time{}, totpUsed: map[string]int64{}, qr: newQRStore(), oau: newOAuthStore(), captcha: newCaptchaStore()}
	s.startFailCleaner()
	initOAuthCrypt(cfg)
	return s
}

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// secureCookies HTTPS 启用时为会话/入口 Cookie 附加 Secure 标志，
// 防止会话凭据随明文 HTTP 请求泄露。TLS 关闭时保持 false（否则 Cookie 无法工作），
// 此时启动日志会给出明确告警（见 cmd/server/main.go serve）。
func (s *Service) secureCookies() bool { return s.cfg.Server.TLS.Enabled }

// ---- 防爆破：15 分钟内失败 5 次锁定，按"IP"与"IP+用户名"双维度计数 ----
// 双维度：同 IP 换用户名、同用户名换 IP 都会被锁；计数表每 10 分钟
// 定期清理过期项，分布式扫描下不再无界增长。

const (
	maxFails          = 5
	failWindow        = 15 * time.Minute
	failCleanInterval = 10 * time.Minute
)

// startFailCleaner 定期清理过期失败记录（原实现只在对应 IP 再次登录时清理）。
// SEC-08：同周期清扫 bindRate（独立限频器，匿名状态表纳入有生命周期的清理）。
func (s *Service) startFailCleaner() {
	go func() {
		t := time.NewTicker(failCleanInterval)
		defer t.Stop()
		for range t.C {
			bindRate.sweep() // SEC-08：绑定限频匿名状态纳入周期清扫（key/过期记录释放）
			s.mu.Lock()
			now := time.Now()
			for k, ts := range s.fails {
				keep := ts[:0]
				for _, tt := range ts {
					if now.Sub(tt) < failWindow {
						keep = append(keep, tt)
					}
				}
				if len(keep) == 0 {
					delete(s.fails, k)
				} else {
					s.fails[k] = keep
				}
			}
			s.mu.Unlock()
		}
	}()
}

func failKeys(ip, username string) (string, string) {
	return "ip:" + ip, "user:" + ip + "\x00" + username
}

// locked 检查 IP 或 IP+用户名 任一维度达到失败上限。
func (s *Service) locked(ip, username string) (bool, time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	pick := func(k string) []time.Time {
		var keep []time.Time
		for _, t := range s.fails[k] {
			if now.Sub(t) < failWindow {
				keep = append(keep, t)
			}
		}
		s.fails[k] = keep
		return keep
	}
	ipKey, userKey := failKeys(ip, username)
	byIP := pick(ipKey)
	byUser := pick(userKey)
	longest := byIP
	if len(byUser) > len(longest) {
		longest = byUser
	}
	if len(byIP) >= maxFails || len(byUser) >= maxFails {
		return true, failWindow - now.Sub(longest[0])
	}
	return false, 0
}

func (s *Service) recordFail(ip, username string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ipKey, userKey := failKeys(ip, username)
	s.fails[ipKey] = append(s.fails[ipKey], time.Now())
	s.fails[userKey] = append(s.fails[userKey], time.Now())
}

func (s *Service) clearFails(ip, username string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ipKey, userKey := failKeys(ip, username)
	delete(s.fails, ipKey)
	delete(s.fails, userKey)
}

// totpReplayed 检查并记录 TOTP 时间步使用：同一 uid 的同一时间步只允许使用一次。
func (s *Service) totpReplayed(uid uint, step int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := fmt.Sprintf("%d:%d", uid, step)
	if _, ok := s.totpUsed[key]; ok {
		return true
	}
	s.totpUsed[key] = time.Now().Unix()
	if len(s.totpUsed) > 2048 {
		cut := time.Now().Add(-10 * time.Minute).Unix()
		for k, ts := range s.totpUsed {
			if ts < cut {
				delete(s.totpUsed, k)
			}
		}
	}
	return false
}

// ---- 路由 ----

// Register 注册认证路由；/auth/login 在安全入口校验之后匿名可访问，其余需会话。
func (s *Service) Register(api gin.IRouter) {
	api.POST("/auth/login", s.login)
	// 图形验证码（web 端登录强制，见 login）：匿名获取，安全入口之后
	s.captchaStartJanitor()
	api.GET("/auth/captcha", s.captchaHTTP)
	// 扫码登录（docs/APP.md §5）：create/state/exchange 匿名（安全入口之后）；
	// confirm/approve 需 APP 会话；/app/check-update 供 APP 自更新检查。
	s.qrStartJanitor()
	api.POST("/auth/qr/create", s.qrCreate)
	api.GET("/auth/qr/state", s.qrState)
	api.POST("/auth/qr/exchange", s.qrExchange)
	api.GET("/app/check-update", s.appCheckUpdate)
	// 第三方 OAuth 登录（internal/auth/oauth.go）：providers/start/callback/bind 匿名
	// （安全入口之后），link/binds/unbind 需会话（link 禁止 viewer）。
	s.oauthStartJanitor()
	api.GET("/auth/oauth/providers", s.oauthProviders)
	api.GET("/auth/oauth/:id/start", s.oauthStart)
	api.GET("/auth/oauth/:id/callback", s.oauthCallback)
	api.POST("/auth/oauth/bind", s.oauthBind)
	authed := api.Group("", s.Middleware())
	authed.GET("/auth/oauth/:id/link", s.RequireRole(RoleAdmin, RoleOperator), s.oauthLink)
	authed.GET("/auth/oauth/binds", s.oauthBinds)
	authed.POST("/auth/oauth/unbind/:id", s.oauthUnbind)
	authed.POST("/auth/logout", s.logout)
	authed.GET("/auth/me", s.me)
	authed.POST("/setting/2fa/setup", s.twoFASetup)
	authed.POST("/setting/2fa/enable", s.twoFAEnable)
	authed.POST("/setting/2fa/disable", s.twoFADisable)
	authed.GET("/setting/2fa/status", s.twoFAStatus)
	authed.GET("/sessions", s.listSessions)
	authed.GET("/auth/sessions", s.listSessions) // 别名：与前端 Setting.vue 一致
	authed.GET("/auth/session-policy", s.getSessionPolicy)
	authed.PUT("/auth/session-policy", s.setSessionPolicy)
	authed.DELETE("/sessions/:id", s.revokeSession)
	authed.DELETE("/auth/sessions/:id", s.revokeSession)
	authed.POST("/sessions/revoke-others", s.revokeOtherSessions)
	authed.POST("/auth/sessions/revoke-others", s.revokeOtherSessions) // 别名
	authed.GET("/auth/app-bind", s.appBindInfo)
	authed.GET("/auth/bind/status", s.bindStatus)
	authed.POST("/auth/bind/generate", s.bindGenerate)
	authed.POST("/auth/bind/unbind", s.bindUnbind)
	api.POST("/auth/bind/login", s.bindLogin)
	authed.POST("/auth/qr/confirm", s.qrConfirm)
	authed.POST("/auth/qr/approve", s.qrApprove)
}

func (s *Service) login(c *gin.Context) {
	var req struct {
		Username    string `binding:"required"`
		Password    string `binding:"required"`
		Code        string `json:"code"`         // 两因素验证码（启用 TOTP 时必填）
		Client      string `json:"client"`       // 缺省 web；app = 移动 APP 登录（30 天会话 + 响应返回 token）
		DeviceName  string `json:"device_name"`  // APP 设备名（机型），仅 client=app 时落库
		CaptchaID   string `json:"captcha_id"`   // 图形验证码 ID（web 端登录必填，APP 免验）
		CaptchaCode string `json:"captcha_code"` // 图形验证码用户输入
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	client := SessionClientWeb
	if req.Client == SessionClientApp {
		client = SessionClientApp
	}
	ip := c.ClientIP()
	// 图形验证码：web 端登录强制（APP 已发布客户端走 client=app 免验，保持兼容）；
	// 校验失败不计入防爆破锁定（验证码本身即节流，且失败记录按来源 IP 计数，避免误锁）。
	if client != SessionClientApp {
		if !s.captcha.verify(req.CaptchaID, req.CaptchaCode) {
			slog.Warn("图形验证码校验失败", "ip", ip)
			core.Err(c, 400, "图形验证码错误，请点击图片刷新后重试")
			return
		}
	}
	if ok, wait := s.locked(ip, req.Username); ok {
		core.Err(c, 429, fmt.Sprintf("登录失败次数过多，请 %d 分钟后再试", int(wait.Minutes())+1))
		return
	}
	var u core.User
	if err := s.db.Where("username = ?", req.Username).First(&u).Error; err != nil {
		// 用户不存在也执行一次 bcrypt 比较（恒定时间），防响应时间差枚举用户名
		_ = bcrypt.CompareHashAndPassword([]byte(dummyHash), []byte(req.Password))
		s.recordFail(ip, req.Username)
		slog.Warn("登录失败", "username", req.Username, "ip", ip)
		core.Err(c, 401, "用户名或密码错误")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(req.Password)) != nil {
		s.recordFail(ip, req.Username)
		slog.Warn("登录失败", "username", req.Username, "ip", ip)
		core.Err(c, 401, "用户名或密码错误")
		return
	}
	if u.Disabled {
		slog.Warn("已禁用账号尝试登录", "username", req.Username, "ip", ip)
		core.Err(c, 403, "账号已被禁用，请联系管理员")
		return
	}
	if u.TOTPSecret != "" {
		if req.Code == "" {
			// 验证码在校验时已被消费，回存一次供带 TOTP 码的二次提交复用
			if client != SessionClientApp {
				s.captcha.restore(req.CaptchaID, req.CaptchaCode)
			}
			core.OK(c, gin.H{"need_2fa": true})
			return
		}
		step, ok := totpTimeStep(u.TOTPSecret, req.Code, time.Now())
		if !ok || s.totpReplayed(u.ID, step) {
			s.recordFail(ip, req.Username)
			core.Err(c, 401, "两因素验证码错误")
			return
		}
	}
	s.clearFails(ip, req.Username)
	token := randomToken(32)
	ttl := webSessionTTL
	if client == SessionClientApp {
		ttl = appSessionTTL
	}
	device := strings.TrimSpace(req.DeviceName)
	if len(device) > 128 {
		device = device[:128]
	}
	sess := core.Session{Token: token, UserID: u.ID, IP: ip, UA: c.Request.UserAgent(),
		Client: client, DeviceName: device, ExpiresAt: time.Now().Add(ttl)}
	if err := s.db.Create(&sess).Error; err != nil {
		core.Err(c, 500, "创建会话失败")
		return
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name: CookieSession, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: int(ttl.Seconds()),
		Secure: s.secureCookies(),
	})
	slog.Info("登录成功", "username", u.Username, "role", u.Role, "ip", ip, "client", client)
	out := gin.H{"username": u.Username, "role": u.Role, "client": client}
	if client == SessionClientApp {
		// APP 会话：token 进响应体供 Bearer 携带（web 保持不下发 token 的既有行为）
		out["token"] = token
		out["expires_at"] = sess.ExpiresAt.Unix()
	}
	core.OK(c, out)
}

func (s *Service) logout(c *gin.Context) {
	if tok := c.GetString("session"); tok != "" {
		s.db.Where("token = ?", tok).Delete(&core.Session{})
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: CookieSession, Value: "", Path: "/", MaxAge: -1, Secure: s.secureCookies()})
	core.OK(c, nil)
}

func (s *Service) me(c *gin.Context) {
	core.OK(c, gin.H{"username": c.GetString("user"), "role": c.GetString("role")})
}

// ---- 中间件 ----

// apiTokenFrom 提取开放 API Token（Authorization: Bearer xxx 或 X-Api-Token）。
// Token 记录与 scope 校验见 apitoken.go。
func apiTokenFrom(c *gin.Context) string {
	if h := c.GetHeader("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	}
	return strings.TrimSpace(c.GetHeader("X-Api-Token"))
}

func (s *Service) currentSession(c *gin.Context) (*core.Session, bool) {
	// D7：同一请求内缓存（入口中间件与会话中间件各查一次库 → 只查一次）
	if v, ok := c.Get("cookie_session"); ok {
		if sess, ok := v.(*core.Session); ok && sess != nil {
			return sess, true
		}
		return nil, false
	}
	tok, err := c.Cookie(CookieSession)
	if err != nil || tok == "" {
		c.Set("cookie_session", (*core.Session)(nil))
		return nil, false
	}
	var sess core.Session
	if err := s.db.Where("token = ?", tok).First(&sess).Error; err != nil {
		c.Set("cookie_session", (*core.Session)(nil))
		return nil, false
	}
	if time.Now().After(sess.ExpiresAt) {
		s.db.Delete(&sess)
		c.Set("cookie_session", (*core.Session)(nil))
		return nil, false
	}
	c.Set("cookie_session", &sess)
	return &sess, true
}

// bearerSession Bearer 令牌按 APP 会话匹配（仅 client=app；web 会话只走 Cookie）。
// 命中后缓存进 gin context，同一请求的入口中间件与会话中间件不再重复查库。
func (s *Service) bearerSession(c *gin.Context, token string) (*core.Session, bool) {
	if v, ok := c.Get("bearer_session"); ok {
		// 缓存值可能是类型化 nil（未命中时写入），断言成功也必须判空
		if sess, ok := v.(*core.Session); ok && sess != nil {
			return sess, true
		}
		return nil, false
	}
	var sess core.Session
	if err := s.db.Where("token = ? AND client = ?", token, SessionClientApp).First(&sess).Error; err != nil {
		c.Set("bearer_session", (*core.Session)(nil))
		return nil, false
	}
	if time.Now().After(sess.ExpiresAt) {
		s.db.Delete(&sess)
		c.Set("bearer_session", (*core.Session)(nil))
		return nil, false
	}
	c.Set("bearer_session", &sess)
	return &sess, true
}

// applySession 校验用户并注入上下文、APP/Web 会话滑动续期、在线会话自动踢出策略、viewer 只读拦截。
func (s *Service) applySession(c *gin.Context, sess *core.Session) bool {
	var u core.User
	if err := s.db.First(&u, sess.UserID).Error; err != nil {
		core.Unauthorized(c)
		return false
	}
	if u.Disabled {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": 403, "msg": "账号已被禁用"})
		return false
	}
	c.Set("user", u.Username)
	c.Set("uid", u.ID)
	c.Set("role", u.Role)
	c.Set("session", sess.Token)

	// 在线会话自动踢出策略：不登录超时（距创建）与不在线超时（距最后活跃），超限即删会话并拒绝
	lastActive := sess.LastActiveAt
	if lastActive.IsZero() {
		lastActive = sess.CreatedAt // 存量会话无记录，首次请求补记
	}
	pol := s.sessionPolicy()
	now := time.Now()
	kick := ""
	if pol.NotLoginMinutes > 0 && now.Sub(sess.CreatedAt) > time.Duration(pol.NotLoginMinutes)*time.Minute {
		kick = "会话已超过不登录时限（" + policyHuman(pol.NotLoginMinutes) + "），被自动踢出"
	} else if pol.OfflineMinutes > 0 && now.Sub(lastActive) > time.Duration(pol.OfflineMinutes)*time.Minute {
		kick = "会话不在线超过 " + policyHuman(pol.OfflineMinutes) + "，被自动踢出"
	}
	if kick != "" {
		s.db.Where("token = ?", sess.Token).Delete(&core.Session{})
		slog.Info("会话被自动踢出", "uid", sess.UserID, "client", sess.Client, "ip", sess.IP, "reason", kick)
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": kick})
		return false
	}
	// 最后在线节流写库（>60s 才写，避免高频请求打库）
	if now.Sub(lastActive) > time.Minute {
		if err := s.db.Model(&core.Session{}).Where("token = ?", sess.Token).
			Update("last_active_at", now).Error; err != nil {
			slog.Warn("会话在线时间写入失败", "err", err)
		}
	}

	// APP 会话滑动续期：剩余寿命 <15 天自动续至 30 天（仅跨过阈值才写库）
	if sess.Client == SessionClientApp && time.Until(sess.ExpiresAt) < appRenewBelow {
		if err := s.db.Model(&core.Session{}).Where("token = ?", sess.Token).
			Update("expires_at", time.Now().Add(appSessionTTL)).Error; err != nil {
			slog.Warn("APP 会话续期失败", "err", err)
		}
	}

	// Web 会话滑动续期：剩余 <12h 自动续至 24h 并重发 Cookie 同步浏览器有效期（闲置超 24h 仍需重新登录）
	if sess.Client == SessionClientWeb && time.Until(sess.ExpiresAt) < webRenewBelow {
		newExp := time.Now().Add(webSessionTTL)
		if err := s.db.Model(&core.Session{}).Where("token = ?", sess.Token).
			Update("expires_at", newExp).Error; err != nil {
			slog.Warn("Web 会话续期失败", "err", err)
		} else {
			sess.ExpiresAt = newExp
			http.SetCookie(c.Writer, &http.Cookie{
				Name: CookieSession, Value: sess.Token, Path: "/", HttpOnly: true,
				SameSite: http.SameSiteLaxMode, MaxAge: int(webSessionTTL.Seconds()),
				Secure: s.secureCookies(),
			})
		}
	}

	// viewer 只读：拦截写方法（退出登录与扫码确认/授权为认证动作，一并豁免）
	if Role(u.Role) == RoleViewer {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			switch c.Request.URL.Path {
			case "/api/auth/logout", "/api/auth/qr/confirm", "/api/auth/qr/approve":
			default:
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": 403, "msg": "viewer 为只读角色，无权执行此操作"})
				return false
			}
		}
	}
	c.Next()
	return true
}

// SessionPolicy 在线会话自动踢出策略（分钟，0 = 不启用）。
type SessionPolicy struct {
	OfflineMinutes  int `json:"offline_minutes"`   // 不在线超过 N 分钟自动踢
	NotLoginMinutes int `json:"not_login_minutes"` // 距登录超过 N 分钟自动踢
}

var sessionPolicyCache struct {
	mu  sync.Mutex
	pol SessionPolicy
	at  time.Time
}

// sessionPolicy 读取自动踢出策略（60s 内存缓存）。存量数据/解析失败按全 0（不启用）处理。
func (s *Service) sessionPolicy() SessionPolicy {
	sessionPolicyCache.mu.Lock()
	defer sessionPolicyCache.mu.Unlock()
	if time.Since(sessionPolicyCache.at) < time.Minute {
		return sessionPolicyCache.pol
	}
	var pol SessionPolicy
	if raw := core.GetSetting(s.db, core.KSessionPolicy); raw != "" {
		_ = json.Unmarshal([]byte(raw), &pol)
	}
	if pol.OfflineMinutes < 0 {
		pol.OfflineMinutes = 0
	}
	if pol.NotLoginMinutes < 0 {
		pol.NotLoginMinutes = 0
	}
	sessionPolicyCache.pol = pol
	sessionPolicyCache.at = time.Now()
	return pol
}

// policyHuman 分钟数的人类可读文案（策略提示用）。
func policyHuman(minutes int) string {
	switch {
	case minutes%60 == 0 && minutes >= 60:
		return fmt.Sprintf("%d 小时", minutes/60)
	default:
		return fmt.Sprintf("%d 分钟", minutes)
	}
}

// getSessionPolicy 读取自动踢出策略。
func (s *Service) getSessionPolicy(c *gin.Context) {
	core.OK(c, s.sessionPolicy())
}

// setSessionPolicy 保存自动踢出策略（仅 admin）。两项均可选 0（不启用）或 10 分钟~48 小时（10~2880 分钟）。
func (s *Service) setSessionPolicy(c *gin.Context) {
	if Role(c.GetString("role")) != RoleAdmin {
		core.Err(c, 403, "仅管理员可修改在线会话自动踢出策略")
		return
	}
	var req SessionPolicy
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	check := func(v int, name string) bool {
		if v == 0 {
			return true
		}
		if v < 10 || v > 2880 {
			core.Err(c, 400, name+"范围：10 分钟 ~ 48 小时（2880 分钟），0 表示不启用")
			return false
		}
		return true
	}
	if !check(req.OfflineMinutes, "不在线超时") || !check(req.NotLoginMinutes, "不登录超时") {
		return
	}
	raw, _ := json.Marshal(SessionPolicy{OfflineMinutes: req.OfflineMinutes, NotLoginMinutes: req.NotLoginMinutes})
	if err := core.SetSetting(s.db, core.KSessionPolicy, string(raw)); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	sessionPolicyCache.mu.Lock()
	sessionPolicyCache.pol = SessionPolicy{OfflineMinutes: req.OfflineMinutes, NotLoginMinutes: req.NotLoginMinutes}
	sessionPolicyCache.at = time.Now()
	sessionPolicyCache.mu.Unlock()
	slog.Info("在线会话自动踢出策略已更新", "offline_minutes", req.OfflineMinutes, "not_login_minutes", req.NotLoginMinutes, "by", c.GetString("user"))
	core.OK(c, req)
}

// Middleware API 鉴权：校验会话、注入 user/uid/role/session，并拦截 viewer 的写操作。
// Bearer 令牌两级匹配：先开放 API Token（等效 admin），未命中再按 APP 会话（docs/APP.md §4.2）。
func (s *Service) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 开放 API Token：等效 admin 会话 + scope 权限校验（外部脚本 / MCP 客户端）
		if bearer := apiTokenFrom(c); bearer != "" {
			// 第一级：开放 API Token（等效 admin，按自身 scope 授权；不可调用 MCP 端点）
			if rec := s.APITokenRec(); rec != nil && s.apiTokenMatch(c, rec) {
				if !s.apiTokenDenied(c, rec) {
					c.Set("token_readonly", rec.ReadOnly)
					c.Set("user", "api")
					c.Set("uid", uint(0))
					c.Set("role", string(RoleAdmin))
					c.Next()
					return
				}
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": 403, "msg": "API Token 权限不足（模块未授权、只读模式，或该端点不开放给 API Token）"})
				return
			}
			// 第二级：MCP Token——仅 MCP 端点与本机回环（MCP 工具执行）放行，权限独立于 API Token
			if mrec := s.MCPTokenRec(); mrec != nil && s.apiTokenMatch(c, mrec) {
				path := c.Request.URL.Path
				mcpEndpoint := path == "/api/mcp" || strings.HasPrefix(path, "/api/mcp/")
				if mcpEndpoint && !s.mcpTokenDenied(c, mrec) {
					c.Set("token_readonly", mrec.ReadOnly)
					c.Set("user", "mcp")
					c.Set("uid", uint(0))
					c.Set("role", string(RoleAdmin))
					c.Next()
					return
				}
				// 工具内部调用必须同时满足：本机回环 + 进程级随机标记（B9：外部即使从本机
				// 经反代发起，也无法伪造该随机值）。恒定时间比较防时序侧信道
				if !mcpEndpoint && isLoopback(c) && subtle.ConstantTimeCompare(
					[]byte(c.GetHeader("X-MCP-Loopback")), []byte(core.LoopbackSecret())) == 1 && !s.mcpTokenDenied(c, mrec) {
					c.Set("token_readonly", mrec.ReadOnly)
					c.Set("user", "mcp")
					c.Set("uid", uint(0))
					c.Set("role", string(RoleAdmin))
					c.Next()
					return
				}
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": "MCP Token 仅可用于 MCP 端点（/api/mcp）；开放 API 请使用 API Token"})
				return
			}
			// 第三级：APP 会话令牌（docs/APP.md §4.2）
			if sess, ok := s.bearerSession(c, bearer); ok {
				s.applySession(c, sess)
				return
			}
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": "API Token 无效或未启用"})
			return
		}
		sess, ok := s.currentSession(c)
		if !ok {
			core.Unauthorized(c)
			return
		}
		s.applySession(c, sess)
	}
}

// EntranceRequired API 入口防护：包括登录在内的所有 /api 请求必须先经过安全入口；
// 持有效开放 API Token 或 APP 会话令牌的客户端豁免入口 Cookie。
// 出示了 Bearer 凭证但验证失败的请求返回 401（客户端据此回到登录页），未出示凭证的仍 404 隐身。
func (s *Service) EntranceRequired() gin.HandlerFunc {
	return func(c *gin.Context) {
		if s.APITokenValid(c) {
			c.Next()
			return
		}
		if bearer := apiTokenFrom(c); bearer != "" {
			if _, ok := s.bearerSession(c, bearer); ok {
				c.Next()
				return
			}
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": "凭证无效或已过期，请重新登录"})
			return
		}
		if ck, err := c.Cookie(CookieEntrance); err == nil && ck == s.cfg.Server.Entrance {
			c.Next()
			return
		}
		c.String(http.StatusNotFound, "404 page not found")
		c.Abort()
	}
}

// HandleEntrance 处理 /s/:code：入口串正确时写入口 Cookie 并跳转首页，否则 404。
func (s *Service) HandleEntrance(c *gin.Context) {
	if c.Param("code") != s.cfg.Server.Entrance {
		c.String(http.StatusNotFound, "404 page not found")
		return
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name: CookieEntrance, Value: s.cfg.Server.Entrance, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: 30 * 86400,
		Secure: s.secureCookies(),
	})
	c.Redirect(http.StatusFound, "/")
}

// SpaAllowed SPA 页面防护：有效会话或入口 Cookie 才可见面板界面，否则 404。
func (s *Service) SpaAllowed(c *gin.Context) bool {
	if _, ok := s.currentSession(c); ok {
		return true
	}
	ck, err := c.Cookie(CookieEntrance)
	return err == nil && ck == s.cfg.Server.Entrance
}

// ---- TOTP（RFC 6238，SHA-1 / 6 位 / 30s 窗口，容差 ±1）----

func totpCode(secret string, t time.Time) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(secret))
	if err != nil {
		return "", err
	}
	counter := uint64(t.Unix() / 30)
	var buf [8]byte
	for i := 7; i >= 0; i-- {
		buf[i] = byte(counter)
		counter >>= 8
	}
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	code := (uint64(sum[off])&0x7f)<<24 | uint64(sum[off+1])<<16 | uint64(sum[off+2])<<8 | uint64(sum[off+3])
	return fmt.Sprintf("%06d", code%1000000), nil
}

func totpVerify(secret, code string) bool {
	_, ok := totpTimeStep(secret, code, time.Now())
	return ok
}

// totpTimeStep 验证验证码并返回命中的时间步（供重放检测使用）。
func totpTimeStep(secret, code string, now time.Time) (int64, bool) {
	for _, d := range []time.Duration{-30 * time.Second, 0, 30 * time.Second} {
		t := now.Add(d)
		got, err := totpCode(secret, t)
		if err == nil && subtle.ConstantTimeCompare([]byte(got), []byte(strings.TrimSpace(code))) == 1 {
			return t.Unix() / 30, true
		}
	}
	return 0, false
}

// totpGenerate 随机 20 字节 base32 secret。
func totpGenerate() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b), nil
}

// dummyHash 固定 bcrypt 哈希：用户不存在时也执行一次等价比较，
// 使两种失败路径的响应时间一致，防用户名枚举。
var dummyHash = func() string {
	h, _ := bcrypt.GenerateFromPassword([]byte("clupanel-dummy-password-9f3a"), bcrypt.DefaultCost)
	return string(h)
}()

// twoFAStatus 当前账号是否已启用 2FA（APP/前端状态显示用）。
func (s *Service) twoFAStatus(c *gin.Context) {
	uid := c.GetUint("uid")
	var u core.User
	if err := s.db.First(&u, uid).Error; err != nil {
		core.Err(c, 404, "用户不存在")
		return
	}
	core.OK(c, gin.H{"enabled": u.TOTPSecret != ""})
}

// twoFASetup 生成待绑定的 TOTP secret 与 otpauth URL（不落库，enable 时才保存）。
func (s *Service) twoFASetup(c *gin.Context) {
	uid := c.GetUint("uid")
	var u core.User
	if err := s.db.First(&u, uid).Error; err != nil {
		core.Err(c, 404, "用户不存在")
		return
	}
	secret, err := totpGenerate()
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	url := fmt.Sprintf("otpauth://totp/clupanel:%s?secret=%s&issuer=clupanel", u.Username, secret)
	core.OK(c, gin.H{"secret": secret, "url": url})
}

// twoFAEnable 校验验证码后启用 2FA。SEC-04：首次绑定与更换分开——
// 更换已有 2FA 必须同时出示旧因子验证码与账号密码，仅凭有效会话不能覆盖旧因子
//（安全强度不低于需要密码的 disable）。
func (s *Service) twoFAEnable(c *gin.Context) {
	var req struct {
		Secret   string `binding:"required"`
		Code     string `binding:"required"`
		OldCode  string `json:"old_code"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	uid := c.GetUint("uid")
	var u core.User
	if err := s.db.First(&u, uid).Error; err != nil {
		core.Err(c, 404, "用户不存在")
		return
	}
	if u.TOTPSecret != "" {
		// 更换已有因子：旧因子验证码 + 密码双重确认
		if req.Password == "" || bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(req.Password)) != nil {
			core.Err(c, 400, "更换 2FA 需要验证账号密码")
			return
		}
		if req.OldCode == "" || !totpVerify(u.TOTPSecret, req.OldCode) {
			core.Err(c, 400, "旧两因素验证码错误，无法更换")
			return
		}
	}
	if !totpVerify(req.Secret, req.Code) {
		core.Err(c, 400, "验证码错误，请核对时间与密钥")
		return
	}
	if err := s.db.Model(&core.User{}).Where("id = ?", uid).Update("totp_secret", req.Secret).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"ok": true})
}

// twoFADisable 关闭 2FA（需密码确认）。
func (s *Service) twoFADisable(c *gin.Context) {
	var req struct {
		Password string `binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	uid := c.GetUint("uid")
	var u core.User
	if err := s.db.First(&u, uid).Error; err != nil {
		core.Err(c, 404, "用户不存在")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(req.Password)) != nil {
		core.Err(c, 400, "密码错误")
		return
	}
	if err := s.db.Model(&u).Update("totp_secret", "").Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"ok": true})
}

// listSessions 当前用户的在线会话（其他设备登录）。
func (s *Service) listSessions(c *gin.Context) {
	uid := c.GetUint("uid")
	cur := c.GetString("session")
	var rows []core.Session
	s.db.Where("user_id = ? AND expires_at > ?", uid, time.Now()).Order("expires_at DESC").Find(&rows)
	items := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		client := r.Client
		if client == "" {
			client = SessionClientWeb // 存量数据缺省视为 web
		}
		items = append(items, gin.H{
			"id":          r.Token,
			"ip":          r.IP,
			"ip_location": ipinfo.Lookup(r.IP), // 12h 缓存，未命中时才请求远程接口
			"ua":          r.UA,
			"client":      client,
			"device_name": r.DeviceName,
			"current":     r.Token == cur,
			"expires":     r.ExpiresAt.Format("2006-01-02 15:04:05"),
			"last_active": r.LastActiveAt.Format("2006-01-02 15:04:05"),
			"created_at":  r.CreatedAt.Format("2006-01-02 15:04:05"),
		})
	}
	core.OK(c, items)
}

// revokeSession 踢出指定会话。
func (s *Service) revokeSession(c *gin.Context) {
	uid := c.GetUint("uid")
	id := c.Param("id")
	res := s.db.Where("token = ? AND user_id = ?", id, uid).Delete(&core.Session{})
	if res.Error != nil {
		core.Err(c, 500, res.Error.Error())
		return
	}
	core.OK(c, gin.H{"revoked": res.RowsAffected})
}

// revokeOtherSessions 一键退出除当前设备外的全部会话。
func (s *Service) revokeOtherSessions(c *gin.Context) {
	uid := c.GetUint("uid")
	cur := c.GetString("session")
	res := s.db.Where("user_id = ? AND token <> ? AND expires_at > ?", uid, cur, time.Now()).Delete(&core.Session{})
	if res.Error != nil {
		core.Err(c, 500, res.Error.Error())
		return
	}
	slog.Info("一键退出其他设备", "uid", uid, "revoked", res.RowsAffected, "ip", c.ClientIP())
	core.OK(c, gin.H{"revoked": res.RowsAffected})
}
