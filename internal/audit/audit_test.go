package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cnb.cool/hanyuxin/panel/internal/auth"
	"cnb.cool/hanyuxin/panel/internal/core"
	"github.com/gin-gonic/gin"
)

type trackedBody struct {
	io.Reader
	closed bool
}

func (b *trackedBody) Close() error { b.closed = true; return nil }

func TestMiddlewarePreservesLargeBodies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	m := New(nil, t.TempDir())
	m.clean = time.Now().Format(auditDateLayout + "-15") // 不启动后台清理，测试结束可立即删目录
	r := gin.New()
	r.Use(Middleware(m))
	r.POST("/api/files/save", func(c *gin.Context) {
		var payload struct {
			Content string `json:"content"`
		}
		if err := c.ShouldBindJSON(&payload); err != nil {
			t.Errorf("下游 JSON: %v", err)
			c.Status(400)
			return
		}
		c.String(200, payload.Content)
	})
	for _, n := range []int{8191, 8192, 8193, 65536} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			value := strings.Repeat("x", n-len(`{"content":""}`))
			raw := []byte(`{"content":"` + value + `"}`)
			body := &trackedBody{Reader: bytes.NewReader(raw)}
			req := httptest.NewRequest(http.MethodPost, "/api/files/save", body)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != 200 || w.Body.String() != value || !body.closed {
				t.Fatalf("长度/关闭错误: status=%d len=%d closed=%v", w.Code, w.Body.Len(), body.closed)
			}
		})
	}
}

