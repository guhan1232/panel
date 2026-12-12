package website

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// newAntimapFixture 反测绘测试夹具：static 站点 + 站点根目录/全局资产目录均锚定
// 临时目录（Windows 可跑），runtime 注入 antimapDir 让资产写入临时 conf.d/snippets。
func newAntimapFixture(t *testing.T, typ string) *siteFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "sites.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Error(err)
		}
	})
	m := New(db, dir)
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	s := Site{Name: "test-site", Type: typ, Domains: "old.example", Enabled: true, AccessMode: "none"}
	if typ == "static" {
		// 站点根目录锚定临时目录：部署时会补写 404.html（跨平台可断言）
		s.Root = filepath.Join(t.TempDir(), "test-site")
	} else {
		s.Upstream = "http://127.0.0.1:8080"
	}
	if err := db.Create(&s).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&s, s.ID).Error; err != nil {
		t.Fatal(err)
	}
	f := &siteFixture{m: m, old: s, active: filepath.Join(dir, "clupanel_"+s.Name+".conf")}
	f.inactive = f.active + ".off"
	if err := os.WriteFile(f.active, []byte(genConf(&s)), 0o600); err != nil {
		t.Fatal(err)
	}
	f.running = genConf(&s)
	if err := os.WriteFile(filepath.Join(dir, logFormatFile), []byte(logFormatContent), 0o644); err != nil {
		t.Fatal(err)
	}
	m.runtime = &siteRuntime{
		dir: dir, run: f.run, write: atomicConfigWrite,
		running:    func() (bool, bool) { return true, true },
		antimapDir: t.TempDir(),
	}
	f.router = gin.New()
	f.router.GET("/sites/antimap/status", m.antimapStatus)
	f.router.POST("/sites/antimap/uninstall", m.antimapUninstall)
	f.router.POST("/sites/:id/antimap/deploy", m.antimapDeploy)
	f.router.POST("/sites/:id/antimap/remove", m.antimapRemove)
	return f
}

func postAntimap(f *siteFixture, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, nil)
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	return w
}

type antimapResp struct {
	Code int    `json:"code"` // core 契约：HTTP 恒 200，业务码在 body.code（0=成功）
	Msg  string `json:"msg"`
	Data map[string]any `json:"data"`
}

func decodeAntimapResp(t *testing.T, w *httptest.ResponseRecorder) antimapResp {
	t.Helper()
	var resp antimapResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应非 JSON: %s", w.Body.String())
	}
	return resp
}

// antimapAssetPaths 按夹具的 antimapDir 推导全局资产路径（与 antimapPaths 同构）。
func antimapAssetPaths(f *siteFixture) (confFile, blacklist, snippet, webDir, banScript, cronFile string) {
	d := f.m.runtime.antimapDir
	return filepath.Join(d, "conf.d", "aa-antimap-http.conf"),
		filepath.Join(d, "conf.d", "antimap-blacklisted.map"),
		filepath.Join(d, "snippets", "antimap-server.conf"),
		filepath.Join(d, "wwwroot", "antimap"),
		filepath.Join(d, "sbin", "antimap-ban.sh"),
		filepath.Join(d, "cron.d", "antimap-ban")
}

var canaryHexRe = regexp.MustCompile(`[a-z0-9]{12}`)

