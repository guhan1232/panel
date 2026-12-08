// apitoken.go —— 开放 API Token 记录与权限（scope）校验。
// KApiToken 存 JSON 记录：{"token_hash":"<sha256hex>","mode":"full|custom","scopes":[...],"readonly":bool}
// B6：令牌只保存 SHA-256，明文仅在生成时展示一次；旧格式（明文 token 字段 / 纯 hex 字符串）
// 兼容读取（内存中即时哈希比较），权限更新等下次保存时自动升级为哈希存储。
package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// APITokenRec Token 记录。
type APITokenRec struct {
	Token     string   `json:"token,omitempty"`      // 旧格式明文（仅兼容读取；新记录恒为空）
	TokenHash string   `json:"token_hash,omitempty"` // SHA-256 hex（新格式唯一存储形式）
	Mode      string   `json:"mode"`                 // full（全部权限）| custom（按 scopes）
	Scopes    []string `json:"scopes"`               // mode=custom 时生效的模块清单
	ReadOnly  bool     `json:"readonly"`             // 仅允许 GET/HEAD（对所有已授权模块）
}

// hashToken 令牌 SHA-256 hex（存储形式；校验时对传入值取哈希后恒定时间比较）。
func hashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

// scopePrefixes 模块 scope → API 路径前缀（path 以 /api/ 开头）。
var scopePrefixes = []struct {
	Scope string
	List  []string
}{
	{"status", []string{"/api/dashboard"}},
	{"sites", []string{"/api/sites"}},
	{"runtimes", []string{"/api/runtimes"}},
	{"nodes", []string{"/api/nodes"}},
	{"certs", []string{"/api/certs"}},
	{"firewall", []string{"/api/firewall"}},
	{"dbmgr", []string{"/api/dbmgr"}},
	{"apps", []string{"/api/apps"}},
	{"tasks", []string{"/api/tasks"}},
	{"files", []string{"/api/files"}},
	{"term", []string{"/api/ws/terminal", "/api/ws/ssh", "/api/term", "/api/terminal-logs"}},
	{"proc", []string{"/api/proc"}},
	{"notify", []string{"/api/notify"}},
	{"alerts", []string{"/api/alerts"}},
	{"audit", []string{"/api/audit"}},
	{"s3", []string{"/api/s3"}},
	{"dns", []string{"/api/dns"}}, // G4：补齐 docs/API.md 已记载的 dns 范围
	{"setting", []string{"/api/setting", "/api/users"}},
	{"auth", []string{"/api/auth/me", "/api/auth/logout", "/api/auth/sessions", "/api/sessions"}},
	{"mcp", []string{"/api/mcp"}},
	{"vulnscan", []string{"/api/vulnscan"}},
}

// ScopesKnown 全部可用 scope（前端权限编辑用）。
var ScopesKnown = func() []string {
	out := []string{}
	for _, s := range scopePrefixes {
		out = append(out, s.Scope)
	}
	return out
}()

// parseTokenRecord 解析 KApiToken 存储值（哈希记录 / 旧明文 JSON / 纯 hex 兼容）。
func parseTokenRecord(raw string) *APITokenRec {
	if raw == "" {
		return nil
	}
	rec := &APITokenRec{}
	if err := json.Unmarshal([]byte(raw), rec); err == nil && (rec.Token != "" || rec.TokenHash != "") {
		if rec.Mode != "custom" {
			rec.Mode = "full"
			rec.Scopes = nil
		}
		if rec.TokenHash == "" && rec.Token != "" {
			rec.TokenHash = hashToken(rec.Token) // 旧明文：即时哈希用于校验，下次保存落库升级
		}
		return rec
	}
	return &APITokenRec{Token: raw, TokenHash: hashToken(raw), Mode: "full"} // 旧格式兼容
}

// prepareForStore 保存前把明文 Token 转为哈希（B6：令牌原文不落库）。
func prepareForStore(rec *APITokenRec) *APITokenRec {
	out := *rec
	if out.Token != "" {
		out.TokenHash = hashToken(out.Token)
		out.Token = ""
	}
	return &out
}

// SaveTokenRecord 写回 Token 记录（明文自动转哈希）。
func SaveTokenRecord(db *gorm.DB, rec *APITokenRec) error {
	b, err := json.Marshal(prepareForStore(rec))
	if err != nil {
		return err
	}
	return core.SetSetting(db, core.KApiToken, string(b))
}

