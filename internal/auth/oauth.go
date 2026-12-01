// oauth.go —— 第三方 OAuth 客户端登录（授权码流程）：GitHub / Gitee / Google / 自定义 OIDC。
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
	oauthStateTTL    = 10 * time.Minute  // 授权流程 state 有效期
	oauthTicketTTL   = 5 * time.Minute   // 未绑定身份的绑定票据有效期
	oauthHTTPTimeout = 15 * time.Second  // 对提供商的出站请求超时
	oauthBoundURL    = "/setting?oauth_bound=1" // link 成功后的回跳（设置页）
)

// OAuthProvCfg 单个 OAuth 提供商配置。
// 内置 github / gitee / google 三个预设（URL 与字段已填好），oidc 为自定义通用提供商。
type OAuthProvCfg struct {
	ID       string `json:"id"`        // github | gitee | google | oidc
	Label    string `json:"label"`     // 登录页按钮显示名
	Enabled  bool   `json:"enabled"`
	ClientID string `json:"client_id"`
	Scopes   string `json:"scopes"` // 空 = 提供商默认值

	// 自定义 OIDC / 覆盖预设端点（自定义 OIDC 必填）。
	AuthURL     string `json:"auth_url"`
	TokenURL    string `json:"token_url"`
	UserInfoURL string `json:"user_info_url"`

	// 用户信息字段映射（oidc 用；github/gitee/google 已有合理默认）。
	SubField  string `json:"sub_field"`  // 唯一 ID 字段（默认 sub，github/gitee 为 id）
	NameField string `json:"name_field"` // 显示名字段（默认依次回退 preferred_username/login/name/email）

	BaseURL string `json:"base_url"` // 回调地址覆盖（反代后公网域名与面板对外地址不一致时填）
}

// oauthGlobals 全局策略（Setting oauth_global_json）。
type oauthGlobals struct {
	AutoRegister bool   `json:"auto_register"` // 首次 OAuth 登录自动创建账号（默认关）
	AutoRole     string `json:"auto_role"`     // 自动注册的账号角色（默认 viewer）
}

// oauthPresets 内置提供商预设（URL/字段/默认 scope；未持久化时 GET config 返回此默认）。
var oauthPresets = map[string]OAuthProvCfg{
	"github": {ID: "github", Label: "GitHub", AuthURL: "https://github.com/login/oauth/authorize",
		TokenURL: "https://github.com/login/oauth/access_token", UserInfoURL: "https://api.github.com/user",
		Scopes: "read:user", SubField: "id", NameField: "login"},
	"gitee": {ID: "gitee", Label: "Gitee", AuthURL: "https://gitee.com/oauth/authorize",
		TokenURL: "https://gitee.com/oauth/token", UserInfoURL: "https://gitee.com/api/v5/user",
		Scopes: "user_info", SubField: "id", NameField: "login"},
	"google": {ID: "google", Label: "Google", AuthURL: "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL: "https://oauth2.googleapis.com/token", UserInfoURL: "https://openidconnect.googleapis.com/v1/userinfo",
		Scopes: "openid email profile", SubField: "sub", NameField: "email"},
	"oidc": {ID: "oidc", Label: "自定义 OIDC", Scopes: "openid profile email",
		SubField: "sub", NameField: "preferred_username"},
}

var oauthPresetOrder = []string{"github", "gitee", "google", "oidc"}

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

