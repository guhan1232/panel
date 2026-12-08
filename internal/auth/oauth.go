// oauth.go —— 第三方 OAuth 客户端登录（授权码流程）：自定义 OIDC 提供商，可配置多个。
// 管理员在设置页添加任意 OIDC 提供商（Keycloak/Authentik/Auth0/Okta/Casdoor/CAS 等
// 兼容 OAuth2 授权码的服务），每个独立配置 client_id/secret/端点/字段映射。
//
// 流程（login 模式）：登录页 GET /auth/oauth/:id/start → 302 授权页 → 提供商回调
// GET /auth/oauth/:id/callback → state 一次性校验 → 换 access_token → 拉用户信息 →
//   已绑定：创建 web 会话并回面板；
//   未绑定：签发 5 分钟一次性绑定票据 → 302 /login?oauth_bind=…，用户在登录页
//   提交面板账密（与登录同强度校验，含 2FA/防爆破），POST /auth/oauth/bind 完成
//   绑定并自动登录。自动注册（可选，默认关）则跳过绑定直接建号登录。
// link 模式（已登录用户绑定）：GET /auth/oauth/:id/link 携带会话，回调后直接绑定
// 当前用户并回设置页。
//
// 安全设计：
//   - state 内存表 10 分钟 TTL + 取出即删（防 CSRF/重放）；匿名端点按 IP 限频
//   - client_secret AES-GCM 加密落库（密钥复用 server.secret / dataDir/.auth.key）
//   - 绑定需出示面板账密，第三方身份无法凭空接管面板账号
//   - 自动注册账号无密码（仅能 OAuth 登录），角色默认 viewer，管理员可重置密码
package auth

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"cnb.cool/hanyuxin/panel/internal/config"
	"cnb.cool/hanyuxin/panel/internal/core"
)

const (
	oauthStateTTL    = 10 * time.Minute         // 授权流程 state 有效期
	oauthTicketTTL   = 5 * time.Minute          // 未绑定身份的绑定票据有效期
	oauthHTTPTimeout = 15 * time.Second         // 对提供商的出站请求超时
	oauthBoundURL    = "/setting?oauth_bound=1" // link 成功后的回跳（设置页）
	oauthFlowCookie  = "oauth_flow"             // SEC-02：流程浏览器绑定 Cookie
)

// OAuthProvCfg 单个自定义 OAuth/OIDC 提供商配置（管理员可添加多个，ID 持久化）。
type OAuthProvCfg struct {
	ID       string `json:"id"`    // 稳定标识（创建时生成，回调路由 /auth/oauth/:id/callback 使用）
	Label    string `json:"label"` // 登录页按钮显示名
	Enabled  bool   `json:"enabled"`
	ClientID string `json:"client_id"`
	Scopes   string `json:"scopes"` // 空 = 默认 "openid profile email"

	// OIDC 三端点（标准 OpenID Connect 发现文档中的 authorization_endpoint /
	// token_endpoint / userinfo_endpoint，从 IdP 的 .well-known/openid-configuration 复制）。
	AuthURL     string `json:"auth_url"`
	TokenURL    string `json:"token_url"`
	UserInfoURL string `json:"user_info_url"`

	// 用户信息字段映射：唯一 ID 默认 sub；显示名默认 preferred_username。
	SubField  string `json:"sub_field"`
	NameField string `json:"name_field"`

	BaseURL string `json:"base_url"` // 回调地址覆盖（反代后公网域名与面板对外地址不一致时填）
}

// oauthGlobals 全局策略（Setting oauth_global_json）。
type oauthGlobals struct {
	AutoRegister bool   `json:"auto_register"` // 首次 OAuth 登录自动创建账号（默认关）
	AutoRole     string `json:"auto_role"`     // 自动注册的账号角色（默认 viewer）
}

// 提供商数量上限与 ID 规则：ID 为前端创建时生成的稳定标识（进回调 URL），仅允许
// 字母/数字/中划线，防路由注入；数量上限防配置表无界增长。
const oauthMaxProviders = 10

var oauthIDRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{1,31}$`)

// ---- AES-GCM（client_secret 加密；密钥来源与终端凭据一致：server.secret 优先，缺省 dataDir/.auth.key）----

var oauthCryptKey []byte

func initOAuthCrypt(cfg *config.Config) {
	if cfg.Server.Secret != "" {
		if k, err := hex.DecodeString(cfg.Server.Secret); err == nil && len(k) >= 32 {
			oauthCryptKey = k[:32]
			return
		}
	}
	keyPath := filepath.Join(cfg.DataDir, ".auth.key")
	if b, err := os.ReadFile(keyPath); err == nil && len(b) >= 32 {
		oauthCryptKey = b[:32]
		return
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return
	}
	_ = os.WriteFile(keyPath, k, 0o600)
	oauthCryptKey = k
	slog.Info("已生成 OAuth 凭据加密密钥", "path", keyPath)
}

func oauthEncrypt(plain string) string {
	if plain == "" || len(oauthCryptKey) == 0 {
		return ""
	}
	block, _ := aes.NewCipher(oauthCryptKey)
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return ""
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return ""
	}
	return hex.EncodeToString(gcm.Seal(nonce, nonce, []byte(plain), nil))
}

func oauthDecrypt(cipherHex string) string {
	if cipherHex == "" || len(oauthCryptKey) == 0 {
		return ""
	}
	b, err := hex.DecodeString(cipherHex)
	if err != nil || len(b) < 12 {
		return ""
	}
	block, _ := aes.NewCipher(oauthCryptKey)
	gcm, _ := cipher.NewGCM(block)
	ns := gcm.NonceSize()
	plain, err := gcm.Open(nil, b[:ns], b[ns:], nil)
	if err != nil {
		return ""
	}
	return string(plain)
}

// ---- state / 票据内存存储（与 qrStore 同模式：TTL + 限频 + 定期清扫）----

type oauthStateRec struct {
	Key       string
	Provider  string
	Mode      string // login | link | bind
	UID       uint   // link 模式的目标用户
	Subject   string // bind 模式缓存的第三方身份
	UserName  string // bind 模式缓存的第三方显示名
	IP        string
	Flow      string // SEC-02：发起浏览器的流程标识（HttpOnly Cookie），回调时核对防跨浏览器完成流程
	Session   string // link 模式发起会话的 token，回调时校验原会话仍然成立（注销后绑定不能继续）
	ExpiresAt time.Time
}

type oauthStore struct {
	mu      sync.Mutex
	m       map[string]*oauthStateRec
	limiter map[string][]time.Time
	once    sync.Once
}

func newOAuthStore() *oauthStore { return &oauthStore{m: map[string]*oauthStateRec{}, limiter: map[string][]time.Time{}} }

func (o *oauthStore) put(r *oauthStateRec) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.m[r.Key] = r
}

// take 取出记录（一次性：无论有效与否均删除；过期返回 nil）。
func (o *oauthStore) take(key string) *oauthStateRec {
	o.mu.Lock()
	defer o.mu.Unlock()
	r, ok := o.m[key]
	if !ok {
		return nil
	}
	delete(o.m, key)
	if time.Now().After(r.ExpiresAt) {
		return nil
	}
	return r
}

// peek 查看记录（不消费，供绑定流程多次校验账密/2FA 使用；最终成功时再 take）。
func (o *oauthStore) peek(key string) *oauthStateRec {
	o.mu.Lock()
	defer o.mu.Unlock()
	r, ok := o.m[key]
	if !ok || time.Now().After(r.ExpiresAt) {
		return nil
	}
	return r
}

func (o *oauthStore) allow(key string, max int, window time.Duration) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	now := time.Now()
	var keep []time.Time
	for _, t := range o.limiter[key] {
		if now.Sub(t) < window {
			keep = append(keep, t)
		}
	}
	if len(keep) >= max {
		o.limiter[key] = keep
		return false
	}
	o.limiter[key] = append(keep, now)
	return true
}

func (o *oauthStore) sweep() {
	o.mu.Lock()
	defer o.mu.Unlock()
	now := time.Now()
	for k, r := range o.m {
		if now.After(r.ExpiresAt) {
			delete(o.m, k)
		}
	}
	for k, ts := range o.limiter {
		var keep []time.Time
		for _, t := range ts {
			if now.Sub(t) < 10*time.Minute {
				keep = append(keep, t)
			}
		}
		if len(keep) == 0 {
			delete(o.limiter, k)
		} else {
			o.limiter[k] = keep
		}
	}
}

// oauthStartJanitor 定期清扫过期 state/票据（幂等）。
func (s *Service) oauthStartJanitor() {
	s.oau.once.Do(func() {
		go func() {
			t := time.NewTicker(60 * time.Second)
			defer t.Stop()
			for range t.C {
				s.oau.sweep()
			}
		}()
	})
}

// ---- 配置读写 ----

// oauthLoadCfg 读取全部 OAuth 配置：自定义提供商列表（明文 JSON，按存储顺序）、
// client_secret（AES-GCM 密文 JSON，key 为提供商 id）、全局策略。
func (s *Service) oauthLoadCfg() ([]OAuthProvCfg, map[string]string, oauthGlobals) {
	var provs []OAuthProvCfg
	if raw := core.GetSetting(s.db, core.KOAuthProviders); raw != "" {
		_ = json.Unmarshal([]byte(raw), &provs)
	}
	secrets := map[string]string{}
	if raw := core.GetSetting(s.db, core.KOAuthSecrets); raw != "" {
		if plain := oauthDecrypt(raw); plain != "" {
			_ = json.Unmarshal([]byte(plain), &secrets)
		}
	}
	var g oauthGlobals
	if raw := core.GetSetting(s.db, core.KOAuthGlobal); raw != "" {
		_ = json.Unmarshal([]byte(raw), &g)
	}
	if g.AutoRole == "" {
		g.AutoRole = string(RoleViewer)
	}
	return provs, secrets, g
}

// oauthByID 按配置列表构建 id → 配置映射（端点按 id 查找用）。
func oauthByID(list []OAuthProvCfg) map[string]OAuthProvCfg {
	m := make(map[string]OAuthProvCfg, len(list))
	for _, p := range list {
		m[p.ID] = p
	}
	return m
}

func (s *Service) oauthSaveProviders(provs []OAuthProvCfg) error {
	raw, err := json.Marshal(provs)
	if err != nil {
		return err
	}
	return core.SetSetting(s.db, core.KOAuthProviders, string(raw))
}

// ---- 地址推导 ----

// oauthRedirectURI OAuth 回调地址（提供商控制台需填与此一致）：
// 提供商 base_url 覆盖优先，否则沿用面板对外地址（app_public_url → 反代头 → 请求 Host）。
func (s *Service) oauthRedirectURI(c *gin.Context, p OAuthProvCfg) string {
	if base := strings.TrimSpace(p.BaseURL); base != "" {
		return strings.TrimRight(base, "/") + "/api/auth/oauth/" + p.ID + "/callback"
	}
	return s.publicHost(c) + "/api/auth/oauth/" + p.ID + "/callback"
}

// oauthAuthURL 构造授权页地址（标准 OAuth2 授权码参数）。
func (s *Service) oauthAuthURL(c *gin.Context, p OAuthProvCfg, state string) string {
	u, err := url.Parse(p.AuthURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	q := u.Query()
	q.Set("client_id", p.ClientID)
	q.Set("redirect_uri", s.oauthRedirectURI(c, p))
	q.Set("response_type", "code")
	q.Set("scope", p.Scopes)
	q.Set("state", state)
	u.RawQuery = q.Encode()
	return u.String()
}

func oauthRedirectErr(c *gin.Context, msg string) {
	c.Redirect(http.StatusFound, "/login?oauth_err="+url.QueryEscape(msg))
}

// ---- 提供商交互 ----

var oauthClient = &http.Client{Timeout: oauthHTTPTimeout}

// oauthExchangeToken 用授权码换 access_token（标准 OAuth2：form POST +
// grant_type=authorization_code；响应兼容 JSON 与 form 编码两种格式）。
func oauthExchangeToken(p OAuthProvCfg, secret, code, redirectURI string) (string, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"client_id":     {p.ClientID},
		"client_secret": {secret},
		"redirect_uri":  {redirectURI},
	}
	req, err := http.NewRequest(http.MethodPost, p.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := oauthClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("连接授权服务器失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	// 提取 access_token：优先 JSON；部分提供商返回 form 编码时回退 query 解析
	var jr struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
		ErrorDesc   string `json:"error_description"`
	}
	if json.Unmarshal(body, &jr) == nil && jr.AccessToken != "" {
		return jr.AccessToken, nil
	}
	if fv, e := url.ParseQuery(string(body)); e == nil && fv.Get("access_token") != "" {
		return fv.Get("access_token"), nil
	}
	if jr.Error != "" || resp.StatusCode >= 400 {
		desc := jr.ErrorDesc
		if desc == "" {
			desc = strings.TrimSpace(string(body))
		}
		if len(desc) > 200 {
			desc = desc[:200]
		}
		return "", fmt.Errorf("换取令牌失败(%d): %s", resp.StatusCode, desc)
	}
	return "", fmt.Errorf("授权服务器未返回 access_token")
}

// oauthUserInfo 提供商侧用户信息（唯一 ID + 显示名）。
type oauthUserInfo struct {
	Subject     string
	DisplayName string
}

func oauthStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch t := v.(type) {
			case string:
				if strings.TrimSpace(t) != "" {
					return strings.TrimSpace(t)
				}
			case json.Number: // UseNumber 解析：大数 ID（GitHub/Gitee）不受 float64 精度影响
				if strings.TrimSpace(string(t)) != "" {
					return strings.TrimSpace(string(t))
				}
			default:
				s := fmt.Sprintf("%v", t)
				if strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			}
		}
	}
	return ""
}

// oauthFetchUser 拉取提供商用户信息（标准 OIDC：Bearer 访问 UserInfo 端点，唯一标识 sub）。
func oauthFetchUser(p OAuthProvCfg, accessToken string) (oauthUserInfo, error) {
	req, err := http.NewRequest(http.MethodGet, p.UserInfoURL, nil)
	if err != nil {
		return oauthUserInfo{}, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	resp, err := oauthClient.Do(req)
	if err != nil {
		return oauthUserInfo{}, fmt.Errorf("获取用户信息失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return oauthUserInfo{}, err
	}
	if resp.StatusCode >= 400 {
		return oauthUserInfo{}, fmt.Errorf("获取用户信息失败(%d)", resp.StatusCode)
	}
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber() // 大数 ID 不受 float64 精度影响
	if err := dec.Decode(&m); err != nil {
		return oauthUserInfo{}, fmt.Errorf("用户信息解析失败: %w", err)
	}
	subField := strings.TrimSpace(p.SubField)
	if subField == "" {
		subField = "sub"
	}
	nameField := strings.TrimSpace(p.NameField)
	info := oauthUserInfo{Subject: oauthStr(m, subField)}
	if nameField != "" {
		info.DisplayName = oauthStr(m, nameField)
	}
	if info.DisplayName == "" {
		info.DisplayName = oauthStr(m, "preferred_username", "name", "email", "sub")
	}
	if info.Subject == "" {
		info.Subject = oauthStr(m, "sub", "id") // 字段映射配错时兜底
	}
	return info, nil
}

// ---- 会话创建 ----

// oauthLogin 按 web 会话标准建会话并写 Cookie（24h；与账密/扫码登录一致）。
func (s *Service) oauthLogin(c *gin.Context, u *core.User, ip string) error {
	token := randomToken(32)
	sess := core.Session{Token: token, UserID: u.ID, IP: ip, UA: c.Request.UserAgent(),
		Client: SessionClientWeb, ExpiresAt: time.Now().Add(24 * time.Hour)}
	if err := s.db.Create(&sess).Error; err != nil {
		return err
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name: CookieSession, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: 86400,
		Secure: s.secureCookies(),
	})
	return nil
}

// ---- 端点 ----

// oauthProviders GET /auth/oauth/providers（匿名，登录页渲染按钮用）：仅回已启用且配置完整的提供商。
func (s *Service) oauthProviders(c *gin.Context) {
	provs, secrets, _ := s.oauthLoadCfg()
	out := make([]gin.H, 0, len(provs))
	for _, p := range provs {
		if p.Enabled && p.ClientID != "" && secrets[p.ID] != "" {
			out = append(out, gin.H{"id": p.ID, "label": p.Label})
		}
	}
	core.OK(c, out)
}

// oauthStart GET /auth/oauth/:id/start（匿名）：302 到提供商授权页。
func (s *Service) oauthStart(c *gin.Context) {
	id := c.Param("id")
	provs, secrets, _ := s.oauthLoadCfg()
	p, ok := oauthByID(provs)[id]
	if !ok || !p.Enabled {
		oauthRedirectErr(c, "该第三方登录未启用")
		return
	}
	if p.ClientID == "" || secrets[id] == "" {
		oauthRedirectErr(c, "该第三方登录尚未配置完整（缺少 Client ID/Secret）")
		return
	}
	if !s.oau.allow("start:"+c.ClientIP(), 10, time.Minute) {
		oauthRedirectErr(c, "请求过于频繁，请稍后再试")
		return
	}
	st := &oauthStateRec{Key: randomToken(16), Provider: id, Mode: "login",
		IP: c.ClientIP(), ExpiresAt: time.Now().Add(oauthStateTTL)}
	// SEC-02：流程 Cookie 绑定发起浏览器——回调必须由同一浏览器完成，防止合法授权
	// 流程被跨浏览器消费形成登录 CSRF。
	st.Flow = randomToken(8)
	s.oau.put(st)
	s.oauthSetFlowCookie(c, st.Flow)
	authURL := s.oauthAuthURL(c, p, st.Key)
	if authURL == "" {
		oauthRedirectErr(c, "提供商授权地址配置无效")
		return
	}
	c.Redirect(http.StatusFound, authURL)
}

// oauthLink GET /auth/oauth/:id/link（需会话，viewer 禁用）：为当前用户发起绑定。
func (s *Service) oauthLink(c *gin.Context) {
	id := c.Param("id")
	provs, secrets, _ := s.oauthLoadCfg()
	p, ok := oauthByID(provs)[id]
	if !ok || !p.Enabled {
		oauthRedirectErr(c, "该第三方登录未启用")
		return
	}
	if p.ClientID == "" || secrets[id] == "" {
		oauthRedirectErr(c, "该第三方登录尚未配置完整（缺少 Client ID/Secret）")
		return
	}
	if !s.oau.allow("start:"+c.ClientIP(), 10, time.Minute) {
		oauthRedirectErr(c, "请求过于频繁，请稍后再试")
		return
	}
	st := &oauthStateRec{Key: randomToken(16), Provider: id, Mode: "link",
		UID: c.GetUint("uid"), IP: c.ClientIP(), ExpiresAt: time.Now().Add(oauthStateTTL)}
	// SEC-02：绑定发起浏览器 + 记录发起会话，回调时校验原会话仍然成立
	st.Flow = randomToken(8)
	st.Session = c.GetString("session")
	s.oau.put(st)
	s.oauthSetFlowCookie(c, st.Flow)
	c.Redirect(http.StatusFound, s.oauthAuthURL(c, p, st.Key))
}

// oauthSetFlowCookie 写短期 HttpOnly 流程 Cookie（SEC-02）：绑定 OAuth 流程与发起浏览器。
func (s *Service) oauthSetFlowCookie(c *gin.Context, flow string) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: oauthFlowCookie, Value: flow, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: 15 * 60, Secure: s.secureCookies(),
	})
}

// oauthCallback GET /auth/oauth/:id/callback（匿名）：提供商回调统一入口。
func (s *Service) oauthCallback(c *gin.Context) {
	id := c.Param("id")
	if e := c.Query("error"); e != "" {
		oauthRedirectErr(c, "第三方授权未完成: "+e)
		return
	}
	code := c.Query("code")
	st := s.oau.take(strings.TrimSpace(c.Query("state")))
	if st == nil || st.Provider != id {
		oauthRedirectErr(c, "授权状态无效或已过期，请重新发起登录")
		return
	}
	// SEC-02：流程必须由发起浏览器完成——核对流程 Cookie（缺失/不匹配均拒绝）
	if ck, cerr := c.Cookie(oauthFlowCookie); cerr != nil || subtle.ConstantTimeCompare([]byte(ck), []byte(st.Flow)) != 1 {
		oauthRedirectErr(c, "授权流程不属于当前浏览器，请重新发起登录")
		return
	}
	if code == "" {
		oauthRedirectErr(c, "回调缺少授权码，请重新发起登录")
		return
	}
	if !s.oau.allow("cb:"+c.ClientIP(), 20, time.Minute) {
		oauthRedirectErr(c, "请求过于频繁，请稍后再试")
		return
	}
	provs, secrets, g := s.oauthLoadCfg()
	p, ok := oauthByID(provs)[id]
	if !ok || !p.Enabled || secrets[id] == "" {
		oauthRedirectErr(c, "该第三方登录已被管理员停用")
		return
	}
	ip := c.ClientIP()
	accessToken, err := oauthExchangeToken(p, secrets[id], code, s.oauthRedirectURI(c, p))
	if err != nil {
		slog.Warn("OAuth 换取令牌失败", "provider", id, "ip", ip, "err", err)
		oauthRedirectErr(c, "第三方授权失败，请稍后重试")
		return
	}
	info, err := oauthFetchUser(p, accessToken)
	if err != nil || info.Subject == "" {
		slog.Warn("OAuth 获取用户信息失败", "provider", id, "ip", ip, "err", err)
		oauthRedirectErr(c, "获取第三方用户信息失败，请稍后重试")
		return
	}

	// link 模式：绑定到发起会话的用户
	if st.Mode == "link" {
		// SEC-02：原会话必须仍然成立——发起后注销/被踢出的会话不能继续完成绑定
		var scnt int64
		s.db.Model(&core.Session{}).Where("token = ? AND user_id = ? AND expires_at > ?",
			st.Session, st.UID, time.Now()).Count(&scnt)
		if scnt == 0 {
			oauthRedirectErr(c, "发起绑定的会话已失效，请重新登录后再绑定")
			return
		}
		var cnt int64
		s.db.Model(&core.OAuthIdentity{}).Where("provider = ? AND subject = ?", id, info.Subject).Count(&cnt)
		if cnt > 0 {
			oauthRedirectErr(c, "该第三方账号已被其他面板用户绑定")
			return
		}
		var u core.User
		if err := s.db.First(&u, st.UID).Error; err != nil || u.Disabled {
			oauthRedirectErr(c, "当前账号不可用，无法绑定")
			return
		}
		if err := s.db.Create(&core.OAuthIdentity{UserID: u.ID, Provider: id,
			Subject: info.Subject, Username: info.DisplayName}).Error; err != nil {
			oauthRedirectErr(c, "绑定保存失败")
			return
		}
		slog.Info("OAuth 绑定成功", "provider", id, "subject", info.Subject, "uid", u.ID, "ip", ip)
		c.Redirect(http.StatusFound, oauthBoundURL)
		return
	}

	// login 模式：已绑定 → 直接登录
	var ident core.OAuthIdentity
	err = s.db.Where("provider = ? AND subject = ?", id, info.Subject).First(&ident).Error
	if err == nil {
		var u core.User
		if err := s.db.First(&u, ident.UserID).Error; err != nil {
			oauthRedirectErr(c, "绑定的面板账号不存在，请联系管理员")
			return
		}
		if u.Disabled {
			oauthRedirectErr(c, "账号已被禁用，请联系管理员")
			return
		}
		if err := s.oauthLogin(c, &u, ip); err != nil {
			oauthRedirectErr(c, "创建会话失败")
			return
		}
		slog.Info("OAuth 登录成功", "provider", id, "username", u.Username, "role", u.Role, "ip", ip)
		c.Redirect(http.StatusFound, "/")
		return
	}

	// 自动注册开启 → 直接建号绑定登录
	if g.AutoRegister {
		u, err := s.oauthAutoRegister(info.DisplayName, g.AutoRole)
		if err != nil {
			oauthRedirectErr(c, err.Error())
			return
		}
		if err := s.db.Create(&core.OAuthIdentity{UserID: u.ID, Provider: id,
			Subject: info.Subject, Username: info.DisplayName}).Error; err != nil {
			oauthRedirectErr(c, "绑定保存失败")
			return
		}
		if err := s.oauthLogin(c, u, ip); err != nil {
			oauthRedirectErr(c, "创建会话失败")
			return
		}
		slog.Info("OAuth 自动注册并登录", "provider", id, "username", u.Username, "role", u.Role, "ip", ip)
		c.Redirect(http.StatusFound, "/")
		return
	}

	// 未绑定：签发一次性绑定票据，跳登录页绑定表单
	ticket := randomToken(16)
	s.oau.put(&oauthStateRec{Key: "ticket:" + ticket, Provider: id, Mode: "bind",
		Subject: info.Subject, UserName: info.DisplayName, IP: ip,
		Flow: st.Flow, ExpiresAt: time.Now().Add(oauthTicketTTL)})
	c.Redirect(http.StatusFound, fmt.Sprintf("/login?oauth_bind=%s&p=%s&u=%s",
		ticket, url.QueryEscape(id), url.QueryEscape(info.DisplayName)))
}

// oauthAutoRegister 创建自动注册账号：第三方显示名清洗为合法用户名，冲突加序号后缀；
// 无密码（仅 OAuth 登录，管理员可在用户管理重置密码）。
func (s *Service) oauthAutoRegister(display string, role string) (*core.User, error) {
	if !ValidRole(role) {
		role = string(RoleViewer)
	}
	// 显示名清洗为用户名规则：仅保留字母/数字/下划线，长短不符回退 oauth 前缀
	base := strings.ToLower(strings.TrimSpace(display))
	base = regexp.MustCompile(`[^a-z0-9_]+`).ReplaceAllString(base, "_")
	base = strings.Trim(base, "_")
	if !usernameRe.MatchString(base) {
		base = "oauth"
	}
	pick := func(cand string) string {
		for i := 0; i < 100; i++ {
			name := cand
			if i > 0 {
				name = fmt.Sprintf("%s_%d", cand, i+1)
			}
			var cnt int64
			s.db.Model(&core.User{}).Where("username = ?", name).Count(&cnt)
			if cnt == 0 {
				return name
			}
		}
		return ""
	}
	name := pick(base)
	if name == "" {
		return nil, fmt.Errorf("自动注册账号创建失败：用户名冲突")
	}
	u := &core.User{Username: name, Role: role}
	if err := s.db.Create(u).Error; err != nil {
		return nil, fmt.Errorf("自动注册账号创建失败")
	}
	return u, nil
}

// oauthBind POST /auth/oauth/bind（匿名）：凭绑定票据 + 面板账密完成第三方身份绑定并登录。
// 校验强度与账密登录完全一致（防爆破锁定、恒定时间比较、禁用检查、2FA 重放检测）。
func (s *Service) oauthBind(c *gin.Context) {
	var req struct {
		Ticket   string `binding:"required"`
		Username string `binding:"required"`
		Password string `binding:"required"`
		Code     string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	// 票据先 peek 不消费：账密/2FA 可能多轮校验（need_2fa → 重提交），最终落库前才 take 作废
	st := s.oau.peek("ticket:" + strings.TrimSpace(req.Ticket))
	if st == nil || st.Mode != "bind" {
		core.Err(c, 400, "绑定票据无效或已过期，请重新发起第三方登录")
		return
	}
	// SEC-02：绑定票据也绑定发起浏览器——跨浏览器提交票据拒绝
	if ck, cerr := c.Cookie(oauthFlowCookie); cerr != nil || subtle.ConstantTimeCompare([]byte(ck), []byte(st.Flow)) != 1 {
		core.Err(c, 400, "绑定流程不属于当前浏览器，请重新发起第三方登录")
		return
	}
	ip := c.ClientIP()
	if ok, wait := s.locked(ip, req.Username); ok {
		core.Err(c, 429, fmt.Sprintf("登录失败次数过多，请 %d 分钟后再试", int(wait.Minutes())+1))
		return
	}
	var u core.User
	if err := s.db.Where("username = ?", req.Username).First(&u).Error; err != nil {
		_ = bcrypt.CompareHashAndPassword([]byte(dummyHash), []byte(req.Password)) // 防时间差枚举用户名
		s.recordFail(ip, req.Username)
		slog.Warn("OAuth 绑定登录失败", "username", req.Username, "ip", ip)
		core.Err(c, 401, "用户名或密码错误")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(req.Password)) != nil {
		s.recordFail(ip, req.Username)
		slog.Warn("OAuth 绑定登录失败", "username", req.Username, "ip", ip)
		core.Err(c, 401, "用户名或密码错误")
		return
	}
	if u.Disabled {
		core.Err(c, 403, "账号已被禁用，请联系管理员")
		return
	}
	if u.TOTPSecret != "" {
		if req.Code == "" {
			core.OK(c, gin.H{"need_2fa": true, "provider": st.Provider, "user": st.UserName})
			return
		}
		step, ok := totpTimeStep(u.TOTPSecret, req.Code, time.Now())
		if !ok || s.totpReplayed(u.ID, step) {
			s.recordFail(ip, req.Username)
			core.Err(c, 401, "两因素验证码错误")
			return
		}
	}
	// 第三方身份可能已在其他窗口/超时前被绑定，落库前再查一次
	var cnt int64
	s.db.Model(&core.OAuthIdentity{}).Where("provider = ? AND subject = ?", st.Provider, st.Subject).Count(&cnt)
	if cnt > 0 {
		core.Err(c, 400, "该第三方账号已被绑定")
		return
	}
	// 全部校验通过：一次性消费票据（并发/重复提交在此处拦截）
	if st = s.oau.take("ticket:" + strings.TrimSpace(req.Ticket)); st == nil {
		core.Err(c, 400, "绑定票据无效或已被使用")
		return
	}
	if err := s.db.Create(&core.OAuthIdentity{UserID: u.ID, Provider: st.Provider,
		Subject: st.Subject, Username: st.UserName}).Error; err != nil {
		core.Err(c, 500, "绑定保存失败")
		return
	}
	s.clearFails(ip, req.Username)
	if err := s.oauthLogin(c, &u, ip); err != nil {
		core.Err(c, 500, "创建会话失败")
		return
	}
	slog.Info("OAuth 绑定登录成功", "provider", st.Provider, "username", u.Username, "role", u.Role, "ip", ip)
	core.OK(c, gin.H{"username": u.Username, "role": u.Role, "provider": st.Provider})
}

// oauthBinds GET /auth/oauth/binds（需会话）：当前用户的第三方绑定列表。
func (s *Service) oauthBinds(c *gin.Context) {
	uid := c.GetUint("uid")
	var rows []core.OAuthIdentity
	s.db.Where("user_id = ?", uid).Order("id").Find(&rows)
	provs, _, _ := s.oauthLoadCfg()
	byID := oauthByID(provs)
	out := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		label := r.Provider // 提供商可能已被删除：回退显示原始 id
		if p, ok := byID[r.Provider]; ok && p.Label != "" {
			label = p.Label
		}
		out = append(out, gin.H{"provider": r.Provider, "label": label, "username": r.Username})
	}
	core.OK(c, out)
}

// oauthUnbind POST /auth/oauth/unbind/:id（需会话）：解绑当前用户指定提供商的绑定。
func (s *Service) oauthUnbind(c *gin.Context) {
	uid := c.GetUint("uid")
	res := s.db.Where("user_id = ? AND provider = ?", uid, c.Param("id")).Delete(&core.OAuthIdentity{})
	if res.Error != nil {
		core.Err(c, 500, res.Error.Error())
		return
	}
	if res.RowsAffected == 0 {
		core.Err(c, 404, "未绑定该第三方账号")
		return
	}
	slog.Info("OAuth 解绑", "provider", c.Param("id"), "uid", uid, "ip", c.ClientIP())
	core.OK(c, gin.H{"ok": true})
}

// oauthCleanIdentities 删除用户时清理其绑定关系（users.go 删除流程调用）。
func (s *Service) oauthCleanIdentities(uid uint) {
	s.db.Where("user_id = ?", uid).Delete(&core.OAuthIdentity{})
}

// ---- 管理配置（仅 admin）----

// oauthGetConfig GET /auth/oauth/config：自定义提供商列表（secret 脱敏为 has_secret）与全局策略。
func (s *Service) oauthGetConfig(c *gin.Context) {
	provs, secrets, g := s.oauthLoadCfg()
	out := make([]gin.H, 0, len(provs))
	for _, p := range provs {
		out = append(out, gin.H{
			"id": p.ID, "label": p.Label, "enabled": p.Enabled,
			"client_id": p.ClientID, "has_secret": secrets[p.ID] != "",
			"scopes": p.Scopes, "auth_url": p.AuthURL, "token_url": p.TokenURL,
			"user_info_url": p.UserInfoURL, "sub_field": p.SubField,
			"name_field": p.NameField, "base_url": p.BaseURL,
		})
	}
	core.OK(c, gin.H{"providers": out, "global": g})
}

// oauthPutConfig PUT /auth/oauth/config：全量保存自定义提供商（前端增删改后整表回传）与全局策略。
// secrets[id] 为空 = 不修改已存密钥；非空 = 覆盖；"—" = 清除；列表中已删除的提供商其密钥一并清除。
func (s *Service) oauthPutConfig(c *gin.Context) {
	var req struct {
		Providers []OAuthProvCfg    `json:"providers"`
		Secrets   map[string]string `json:"secrets"`
		Global    oauthGlobals      `json:"global"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if req.Global.AutoRegister && !ValidRole(req.Global.AutoRole) && req.Global.AutoRole != "" {
		core.Err(c, 400, "自动注册默认角色非法（admin/operator/viewer）")
		return
	}
	if len(req.Providers) > oauthMaxProviders {
		core.Err(c, 400, fmt.Sprintf("最多配置 %d 个第三方登录提供商", oauthMaxProviders))
		return
	}
	existing, secrets, _ := s.oauthLoadCfg()
	existingByID := oauthByID(existing)
	seen := map[string]bool{}
	kept := make([]OAuthProvCfg, 0, len(req.Providers))
	for _, p := range req.Providers {
		p.ID = strings.TrimSpace(p.ID)
		if !oauthIDRe.MatchString(p.ID) {
			core.Err(c, 400, "提供商 ID 非法（2-32 位字母/数字/中划线）")
			return
		}
		if seen[p.ID] {
			core.Err(c, 400, "提供商 ID 重复: "+p.ID)
			return
		}
		seen[p.ID] = true
		if old, ok := existingByID[p.ID]; ok {
			// 保留字段为空时的既有值（前端只回传有改动的字段）
			if strings.TrimSpace(p.ClientID) == "" {
				p.ClientID = old.ClientID
			}
			if strings.TrimSpace(p.Scopes) == "" {
				p.Scopes = old.Scopes
			}
			if strings.TrimSpace(p.AuthURL) == "" {
				p.AuthURL = old.AuthURL
			}
			if strings.TrimSpace(p.TokenURL) == "" {
				p.TokenURL = old.TokenURL
			}
			if strings.TrimSpace(p.UserInfoURL) == "" {
				p.UserInfoURL = old.UserInfoURL
			}
			if strings.TrimSpace(p.SubField) == "" {
				p.SubField = old.SubField
			}
			if strings.TrimSpace(p.NameField) == "" {
				p.NameField = old.NameField
			}
			if strings.TrimSpace(p.Label) == "" {
				p.Label = old.Label
			}
		}
		if strings.TrimSpace(p.Label) == "" {
			p.Label = "自定义 OIDC"
		}
		if strings.TrimSpace(p.Scopes) == "" {
			p.Scopes = "openid profile email"
		}
		if strings.TrimSpace(p.SubField) == "" {
			p.SubField = "sub"
		}
		if strings.TrimSpace(p.NameField) == "" {
			p.NameField = "preferred_username"
		}
		if p.Enabled {
			if strings.TrimSpace(p.ClientID) == "" {
				core.Err(c, 400, p.Label+"：启用前需填写 Client ID")
				return
			}
			if secrets[p.ID] == "" && (req.Secrets == nil || strings.TrimSpace(req.Secrets[p.ID]) == "") {
				core.Err(c, 400, p.Label+"：启用前需填写 Client Secret")
				return
			}
			for k, v := range map[string]string{"授权地址": p.AuthURL, "令牌地址": p.TokenURL, "用户信息地址": p.UserInfoURL} {
				u, err := url.Parse(strings.TrimSpace(v))
				if err != nil || u.Scheme == "" || u.Host == "" {
					core.Err(c, 400, p.Label+"："+k+" 无效")
					return
				}
			}
		}
		kept = append(kept, p)
	}
	// 前端只回传有改动的 Secret；已被删除的提供商（不在 kept 中）其密钥一并清除
	for id, v := range req.Secrets {
		v = strings.TrimSpace(v)
		if v == "—" || v == "--" {
			delete(secrets, id)
			continue
		}
		if v != "" {
			secrets[id] = v
		}
	}
	for id := range secrets {
		if !seen[id] {
			delete(secrets, id)
		}
	}
	if req.Global.AutoRole == "" {
		req.Global.AutoRole = string(RoleViewer)
	}
	if err := s.oauthSaveProviders(kept); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if raw, err := json.Marshal(secrets); err == nil {
		if enc := oauthEncrypt(string(raw)); enc != "" {
			if err := core.SetSetting(s.db, core.KOAuthSecrets, enc); err != nil {
				core.Err(c, 500, err.Error())
				return
			}
		}
	}
	if raw, err := json.Marshal(req.Global); err == nil {
		_ = core.SetSetting(s.db, core.KOAuthGlobal, string(raw))
	}
	slog.Info("第三方登录（OAuth）配置已更新", "providers", len(kept), "by", c.GetString("user"))
	core.OK(c, gin.H{"ok": true})
}

// RegisterOAuthAdmin OAuth 管理路由（挂载于 admin 组）。
func (s *Service) RegisterOAuthAdmin(api gin.IRouter) {
	g := api.Group("/auth/oauth", s.RequireAdmin())
	g.GET("/config", s.oauthGetConfig)
	g.PUT("/config", s.oauthPutConfig)
}