// APITokenRec 读取当前 Token 记录（无 Token 返回 nil）。
func (s *Service) APITokenRec() *APITokenRec {
	return parseTokenRecord(core.GetSetting(s.db, core.KApiToken))
}

// apiTokenMatch 请求携带的 Token 是否与记录一致（恒定时间比较；哈希存储优先）。
func (s *Service) apiTokenMatch(c *gin.Context, rec *APITokenRec) bool {
	t := apiTokenFrom(c)
	return t != "" && tokenMatchValue(t, rec)
}

// tokenMatchValue 校验令牌：对传入值取 SHA-256 与存储哈希恒定时间比较；
// 无哈希的旧明文记录退回原文比较。
func tokenMatchValue(t string, rec *APITokenRec) bool {
	if rec.TokenHash != "" {
		return subtle.ConstantTimeCompare([]byte(hashToken(t)), []byte(rec.TokenHash)) == 1
	}
	if rec.Token != "" {
		return subtle.ConstantTimeCompare([]byte(t), []byte(rec.Token)) == 1
	}
	return false
}

// APITokenValid 请求携带有效 Token（入口豁免判断用，不含 scope）。
func (s *Service) APITokenValid(c *gin.Context) bool {
	if rec := s.APITokenRec(); rec != nil && s.apiTokenMatch(c, rec) {
		return true
	}
	if rec := s.MCPTokenRec(); rec != nil && s.apiTokenMatch(c, rec) {
		return true
	}
	return false
}

// apiTokenDenied 判断该请求是否被 Token 权限拒绝（rec 已验证一致）。
// apiTokenDenied 开放 API Token 的权限判断（rec 已验证一致）。
// 分家规则：不可调用 MCP 端点（MCP 专属 Token），也不可管理自身。
func (s *Service) apiTokenDenied(c *gin.Context, rec *APITokenRec) bool {
	path := c.Request.URL.Path
	if path == "/api/setting/api-token" || path == "/api/mcp" || strings.HasPrefix(path, "/api/mcp/") {
		return true
	}
	return tokenPermDenied(c, rec)
}

// mcpTokenDenied MCP Token 的权限判断（scope 规则与 API Token 一致；管理端点恒拒）。
func (s *Service) mcpTokenDenied(c *gin.Context, rec *APITokenRec) bool {
	if c.Request.URL.Path == "/api/mcp/token" {
		return true
	}
	return tokenPermDenied(c, rec)
}

// 交互式 WebSocket 是执行能力，GET 握手不代表只读。
func executionPath(path string) bool {
	for _, p := range []string{"/api/ws/terminal", "/api/ws/ssh", "/api/ws/docker-exec", "/api/ws/nodeterm", "/api/ws/virt"} {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}

// RequireExecution 在升级连接之前核对角色与凭据能力，不能只依赖 GET 的角色放行。
func RequireExecution() gin.HandlerFunc {
	return func(c *gin.Context) {
		role := Role(c.GetString("role"))
		if (role != RoleAdmin && role != RoleOperator) || c.GetBool("token_readonly") {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": 403, "msg": "当前凭据不具备终端执行权限"})
			return
		}
		c.Next()
	}
}

// tokenPermDenied 首先检查实际能力，再检查 scope。
func tokenPermDenied(c *gin.Context, rec *APITokenRec) bool {
	if rec.ReadOnly {
		if executionPath(c.Request.URL.Path) {
			return true
		}
		// SEC-14：MCP JSON-RPC 协议入口全方法 POST（initialize/tools/list 等查询
		// 同走 POST）——传输层不等于业务写操作，放行只读主体进入 dispatch；
		// 写类工具经 execTool 回环透传 Token 走本函数二次授权拦截，交互式
		// WebSocket 的执行保护（executionPath）不受影响。
		if !(c.Request.URL.Path == "/api/mcp" && c.Request.Method == http.MethodPost) {
			switch c.Request.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
			default:
				return true
			}
		}
	}
	if rec.Mode == "full" {
		return false
	}
	path := c.Request.URL.Path
	for _, sp := range scopePrefixes {
		if !containsScope(rec.Scopes, sp.Scope) {
			continue
		}
		for _, p := range sp.List {
			if path == p || strings.HasPrefix(path, p+"/") || strings.HasPrefix(path, p+"?") {
				return false
			}
		}
	}
	return true
}