// TestAntimapDeployLifecycle 部署→幂等重部署→移除→全局卸载 全生命周期，
// 覆盖资产落位、conf 注入/摘除、DB 状态、封禁名单与令牌不被覆盖。
func TestAntimapDeployLifecycle(t *testing.T) {
	f := newAntimapFixture(t, "static")
	confFile, blacklist, snippet, webDir, banScript, cronFile := antimapAssetPaths(f)

	t.Run("部署成功：全局资产落位 + conf 注入 + DB 提交", func(t *testing.T) {
		w := postAntimap(f, fmt.Sprintf("/sites/%d/antimap/deploy", f.old.ID))
		resp := decodeAntimapResp(t, w)
		if resp.Code != 0 {
			t.Fatalf("body.code %d: %s", resp.Code, w.Body.String())
		}
		// 全局资产 7 件齐备
		for _, p := range []string{confFile, blacklist, snippet, banScript, cronFile,
			filepath.Join(webDir, "robots.txt"), filepath.Join(webDir, "tarpit.bin")} {
			if _, err := os.Stat(p); err != nil {
				t.Fatalf("全局资产缺失: %s (%v)", p, err)
			}
		}
		// 陷阱载荷 8MB
		st, err := os.Stat(filepath.Join(webDir, "tarpit.bin"))
		if err != nil || st.Size() != antimapTarpitSize {
			t.Fatalf("tarpit.bin 大小 %d, want %d (%v)", st.Size(), antimapTarpitSize, err)
		}
		// 封禁名单初始内容：仅注释且末尾换行（缺换行 = ban.sh 追加条目接注释行尾静默失效）
		data, err := os.ReadFile(blacklist)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if !strings.HasSuffix(text, "\n") || !strings.HasPrefix(text, "#") || strings.Contains(text, `"1.2.3.4"`) {
			t.Fatalf("封禁名单初始内容异常: %q", text)
		}
		// robots.txt：8 条 12 位令牌已替换，无占位符残留
		robots, err := os.ReadFile(filepath.Join(webDir, "robots.txt"))
		if err != nil {
			t.Fatal(err)
		}
		robotsText := string(robots)
		if strings.Contains(robotsText, "{T") {
			t.Fatalf("robots.txt 占位符未替换: %q", robotsText)
		}
		if n := len(canaryHexRe.FindAllString(robotsText, -1)); n != 8 {
			t.Fatalf("robots.txt canary 令牌数量 %d, want 8: %q", n, robotsText)
		}
		// ban 脚本可执行位（Windows 文件系统无 Unix 执行位语义，仅 Linux 断言）
		if runtime.GOOS != "windows" {
			info, err := os.Stat(banScript)
			if err != nil || info.Mode().Perm()&0o111 == 0 {
				t.Fatalf("ban.sh 无可执行位: %v", info.Mode())
			}
		}
		// 站点 conf：include 已注入、原 error_page 404 已让位（归一版在片段内）
		conf, err := os.ReadFile(f.active)
		if err != nil {
			t.Fatal(err)
		}
		confText := string(conf)
		if n := strings.Count(confText, "include "+antimapInclude); n != 1 {
			t.Fatalf("conf include 行数 %d, want 1:\n%s", n, confText)
		}
		if strings.Contains(confText, "error_page 404") {
			t.Fatalf("antimap 站点 conf 不应再有原 error_page 404 行:\n%s", confText)
		}
		if !strings.Contains(f.running, "include "+antimapInclude) {
			t.Fatalf("reload 后运行态 conf 未含 include:\n%s", f.running)
		}
		// DB 已提交 + 根目录 404.html 已补齐（404 归一目标页）
		var s Site
		if err := f.m.db.First(&s, f.old.ID).Error; err != nil || !s.Antimap {
			t.Fatalf("DB antimap 未提交: %v %v", err, s.Antimap)
		}
		if _, err := os.Stat(filepath.Join(s.Root, "404.html")); err != nil {
			t.Fatalf("404.html 未补齐: %v", err)
		}
		// 完整校验链路走过：-t 与 reload
		if len(f.calls) < 2 || f.calls[len(f.calls)-2] != "-t" || f.calls[len(f.calls)-1] != "-s reload" {
			t.Fatalf("校验链路缺失: %v", f.calls)
		}
	})

	var robotsBefore []byte
	t.Run("幂等重部署：conf 不重复注入、封禁名单/令牌保留", func(t *testing.T) {
		robotsBefore, _ = os.ReadFile(filepath.Join(webDir, "robots.txt"))
		// 模拟 ban.sh 已追加的动态封禁条目
		if err := os.WriteFile(blacklist, []byte(antimapBlacklistInit+"\"192.0.2.1\" 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		w := postAntimap(f, fmt.Sprintf("/sites/%d/antimap/deploy", f.old.ID))
		if resp := decodeAntimapResp(t, w); resp.Code != 0 {
			t.Fatalf("body.code %d: %s", resp.Code, w.Body.String())
		}
		conf, _ := os.ReadFile(f.active)
		if n := strings.Count(string(conf), "include "+antimapInclude); n != 1 {
			t.Fatalf("二次部署 conf include 行数 %d, want 1", n)
		}
		// 动态封禁条目不被覆盖
		data, _ := os.ReadFile(blacklist)
		if !strings.Contains(string(data), `"192.0.2.1" 1;`) {
			t.Fatalf("封禁名单动态条目被覆盖: %q", data)
		}
		// robots.txt 令牌不轮换
		robotsAfter, _ := os.ReadFile(filepath.Join(webDir, "robots.txt"))
		if string(robotsBefore) != string(robotsAfter) {
			t.Fatalf("重部署后 robots.txt 令牌被轮换:\nbefore=%q\nafter=%q", robotsBefore, robotsAfter)
		}
	})

	t.Run("移除站点规则：conf 摘除、全局资产保留", func(t *testing.T) {
		w := postAntimap(f, fmt.Sprintf("/sites/%d/antimap/remove", f.old.ID))
		if resp := decodeAntimapResp(t, w); resp.Code != 0 {
			t.Fatalf("body.code %d: %s", resp.Code, w.Body.String())
		}
		conf, _ := os.ReadFile(f.active)
		confText := string(conf)
		if strings.Contains(confText, "include "+antimapInclude) {
			t.Fatalf("conf 仍含 include:\n%s", confText)
		}
		if !strings.Contains(confText, "error_page 404 /404.html;") {
			t.Fatalf("移除后原 error_page 404 未回归:\n%s", confText)
		}
		var s Site
		if err := f.m.db.First(&s, f.old.ID).Error; err != nil || s.Antimap {
			t.Fatalf("DB antimap 未摘除: %v %v", err, s.Antimap)
		}
		// 全局资产保留（其他站点可能仍在使用）
		if _, err := os.Stat(confFile); err != nil {
			t.Fatalf("移除站点后全局规则不应删除: %v", err)
		}
	})

	t.Run("全局卸载：全部站点摘除 + 资产清空", func(t *testing.T) {
		// 先恢复部署，再卸载
		if resp := decodeAntimapResp(t, postAntimap(f, fmt.Sprintf("/sites/%d/antimap/deploy", f.old.ID))); resp.Code != 0 {
			t.Fatalf("重新部署失败: %s", resp.Msg)
		}
		w := postAntimap(f, "/sites/antimap/uninstall")
		resp := decodeAntimapResp(t, w)
		if resp.Code != 0 {
			t.Fatalf("body.code %d: %s", resp.Code, w.Body.String())
		}
		for _, p := range []string{confFile, blacklist, snippet, banScript, cronFile,
			filepath.Join(webDir, "tarpit.bin"), filepath.Join(webDir, "robots.txt")} {
			if _, err := os.Stat(p); !os.IsNotExist(err) {
				t.Fatalf("全局资产未删除: %s (%v)", p, err)
			}
		}
		conf, _ := os.ReadFile(f.active)
		if strings.Contains(string(conf), "include "+antimapInclude) {
			t.Fatalf("卸载后 conf 仍含 include:\n%s", conf)
		}
		var s Site
		if err := f.m.db.First(&s, f.old.ID).Error; err != nil || s.Antimap {
			t.Fatalf("卸载后 DB antimap 仍为 true: %v", s.Antimap)
		}
	})
}

// TestAntimapDeployProxyReject 反代站点拒绝部署：404 由上游产生，长度归一语义不成立。
func TestAntimapDeployProxyReject(t *testing.T) {
	f := newAntimapFixture(t, "proxy")
	w := postAntimap(f, fmt.Sprintf("/sites/%d/antimap/deploy", f.old.ID))
	resp := decodeAntimapResp(t, w)
	if resp.Code != 400 {
		t.Fatalf("body.code %d, want 400: %s", resp.Code, w.Body.String())
	}
	_, _, snippet, _, _, _ := antimapAssetPaths(f)
	if _, err := os.Stat(snippet); !os.IsNotExist(err) {
		t.Fatalf("拒绝部署时不应写任何全局资产: %v", err)
	}
	var s Site
	if err := f.m.db.First(&s, f.old.ID).Error; err != nil || s.Antimap {
		t.Fatalf("拒绝部署时 DB 状态被改: %v", s.Antimap)
	}
}

// TestAntimapStatus 状态查询：未安装/已安装/站点列表状态同步。
func TestAntimapStatus(t *testing.T) {
	f := newAntimapFixture(t, "static")
	req := httptest.NewRequest(http.MethodGet, "/sites/antimap/status", nil)
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	var resp struct {
		Code int `json:"code"`
		Data struct {
			Installed bool `json:"installed"`
			Sites     []struct {
				ID      uint   `json:"id"`
				Name    string `json:"name"`
				Type    string `json:"type"`
				Antimap bool   `json:"antimap"`
			} `json:"sites"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应非 JSON: %s", w.Body.String())
	}
	if resp.Code != 0 || resp.Data.Installed {
		t.Fatalf("未安装时应 installed=false: %s", w.Body.String())
	}
	if len(resp.Data.Sites) != 1 || resp.Data.Sites[0].Antimap {
		t.Fatalf("站点列表状态异常: %+v", resp.Data.Sites)
	}
	// 部署后再查：installed=true + 站点 antimap=true
	if r := decodeAntimapResp(t, postAntimap(f, fmt.Sprintf("/sites/%d/antimap/deploy", f.old.ID))); r.Code != 0 {
		t.Fatalf("部署失败: %s", r.Msg)
	}
	req = httptest.NewRequest(http.MethodGet, "/sites/antimap/status", nil)
	w = httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	resp.Code, resp.Data.Installed, resp.Data.Sites = 0, false, nil
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Data.Installed || len(resp.Data.Sites) != 1 || !resp.Data.Sites[0].Antimap {
		t.Fatalf("部署后状态异常: installed=%v sites=%+v", resp.Data.Installed, resp.Data.Sites)
	}
}

// TestGenConfAntimap 纯函数：Antimap 开关决定 include 行与原 error_page 404 的互斥输出。
func TestGenConfAntimap(t *testing.T) {
	base := Site{Name: "s", Type: "static", Root: "/www/wwwroot/s", Domains: "a.com"}
	with := base
	with.Antimap = true
	conf := genConf(&with)
	if !strings.Contains(conf, "include "+antimapInclude) {
		t.Fatalf("antimap 站点 conf 缺 include 行:\n%s", conf)
	}
	if strings.Contains(conf, "error_page 404") {
		t.Fatalf("antimap 站点 conf 不应有原 error_page 404:\n%s", conf)
	}
	plain := genConf(&base)
	if strings.Contains(plain, antimapInclude) {
		t.Fatalf("非 antimap 站点 conf 不应含 include:\n%s", plain)
	}
	if !strings.Contains(plain, "error_page 404 /404.html;") {
		t.Fatalf("非 antimap 站点 conf 丢失 error_page 404:\n%s", plain)
	}
	php := base
	php.Type, php.Antimap = "php", true
	if strings.Contains(genConf(&php), "error_page 404") {
		t.Fatalf("php antimap 站点 conf 不应有原 error_page 404:\n%s", genConf(&php))
	}
}

// TestAntimapCanaryRobotsTokens 令牌生成：8 条互不相同、12 位 hex、模板占位符零残留。
func TestAntimapCanaryRobotsTokens(t *testing.T) {
	a, err := antimapCanaryRobots()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(a, "{T") {
		t.Fatalf("占位符残留: %q", a)
	}
	tokens := canaryHexRe.FindAllString(a, -1)
	if len(tokens) != 8 {
		t.Fatalf("令牌数量 %d, want 8", len(tokens))
	}
	seen := map[string]bool{}
	for _, tk := range tokens {
		if seen[tk] {
			t.Fatalf("令牌重复: %s", tk)
		}
		seen[tk] = true
	}
	b, err := antimapCanaryRobots()
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("两次生成结果完全相同，随机性存疑")
	}
}