package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
)

func sameOriginRouter(s *Service) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(s.SameOriginGuard())
	r.POST("/api/x", func(c *gin.Context) { core.OK(c, gin.H{"ok": true}) })
	r.GET("/api/x", func(c *gin.Context) { core.OK(c, gin.H{"ok": true}) })
	return r
}

// core.Err 契约：HTTP 恒 200，业务码在 body（403=跨站拒绝）。
func forbidden(w *httptest.ResponseRecorder) bool {
	var resp struct {
		Code int `json:"code"`
	}
	return json.Unmarshal(w.Body.Bytes(), &resp) == nil && resp.Code == http.StatusForbidden
}

// 防跨站（三形态）：Origin 与请求 Host 同站即放行——域名/HTTP/HTTPS 均以
// Host 头为基准比对；跨站 403；Origin 缺失（非浏览器客户端）放行；
// Referer 兜底校验；「null」origin（沙箱）一律拒绝。
func TestSameOriginGuard(t *testing.T) {
	s := &Service{}
	r := sameOriginRouter(s)

	// reqHost 通过 req.Host 字段设置（http.Request 的 Host 头由该字段承载）
	post := func(reqHost, origin, referer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/x", nil)
		req.Host = reqHost
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if referer != "" {
			req.Header.Set("Referer", referer)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 同站（HTTPS IP:端口）放行
	if w := post("1.2.3.4:27958", "https://1.2.3.4:27958", ""); w.Code != 200 {
		t.Fatalf("同站 HTTPS 放行失败: %d %s", w.Code, w.Body.String())
	}
	// 同站（HTTP 域名）放行
	if w := post("panel.example.com", "http://panel.example.com", ""); w.Code != 200 {
		t.Fatalf("同站 HTTP 域名放行失败: %d %s", w.Code, w.Body.String())
	}
	// 跨站（不同 host）拒绝
	if w := post("1.2.3.4:27958", "https://evil.example.com", ""); !forbidden(w) {
		t.Fatalf("跨站 Origin 应 403: %d %s", w.Code, w.Body.String())
	}
	// 同端口不同 host 仍拒绝（host 不一致即跨站）
	if w := post("1.2.3.4:27958", "https://panel.example.com:27958", ""); !forbidden(w) {
		t.Fatalf("不同 host 同端口应 403: %d", w.Code)
	}
	// 「null」origin（沙箱页面）拒绝
	if w := post("1.2.3.4:27958", "null", ""); !forbidden(w) {
		t.Fatalf("null origin 应 403: %d", w.Code)
	}
	// Origin 缺失 + Referer 同站放行
	if w := post("1.2.3.4:27958", "", "https://1.2.3.4:27958/s/02b93ca4"); w.Code != 200 {
		t.Fatalf("同站 Referer 放行失败: %d %s", w.Code, w.Body.String())
	}
	// Origin 缺失 + Referer 跨站拒绝
	if w := post("1.2.3.4:27958", "", "https://evil.example.com/"); !forbidden(w) {
		t.Fatalf("跨站 Referer 应 403: %d", w.Code)
	}
	// Origin/Referer 都缺失（APP/curl）放行
	if w := post("1.2.3.4:27958", "", ""); w.Code != 200 {
		t.Fatalf("无 Origin/Referer（非浏览器客户端）应放行: %d %s", w.Code, w.Body.String())
	}
	// 大小写不敏感比对（scheme/host 大小写差异不误判）
	if w := post("1.2.3.4:27958", "HTTPS://1.2.3.4:27958", ""); w.Code != 200 {
		t.Fatalf("Origin scheme 大小写应不敏感: %d", w.Code)
	}
	// GET 读请求不受校验影响（跨站 Origin 也放行——读操作无 CSRF 写入风险）
	req := httptest.NewRequest(http.MethodGet, "/api/x", nil)
	req.Host = "1.2.3.4:27958"
	req.Header.Set("Origin", "https://evil.example.com")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("GET 读请求不应被跨站校验拦截: %d", w.Code)
	}
	// 错误文案可诊断
	w = post("1.2.3.4:27958", "https://evil.example.com", "")
	if !strings.Contains(w.Body.String(), "跨站") {
		t.Fatalf("错误文案应可诊断: %s", w.Body.String())
	}
}