func containsScope(scopes []string, s string) bool {
	for _, v := range scopes {
		if v == s {
			return true
		}
	}
	return false
}

// APIPerm 返回该请求的 Token 权限记录；第二个值 false 表示非 Token 调用
// （浏览器会话，MCP 工具全量放行）。
func (s *Service) APIPerm(c *gin.Context) (*APITokenRec, bool) {
	rec := s.APITokenRec()
	if rec == nil || !s.apiTokenMatch(c, rec) {
		return nil, false
	}
	return rec, true
}

// MCPTokenPerm 返回该请求的 MCP Token 权限记录；第二个值 false 表示非 MCP Token 调用。
func (s *Service) MCPTokenPerm(c *gin.Context) (*APITokenRec, bool) {
	rec := s.MCPTokenRec()
	if rec == nil || !s.apiTokenMatch(c, rec) {
		return nil, false
	}
	return rec, true
}

// isLoopback 请求是否来自本机回环（MCP 工具执行经进程内回环 HTTP 调用面板 API）。
func isLoopback(c *gin.Context) bool {
	addr := c.Request.RemoteAddr
	if i := strings.LastIndex(addr, ":"); i > 0 {
		addr = strings.Trim(addr[:i], "[]")
	}
	return addr == "127.0.0.1" || addr == "::1"
}

// MCPTokenRec 读取 MCP Server 专用 Token 记录（与开放 API Token 相互独立）。
func (s *Service) MCPTokenRec() *APITokenRec {
	return parseTokenRecord(core.GetSetting(s.db, core.KMcpToken))
}

// SaveMCPTokenRecord 写回 MCP Token 记录（明文自动转哈希）。
func SaveMCPTokenRecord(db *gorm.DB, rec *APITokenRec) error {
	b, err := json.Marshal(prepareForStore(rec))
	if err != nil {
		return err
	}
	return core.SetSetting(db, core.KMcpToken, string(b))
}

// MCPTokenRecOf 读取 MCP Token 记录（包级，供无 authSvc 的模块使用）。
func MCPTokenRecOf(db *gorm.DB) *APITokenRec {
	return parseTokenRecord(core.GetSetting(db, core.KMcpToken))
}

// APITokenRecOf 读取开放 API Token 记录（包级，供无 authSvc 的模块使用）。
func APITokenRecOf(db *gorm.DB) *APITokenRec {
	return parseTokenRecord(core.GetSetting(db, core.KApiToken))
}

// TokenMatch 请求携带的 Token 是否与记录一致（包级，恒定时间比较；哈希存储优先）。
func TokenMatch(c *gin.Context, rec *APITokenRec) bool {
	t := apiTokenFrom(c)
	return t != "" && tokenMatchValue(t, rec)
}

// PermInput 权限配置输入（开放 API Token 与 MCP Token 共用校验规则）。
type PermInput struct {
	Mode     string   `json:"mode"`
	Scopes   []string `json:"scopes"`
	ReadOnly bool     `json:"readonly"`
}

// BuildPerm 校验并归一化权限配置。
func BuildPerm(p *PermInput) (*APITokenRec, error) {
	rec := &APITokenRec{Mode: p.Mode, Scopes: p.Scopes, ReadOnly: p.ReadOnly}
	if rec.Mode == "" {
		rec.Mode = "full"
	}
	if rec.Mode != "full" && rec.Mode != "custom" {
		return nil, fmt.Errorf("mode 仅支持 full / custom")
	}
	if rec.Mode == "full" {
		rec.Scopes = nil
		// SEC-14：full（完整模块范围）与只读能力正交——用户显式勾选只读时保留，
		// 不再静默放宽为可写（原实现强制 ReadOnly=false，「接受限制输入→悄悄扩大
		// 权限→提示成功」）。full+readonly = 全部模块的读取权限，写请求仍由
		// tokenPermDenied 拦截。
		return rec, nil
	}
	known := map[string]bool{}
	for _, s := range ScopesKnown {
		known[s] = true
	}
	for _, s := range rec.Scopes {
		if !known[s] {
			return nil, fmt.Errorf("未知模块 scope: %s", s)
		}
	}
	return rec, nil
}
