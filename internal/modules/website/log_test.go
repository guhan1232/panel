package website

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// newLogRouter 站点日志路由夹具：sqlite 临时库 + 日志目录注入临时目录（t.Cleanup 恢复）。
func newLogRouter(t *testing.T) (*gin.Engine, Site) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "test.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	m := New(db, dir)
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	s := Site{Name: "test-site", Type: "static", Root: "/www/wwwroot/test-site", Domains: "test.example", AccessMode: "none"}
	if err := db.Create(&s).Error; err != nil {
		t.Fatal(err)
	}
	oldDir := nginxLogDir
	nginxLogDir = dir
	t.Cleanup(func() { nginxLogDir = oldDir })
	router := gin.New()
	router.GET("/sites/:id/log", m.siteLog)
	router.GET("/sites/:id/log/download", m.siteLogDownload)
	return router, s
}

// 日志导出下载：200 + attachment 头（文件名与实际日志一致）+ 全量内容。
func TestSiteLogDownload(t *testing.T) {
	router, s := newLogRouter(t)
	content := "1.2.3.4 - - [09/Dec/2026:19:58:35 +0800] \"GET / HTTP/1.1\" 200 7559 \"-\" \"curl\" xff=\"\"\n"
	if err := os.WriteFile(siteLogFilePath(s.Name, "access"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/sites/%d/log/download?type=access", s.ID), nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.Contains(cd, "hanyuxin_test-site.access.log") {
		t.Fatalf("content-disposition = %q", cd)
	}
	if w.Body.String() != content {
		t.Fatalf("body = %q, want %q", w.Body.String(), content)
	}
}

// 非法 type 回退 access（与 siteLog 同口径）；文件/站点缺失走 core.Err JSON（HTTP 200 + body code）。
func TestSiteLogDownloadFallbacksAndErrors(t *testing.T) {
	router, s := newLogRouter(t)
	content := "access line\n"
	if err := os.WriteFile(siteLogFilePath(s.Name, "access"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/sites/%d/log/download?type=../evil", s.ID), nil))
	if w.Code != http.StatusOK || w.Body.String() != content {
		t.Fatalf("fallback: status=%d body=%q", w.Code, w.Body.String())
	}
	var body struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	// 日志文件不存在 → 404 业务错误
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/sites/%d/log/download?type=error", s.ID), nil))
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Code != 404 || !strings.Contains(body.Msg, "日志文件不存在") {
		t.Fatalf("missing log: status=%d body=%s", w.Code, w.Body.String())
	}
	// 站点不存在 → 404 业务错误
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/sites/999/log/download", nil))
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Code != 404 {
		t.Fatalf("missing site: status=%d body=%s", w.Code, w.Body.String())
	}
}