// oauthLoadCfg 读取全部 OAuth 配置：提供商（明文 JSON，缺失时回预置默认）、
// client_secret（AES-GCM 密文 JSON）、全局策略。
func (s *Service) oauthLoadCfg() (map[string]OAuthProvCfg, map[string]string, oauthGlobals) {
	provs := map[string]OAuthProvCfg{}
	for id, p := range oauthPresets {
		provs[id] = p
	}
	if raw := core.GetSetting(s.db, core.KOAuthProviders); raw != "" {
		var saved []OAuthProvCfg
		if json.Unmarshal([]byte(raw), &saved) == nil {
			for _, p := range saved {
				if _, ok := oauthPresets[p.ID]; ok {
					provs[p.ID] = p
				}
			}
		}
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

func (s *Service) oauthSaveProviders(provs map[string]OAuthProvCfg) error {
	arr := make([]OAuthProvCfg, 0, len(oauthPresetOrder))
	for _, id := range oauthPresetOrder {
		arr = append(arr, provs[id])
	}
	raw, _ := json.Marshal(arr)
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

// oauthAuthURL 构造授权页地址。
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
	if p.ID == "google" {
		q.Set("access_type", "online")
		q.Set("prompt", "select_account") // 多 Google 账号时允许选择，避免静默复用上次登录
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func oauthRedirectErr(c *gin.Context, msg string) {
	c.Redirect(http.StatusFound, "/login?oauth_err="+url.QueryEscape(msg))
}

// ---- 提供商交互 ----

var oauthClient = &http.Client{Timeout: oauthHTTPTimeout}

// oauthExchangeToken 用授权码换 access_token。
// GitHub：POST + Accept: application/json；Gitee：官方文档为 GET query 参数；
// Google / 自定义 OIDC：标准 form POST（grant_type=authorization_code）。
func oauthExchangeToken(p OAuthProvCfg, secret, code, redirectURI string) (string, error) {
	var req *http.Request
	var err error
	switch p.ID {
	case "gitee":
		u := p.TokenURL + "?" + url.Values{
			"grant_type":   {"authorization_code"},
			"code":         {code},
			"client_id":    {p.ClientID},
			"client_secret": {secret},
			"redirect_uri": {redirectURI},
		}.Encode()
		req, err = http.NewRequest(http.MethodGet, u, nil)
	case "github":
		form := url.Values{
			"client_id":     {p.ClientID},
			"client_secret": {secret},
			"code":          {code},
			"redirect_uri":  {redirectURI},
		}
		req, err = http.NewRequest(http.MethodPost, p.TokenURL, strings.NewReader(form.Encode()))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Accept", "application/json") // GitHub 缺省返回 form 编码，强制 JSON
		}
	default:
		form := url.Values{
			"grant_type":    {"authorization_code"},
			"code":          {code},
			"client_id":     {p.ClientID},
			"client_secret": {secret},
			"redirect_uri":  {redirectURI},
		}
		req, err = http.NewRequest(http.MethodPost, p.TokenURL, strings.NewReader(form.Encode()))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Accept", "application/json")
		}
	}
	if err != nil {
		return "", err
	}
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

// oauthFetchUser 拉取提供商用户信息。
// GitHub/Gitee 的 v4 生态用 id 做唯一标识；标准 OIDC（Google/自定义）用 sub。
func oauthFetchUser(p OAuthProvCfg, accessToken string) (oauthUserInfo, error) {
	var req *http.Request
	var err error
	switch p.ID {
	case "github":
		req, err = http.NewRequest(http.MethodGet, p.UserInfoURL, nil)
		if err == nil {
			req.Header.Set("Accept", "application/vnd.github+json")
			// GitHub API 强制要求 User-Agent
			req.Header.Set("User-Agent", "hanyuxin-panel")
			req.Header.Set("Authorization", "Bearer "+accessToken)
		}
	case "gitee":
		sep := "?"
		if strings.Contains(p.UserInfoURL, "?") {
			sep = "&"
		}
		u := p.UserInfoURL + sep + "access_token=" + url.QueryEscape(accessToken)
		req, err = http.NewRequest(http.MethodGet, u, nil)
	default:
		req, err = http.NewRequest(http.MethodGet, p.UserInfoURL, nil)
		if err == nil {
			req.Header.Set("Authorization", "Bearer "+accessToken)
		}
	}
	if err != nil {
		return oauthUserInfo{}, err
	}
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
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return oauthUserInfo{}, fmt.Errorf("用户信息解析失败: %w", err)
	}
	subField := strings.TrimSpace(p.SubField)
	if subField == "" {
		subField = "sub"
		if p.ID == "github" || p.ID == "gitee" {
			subField = "id"
		}
	}
	nameField := strings.TrimSpace(p.NameField)
	info := oauthUserInfo{Subject: oauthStr(m, subField)}
	if nameField != "" {
		info.DisplayName = oauthStr(m, nameField)
	}
	if info.DisplayName == "" {
		info.DisplayName = oauthStr(m, "preferred_username", "login", "name", "email", "sub")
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
	out := make([]gin.H, 0, len(oauthPresetOrder))
	for _, id := range oauthPresetOrder {
		p := provs[id]
		if p.Enabled && p.ClientID != "" && secrets[id] != "" {
			out = append(out, gin.H{"id": p.ID, "label": p.Label})
		}
	}
	core.OK(c, out)
}

// oauthStart GET /auth/oauth/:id/start（匿名）：302 到提供商授权页。
func (s *Service) oauthStart(c *gin.Context) {
	id := c.Param("id")
	provs, secrets, _ := s.oauthLoadCfg()
	p, ok := provs[id]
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
	s.oau.put(st)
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
	p, ok := provs[id]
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
	s.oau.put(st)
	c.Redirect(http.StatusFound, s.oauthAuthURL(c, p, st.Key))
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
	if code == "" {
		oauthRedirectErr(c, "回调缺少授权码，请重新发起登录")
		return
	}
	if !s.oau.allow("cb:"+c.ClientIP(), 20, time.Minute) {
		oauthRedirectErr(c, "请求过于频繁，请稍后再试")
		return
	}
	provs, secrets, g := s.oauthLoadCfg()
	p, ok := provs[id]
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
		Subject: info.Subject, UserName: info.DisplayName, IP: ip, ExpiresAt: time.Now().Add(oauthTicketTTL)})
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
	out := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		label := r.Provider
		if p, ok := oauthPresets[r.Provider]; ok {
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

// oauthGetConfig GET /auth/oauth/config：提供商配置（secret 脱敏为 has_secret）与全局策略。
func (s *Service) oauthGetConfig(c *gin.Context) {
	provs, secrets, g := s.oauthLoadCfg()
	out := make([]gin.H, 0, len(oauthPresetOrder))
	for _, id := range oauthPresetOrder {
		p := provs[id]
		out = append(out, gin.H{
			"id": p.ID, "label": p.Label, "enabled": p.Enabled,
			"client_id": p.ClientID, "has_secret": secrets[id] != "",
			"scopes": p.Scopes, "auth_url": p.AuthURL, "token_url": p.TokenURL,
			"user_info_url": p.UserInfoURL, "sub_field": p.SubField,
			"name_field": p.NameField, "base_url": p.BaseURL,
		})
	}
	core.OK(c, gin.H{"providers": out, "global": g})
}

// oauthPutConfig PUT /auth/oauth/config：保存提供商与全局策略。
// secrets[id] 为空 = 不修改已存密钥；非空 = 覆盖；"—" = 清除。
func (s *Service) oauthPutConfig(c *gin.Context) {
	var req struct {
		Providers []OAuthProvCfg   `json:"providers"`
		Secrets   map[string]string `json:"secrets"`
		Global    oauthGlobals     `json:"global"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	provs, secrets, _ := s.oauthLoadCfg()
	if req.Global.AutoRegister && !ValidRole(req.Global.AutoRole) && req.Global.AutoRole != "" {
		core.Err(c, 400, "自动注册默认角色非法（admin/operator/viewer）")
		return
	}
	for _, p := range req.Providers {
		if _, ok := oauthPresets[p.ID]; !ok {
			core.Err(c, 400, "未知提供商: "+p.ID)
			return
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
			if p.ID == "oidc" {
				for k, v := range map[string]string{"授权地址": p.AuthURL, "令牌地址": p.TokenURL, "用户信息地址": p.UserInfoURL} {
					u, err := url.Parse(strings.TrimSpace(v))
					if err != nil || u.Scheme == "" || u.Host == "" {
						core.Err(c, 400, "自定义 OIDC："+k+" 无效")
						return
					}
				}
			}
		}
		// 保留字段为空时的既有值（前端只回传有改动的字段）
		if strings.TrimSpace(p.ClientID) == "" {
			p.ClientID = provs[p.ID].ClientID
		}
		if strings.TrimSpace(p.Scopes) == "" {
			p.Scopes = provs[p.ID].Scopes
		}
		if strings.TrimSpace(p.AuthURL) == "" {
			p.AuthURL = provs[p.ID].AuthURL
		}
		if strings.TrimSpace(p.TokenURL) == "" {
			p.TokenURL = provs[p.ID].TokenURL
		}
		if strings.TrimSpace(p.UserInfoURL) == "" {
			p.UserInfoURL = provs[p.ID].UserInfoURL
		}
		if strings.TrimSpace(p.SubField) == "" {
			p.SubField = provs[p.ID].SubField
		}
		if strings.TrimSpace(p.NameField) == "" {
			p.NameField = provs[p.ID].NameField
		}
		if strings.TrimSpace(p.Label) == "" {
			p.Label = provs[p.ID].Label
		}
		provs[p.ID] = p
	}
	for id, v := range req.Secrets {
		if _, ok := oauthPresets[id]; !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if v == "—" || v == "--" {
			delete(secrets, id)
			continue
		}
		if v != "" {
			secrets[id] = v
		}
	}
	if req.Global.AutoRole == "" {
		req.Global.AutoRole = string(RoleViewer)
	}
	if err := s.oauthSaveProviders(provs); err != nil {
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
	slog.Info("第三方登录（OAuth）配置已更新", "by", c.GetString("user"))
	core.OK(c, gin.H{"ok": true})
}

// RegisterOAuthAdmin OAuth 管理路由（挂载于 admin 组）。
func (s *Service) RegisterOAuthAdmin(api gin.IRouter) {
	g := api.Group("/auth/oauth", s.RequireAdmin())
	g.GET("/config", s.oauthGetConfig)
	g.PUT("/config", s.oauthPutConfig)
}
