package website

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// placeholderRouter 挂载默认页面模板读写与站点创建路由（Setting KV 表测试内自建）。
func placeholderRouter(t *testing.T, f *siteFixture) {
	t.Helper()
	if err := f.m.db.AutoMigrate(&core.Setting{}); err != nil {
		t.Fatal(err)
	}
	f.router.GET("/sites/placeholder", f.m.placeholderGet)
	f.router.POST("/sites/placeholder", f.m.placeholderSet)
	f.router.POST("/sites", f.m.create)
}

func placeholderPost(t *testing.T, f *siteFixture, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/sites/placeholder", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	return w
}

func createSiteAt(t *testing.T, f *siteFixture, name string) {
	t.Helper()
	data, _ := json.Marshal(Site{Name: name, Type: "static", Domains: name + ".example", AccessMode: "none"})
	req := httptest.NewRequest(http.MethodPost, "/sites", strings.NewReader(string(data)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	if !siteResponseOK(w) {
		t.Fatalf("create %s failed: %s", name, w.Body.String())
	}
}

// TestPlaceholderTemplateOverride 自定义模板优先写入新建站点；清空后回退内置默认。
func TestPlaceholderTemplateOverride(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("站点根目录锚定 /www/wwwroot 为 Linux 语义，Windows filepath 判定不同")
	}
	f := newSiteFixture(t, true)
	placeholderRouter(t, f)

	// 配置自定义模板
	if w := placeholderPost(t, f, `{"index_html":"<h1>CUSTOM-INDEX</h1>","notfound_html":"<h1>CUSTOM-404</h1>"}`); w.Code != 200 {
		t.Fatalf("save templates failed: %s", w.Body.String())
	}
	// GET 回读原文（供前端编辑）
	req := httptest.NewRequest(http.MethodGet, "/sites/placeholder", nil)
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	var got struct {
		Code int `json:"code"`
		Data struct {
			IndexHTML    string `json:"index_html"`
			NotfoundHTML string `json:"notfound_html"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Data.IndexHTML != "<h1>CUSTOM-INDEX</h1>" || got.Data.NotfoundHTML != "<h1>CUSTOM-404</h1>" {
		t.Fatalf("readback mismatch: %+v", got.Data)
	}

	root := "/www/wwwroot/tpl-custom"
	if _, err := os.Stat(root); err == nil {
		t.Skipf("目录已存在（真实站点占用）: %s", root)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	createSiteAt(t, f, "tpl-custom")
	checkFile(t, filepath.Join(root, "index.html"), "CUSTOM-INDEX")
	checkFile(t, filepath.Join(root, "404.html"), "CUSTOM-404")

	// 清空模板（仅 index 归空）→ 新站点 index 回退内置默认
	if w := placeholderPost(t, f, `{"index_html":"","notfound_html":""}`); w.Code != 200 {
		t.Fatalf("clear templates failed: %s", w.Body.String())
	}
	root2 := "/www/wwwroot/tpl-fallback"
	t.Cleanup(func() { _ = os.RemoveAll(root2) })
	createSiteAt(t, f, "tpl-fallback")
	checkFile(t, filepath.Join(root2, "index.html"), "部署成功，网站已就绪")
	checkFile(t, filepath.Join(root2, "404.html"), "volunteer.cdn-go.cn/404/latest/404.js")
}

// TestPlaceholderSetRejectsOversized 超大模板 400 拒收（Setting KV 防超大文本）。
func TestPlaceholderSetRejectsOversized(t *testing.T) {
	f := newSiteFixture(t, true)
	placeholderRouter(t, f)
	huge := strings.Repeat("x", maxTplSize+1)
	body, _ := json.Marshal(map[string]string{"index_html": huge, "notfound_html": ""})
	req := httptest.NewRequest(http.MethodPost, "/sites/placeholder", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	var resp struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Code == 0 {
		t.Fatalf("oversized template must be rejected: %s", w.Body.String())
	}
}

func checkFile(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s missing: %v", path, err)
	}
	if !strings.Contains(string(data), want) {
		t.Fatalf("%s not using expected template (want %q)", path, want)
	}
}