func TestAuditRoutesSecretsAndRoles(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	db, err := core.OpenDB(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	m := New(db, dir)
	m.clean = time.Now().Format(auditDateLayout + "-15")
	r := gin.New()
	r.Use(Middleware(m))
	// 用真实角色中间件组装与生产一致的 api/admin 路由。
	r.Use(func(c *gin.Context) { c.Set("role", c.GetHeader("Test-Role")); c.Next() })
	api := r.Group("/api")
	svc := &auth.Service{}
	admin := api.Group("", svc.RequireAdmin())
	m.Register(api, admin)
	for _, path := range []string{"/auth/bind-login", "/auth/login", "/auth/oauth/config", "/nodes/ssh-install"} {
		api.POST(path, func(c *gin.Context) { _, _ = io.Copy(io.Discard, c.Request.Body); c.Status(200) })
	}
	secret := "SYNTHETIC_BIND_SECRET"
	payload := `{"username":"tester","bind_key":"` + secret + `","password":"SYNTHETIC_PASSWORD","nested":[{"private key":"SYNTHETIC_PRIVATE"}],"arbitrary":"SYNTHETIC_UNKNOWN"}`
	for _, path := range []string{"/auth/bind-login", "/auth/login", "/auth/oauth/config", "/nodes/ssh-install"} {
		req := httptest.NewRequest("POST", "/api"+path, strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
	logs, _ := filepath.Glob(filepath.Join(m.auditDir(), "*.log"))
	if len(logs) != 1 {
		t.Fatalf("logs=%v", logs)
	}
	raw, err := os.ReadFile(logs[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{secret, "SYNTHETIC_PASSWORD", "SYNTHETIC_PRIVATE"} {
		if bytes.Contains(raw, []byte(s)) {
			t.Fatalf("秘密落盘: %s", s)
		}
	}
	for _, e := range m.readAll() {
		if strings.HasPrefix(e.Path, "/api/auth/") && strings.Contains(e.Body, "SYNTHETIC_UNKNOWN") {
			t.Fatal("auth 未使用白名单")
		}
	}
	// 模拟升级前的日志；查询净化，不原地删改历史文件。
	history := auditEntry{Path: "/api/auth/bind-login", Body: payload, IP: "127.0.0.1"}
	b, _ := json.Marshal(history)
	f, err := os.OpenFile(logs[0], os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.Write(append(b, '\n'))
	f.Close()
	before, _ := os.ReadFile(logs[0])
	for _, role := range []string{"viewer", "operator", "admin"} {
		for _, path := range []string{"/audit/list", "/audit/export", "/terminal-logs"} {
			req := httptest.NewRequest("GET", "/api"+path, nil)
			req.Header.Set("Test-Role", role)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			want := 403
			if role == "admin" {
				want = 200
			}
			if w.Code != want {
				t.Fatalf("%s %s: %d %s", role, path, w.Code, w.Body.String())
			}
			for _, s := range []string{secret, "SYNTHETIC_PASSWORD", "SYNTHETIC_PRIVATE"} {
				if strings.Contains(w.Body.String(), s) {
					t.Fatalf("历史秘密被读出: %s", s)
				}
			}
		}
	}
	after, _ := os.ReadFile(logs[0])
	if !bytes.Equal(before, after) {
		t.Fatal("历史日志被修改")
	}
}

// B1：审计脱敏——敏感键（含嵌套 SSH 私钥/口令）必须打码，非 JSON/超限只记摘要。
func TestSanitizeBody(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    string // 期望包含的片段
		notWant string // 期望不包含的片段
	}{
		{
			name:    "顶层 password",
			in:      `{"username":"a","password":"p@ss"}`,
			want:    `"password":"******"`,
			notWant: "p@ss",
		},
		{
			name:    "嵌套 private_key/passphrase（SSH 安装请求体）",
			in:      `{"host":"1.2.3.4","auth":{"private_key":"-----BEGIN OPENSSH PRIVATE KEY-----","passphrase":"secret!"}}`,
			want:    `"auth":"******"`,
			notWant: "BEGIN OPENSSH",
		},
		{
			name:    "api_key / token / credential 等补充关键字",
			in:      `{"api_key":"k1","token":"t1","credential":"c1"}`,
			want:    `"token":"******"`,
			notWant: `"t1"`,
		},
		{
			name:    "非 JSON 只记长度与摘要",
			in:      "raw plain text body",
			want:    "<body 未落盘",
			notWant: "plain text body",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := sanitizeBody([]byte(tc.in))
			if !strings.Contains(out, tc.want) {
				t.Fatalf("期望包含 %q，实际 %q", tc.want, out)
			}
			if tc.notWant != "" && strings.Contains(out, tc.notWant) {
				t.Fatalf("不应包含敏感原文 %q，实际 %q", tc.notWant, out)
			}
		})
	}
}

// 超过 8KB 的 JSON 请求体不落原文。
func TestSanitizeBodyOversized(t *testing.T) {
	big := `{"password":"x","pad":"` + strings.Repeat("a", maxBodyCapture+10) + `"}`
	out := sanitizeBody([]byte(big))
	if strings.Contains(out, strings.Repeat("a", 100)) {
		t.Fatalf("超限请求体不应落原文，实际前 200 字节: %.200q", out)
	}
	if !strings.Contains(out, "<body 未落盘") {
		t.Fatalf("超限应记摘要，实际 %.100q", out)
	}
}

// SEC-01：改密路由 old/new 不命中通用敏感键规则，必须整条路由零秘密——
// 成功与失败分支都不落正文；历史已落盘记录在读取时经过同一净化。
func TestChangePasswordRouteSecretFree(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	m := New(nil, dir)
	m.clean = time.Now().Format(auditDateLayout + "-15")
	r := gin.New()
	r.Use(Middleware(m))
	r.POST("/api/setting/password", func(c *gin.Context) {
		var req struct {
			Old string `json:"old"`
			New string `json:"new"`
		}
		_ = c.ShouldBindJSON(&req)
		if req.Old == "SYNTHETIC_OLD_OK" { // 模拟成功分支
			c.Status(200)
			return
		}
		c.JSON(200, gin.H{"code": 400, "msg": "原密码错误"}) // 失败分支同样会产生审计
	})
	const oldPass, newPass = "SYNTHETIC_OLD_OK", "SYNTHETIC_NEW_SECRET"
	payload := `{"old":"` + oldPass + `","new":"` + newPass + `"}`
	for _, variant := range []string{payload, `{"Old":"` + oldPass + `","New":"` + newPass + `"}`, "not-json"} {
		req := httptest.NewRequest(http.MethodPost, "/api/setting/password", strings.NewReader(variant))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
	}
	logs, _ := filepath.Glob(filepath.Join(m.auditDir(), "*.log"))
	if len(logs) != 1 {
		t.Fatalf("logs=%v", logs)
	}
	raw, err := os.ReadFile(logs[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{oldPass, newPass, "not-json"} {
		if bytes.Contains(raw, []byte(s)) {
			t.Fatalf("改密路由正文落盘: %s", s)
		}
	}
	// 历史记录（模拟净化前已落盘的日志）读取时必须净化
	history := auditEntry{Path: "/api/setting/password", Body: payload, IP: "127.0.0.1"}
	b, _ := json.Marshal(history)
	f, err := os.OpenFile(logs[0], os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write(append(b, '\n'))
	f.Close()
	for _, e := range m.readAll() {
		if e.Path == "/api/setting/password" && strings.Contains(e.Body, oldPass) {
			t.Fatal("历史改密记录读取时未净化")
		}
	}
	// 其他业务路由不受影响：old/new 键名在非秘密路由仍按原规则记录
	if out := sanitizeRequestBody("/api/other", []byte(`{"old":"v1","new":"v2"}`)); !strings.Contains(out, "v1") {
		t.Fatalf("非秘密路由的 old/new 不应被误屏蔽，实际 %q", out)
	}
}

// 敏感键递归匹配应覆盖 SSH 安装的实际字段名。
func TestSensitiveKeys(t *testing.T) {
	for _, k := range []string{"password", "PASSPHRASE", "private_key", "privateKey", "secret", "token", "api-key", "apiKey", "credential", "auth"} {
		if !sensitiveKeys.MatchString(k) {
			t.Fatalf("键 %q 应被识别为敏感", k)
		}
	}
	for _, k := range []string{"username", "host", "port", "mode"} {
		if sensitiveKeys.MatchString(k) {
			t.Fatalf("键 %q 不应被误判为敏感", k)
		}
	}
}
