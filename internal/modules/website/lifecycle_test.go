package website

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type siteFixture struct {
	m                *Module
	router           *gin.Engine
	old              Site
	active, inactive string
	running          string
	calls            []string
}

func newSiteFixture(t *testing.T, enabled bool) *siteFixture {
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
	s := Site{Name: "test-site", Type: "proxy", Upstream: "http://127.0.0.1:8080", Domains: "old.example", Enabled: enabled, AccessMode: "none"}
	if err := db.Create(&s).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&s, s.ID).Error; err != nil {
		t.Fatal(err)
	}
	f := &siteFixture{m: m, old: s, active: filepath.Join(dir, "clupanel_"+s.Name+".conf")}
	f.inactive = f.active + ".off"
	path := f.inactive
	if enabled {
		path, f.running = f.active, genConf(&s)
	}
	if err := os.WriteFile(path, []byte(genConf(&s)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, logFormatFile), []byte(logFormatContent), 0o644); err != nil {
		t.Fatal(err)
	}
	m.runtime = &siteRuntime{dir: dir, run: f.run, write: atomicConfigWrite, running: func() (bool, bool) { return true, true }}
	f.router = gin.New()
	f.router.PUT("/sites/:id", m.update)
	f.router.POST("/sites/:id/toggle", m.toggle)
	f.router.DELETE("/sites/:id", m.remove)
	return f
}

func (f *siteFixture) run(args ...string) error {
	cmd := strings.Join(args, " ")
	f.calls = append(f.calls, cmd)
	if cmd == "-s reload" {
		data, err := os.ReadFile(f.active)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		f.running = string(data)
	}
	return nil
}

func (f *siteFixture) request(method, suffix string, body Site) *httptest.ResponseRecorder {
	data, _ := json.Marshal(body)
	req := httptest.NewRequest(method, fmt.Sprintf("/sites/%d%s", f.old.ID, suffix), strings.NewReader(string(data)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	return w
}

func siteResponseOK(w *httptest.ResponseRecorder) bool {
	var body struct {
		Code int `json:"code"`
	}
	return w.Code == http.StatusOK && json.Unmarshal(w.Body.Bytes(), &body) == nil && body.Code == 0
}

func (f *siteFixture) edit() Site {
	s := f.old
	s.Name = "must-not-rename"
	s.Domains = "new.example"
	s.Upstream = "https://127.0.0.1:9443"
	s.Enabled = !s.Enabled // 客户端启停字段不能影响编辑语义
	s.System = true
	return s
}

func (f *siteFixture) assertOld(t *testing.T) {
	t.Helper()
	var row Site
	if err := f.m.db.First(&row, f.old.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(row, f.old) {
		t.Fatalf("database changed: got %+v, want %+v", row, f.old)
	}
	path, absent := f.inactive, f.active
	wantRunning := ""
	if f.old.Enabled {
		path, absent, wantRunning = f.active, f.inactive, genConf(&f.old)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != genConf(&f.old) {
		t.Fatalf("old config not restored: %s, %v", data, err)
	}
	if _, err := os.Stat(absent); !os.IsNotExist(err) {
		t.Fatalf("unexpected config %s: %v", absent, err)
	}
	if f.running != wantRunning {
		t.Fatalf("runtime differs: %s", f.running)
	}
	stages, err := filepath.Glob(filepath.Join(f.m.runtime.dir, ".site-stage-*"))
	if err != nil || len(stages) != 0 {
		t.Fatalf("staged files leaked: %v, %v", stages, err)
	}
}

func TestUpdatePreservesEnabledAndValidatesDisabled(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		for _, legacy := range []bool{false, true} {
			t.Run(fmt.Sprintf("enabled=%v/legacy=%v", enabled, legacy), func(t *testing.T) {
				f := newSiteFixture(t, enabled)
				if legacy && !enabled {
					if err := os.Remove(f.inactive); err != nil {
						t.Fatal(err)
					}
				}
				candidateChecked := false
				f.m.runtime.run = func(args ...string) error {
					var row Site
					if err := f.m.db.First(&row, f.old.ID).Error; err != nil {
						return err
					}
					if row.Domains != "old.example" {
						return errors.New("DB committed before check/reload")
					}
					if strings.Join(args, " ") == "-t" {
						data, err := os.ReadFile(f.active)
						if err == nil && strings.Contains(string(data), "new.example") {
							candidateChecked = true
						}
					} else if !enabled {
						if _, err := os.Stat(f.active); !os.IsNotExist(err) {
							return errors.New("disabled candidate reloaded as active")
						}
					}
					return f.run(args...)
				}
				w := f.request(http.MethodPut, "", f.edit())
				if !siteResponseOK(w) {
					t.Fatalf("%d: %s", w.Code, w.Body.String())
				}
				var row Site
				if err := f.m.db.First(&row, f.old.ID).Error; err != nil {
					t.Fatal(err)
				}
				if row.Enabled != enabled || row.System || row.Name != f.old.Name || row.Domains != "new.example" {
					t.Fatalf("row: %+v", row)
				}
				if !candidateChecked {
					t.Fatal("candidate not checked (nginx -t ignores .off)")
				}
				path, absent, running := f.inactive, f.active, ""
				if enabled {
					path, absent, running = f.active, f.inactive, genConf(&row)
				}
				data, err := os.ReadFile(path)
				if err != nil || string(data) != genConf(&row) {
					t.Fatalf("disk mismatch: %s, %v", data, err)
				}
				if _, err := os.Stat(absent); !os.IsNotExist(err) {
					t.Fatalf("unexpected %s", absent)
				}
				if f.running != running {
					t.Fatal("runtime mismatch")
				}
			})
		}
	}
}

func injectSiteDBFailure(t *testing.T, db *gorm.DB, commit bool) {
	t.Helper()
	sqls := []string{"CREATE TRIGGER fail BEFORE UPDATE ON sites BEGIN SELECT RAISE(ABORT, 'injected DB write'); END"}
	if commit {
		sqls = []string{
			"PRAGMA foreign_keys = ON",
			"CREATE TABLE parent (id INTEGER PRIMARY KEY)",
			"CREATE TABLE child (id INTEGER REFERENCES parent(id) DEFERRABLE INITIALLY DEFERRED)",
			"CREATE TRIGGER fail BEFORE UPDATE ON sites BEGIN INSERT INTO child VALUES (99); END",
		}
	}
	for _, sql := range sqls {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func TestUpdateFailureCompensatesDiskRuntimeAndDB(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		for _, stage := range []string{"write", "check", "final-check", "reload", "db-write", "db-commit"} {
			t.Run(fmt.Sprintf("enabled=%v/%s", enabled, stage), func(t *testing.T) {
				if enabled && stage == "final-check" {
					t.Skip("enabled candidate already is final config")
				}
				f := newSiteFixture(t, enabled)
				checks, reloads := 0, 0
				f.m.runtime.run = func(args ...string) error {
					cmd := strings.Join(args, " ")
					if cmd == "-t" {
						checks++
						if stage == "check" && checks == 1 || stage == "final-check" && checks == 2 {
							return errors.New("injected check")
						}
					}
					if err := f.run(args...); err != nil {
						return err
					}
					if cmd == "-s reload" {
						reloads++
						// 最坏情况：实际已生效但命令仍报告失败。
						if stage == "reload" && reloads == 1 {
							return errors.New("injected reload")
						}
					}
					return nil
				}
				if stage == "write" {
					failed := false
					f.m.runtime.write = func(path string, data []byte, mode os.FileMode) error {
						if err := atomicConfigWrite(path, data, mode); err != nil {
							return err
						}
						target := f.active
						if !enabled {
							target = f.inactive
						}
						if path == target && !failed {
							failed = true
							return errors.New("injected write after replace")
						}
						return nil
					}
				}
				if strings.HasPrefix(stage, "db-") {
					injectSiteDBFailure(t, f.m.db, stage == "db-commit")
				}
				w := f.request(http.MethodPut, "", f.edit())
				if siteResponseOK(w) {
					t.Fatalf("failed operation reported success: %s", w.Body.String())
				}
				f.assertOld(t)
				if stage == "reload" || strings.HasPrefix(stage, "db-") {
					if reloads != 2 {
						t.Fatalf("reloads=%d want compensation reload", reloads)
					}
				} else if reloads != 0 {
					t.Fatal("reloaded before validation completed")
				}
				// 修复故障后正常重试，包括真实 COMMIT 被拒绝后连接可复用。
				if strings.HasPrefix(stage, "db-") {
					if err := f.m.db.Exec("DROP TRIGGER fail").Error; err != nil {
						t.Fatal(err)
					}
				}
				f.m.runtime.run, f.m.runtime.write = f.run, atomicConfigWrite
				if w := f.request(http.MethodPut, "", f.edit()); !siteResponseOK(w) {
					t.Fatalf("retry: %s", w.Body.String())
				}
			})
		}
	}
}

func TestUpdateCompensationFailureIsExplicit(t *testing.T) {
	for _, stage := range []string{"restore-file", "restore-check", "restore-reload"} {
		t.Run(stage, func(t *testing.T) {
			f := newSiteFixture(t, true)
			injectSiteDBFailure(t, f.m.db, false)
			checks, reloads := 0, 0
			f.m.runtime.run = func(args ...string) error {
				if args[0] == "-t" {
					checks++
					if stage == "restore-check" && checks == 2 {
						return errors.New("restore check failed")
					}
				} else {
					reloads++
					if stage == "restore-reload" && reloads == 2 {
						return errors.New("restore reload failed")
					}
				}
				return f.run(args...)
			}
			writes := 0
			f.m.runtime.write = func(path string, data []byte, mode os.FileMode) error {
				writes++
				if stage == "restore-file" && writes == 2 {
					return errors.New("restore write failed")
				}
				return atomicConfigWrite(path, data, mode)
			}
			w := f.request(http.MethodPut, "", f.edit())
			if siteResponseOK(w) || !strings.Contains(w.Body.String(), "补偿失败") || !strings.Contains(w.Body.String(), "人工核验") {
				t.Fatalf("missing degraded-state error: %s", w.Body.String())
			}
			var row Site
			if err := f.m.db.First(&row, f.old.ID).Error; err != nil || row.Domains != f.old.Domains {
				t.Fatalf("DB must stay old: %+v %v", row, err)
			}
		})
	}
}

func TestUpdateSkipsReloadWhenNginxStopped(t *testing.T) {
	// nginx 明确未运行（known=true, running=false）：站点编辑不再被必败的
	// nginx -s reload 卡死——配置已落盘且 -t 通过，跳过 reload 直接提交，
	// nginx 启动后自动加载（2026-12-09 现场 invalid PID "" 事故修复）。
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			f := newSiteFixture(t, enabled)
			f.m.runtime.running = func() (bool, bool) { return false, true }
			reloads := 0
			f.m.runtime.run = func(args ...string) error {
				if strings.Join(args, " ") == "-s reload" {
					reloads++
				}
				return f.run(args...)
			}
			w := f.request(http.MethodPut, "", f.edit())
			if !siteResponseOK(w) {
				t.Fatalf("stopped nginx must not fail site update: %s", w.Body.String())
			}
			if reloads != 0 {
				t.Fatalf("reloads=%d, want skip", reloads)
			}
			var row Site
			if err := f.m.db.First(&row, f.old.ID).Error; err != nil || row.Domains != "new.example" {
				t.Fatalf("DB must be updated: %+v %v", row, err)
			}
			path, absent := f.inactive, f.active
			if enabled {
				path, absent = f.active, f.inactive
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != genConf(&row) {
				t.Fatalf("disk mismatch: %s, %v", data, err)
			}
			if _, err := os.Stat(absent); !os.IsNotExist(err) {
				t.Fatalf("unexpected %s", absent)
			}
		})
	}
}

func TestCompensationSkipsReloadWhenNginxStoppedMidFlight(t *testing.T) {
	// 主 reload 已执行但失败（nginx 运行中），补偿恢复文件时 nginx 已挂：
	// 跳过补偿 reload，操作报"已恢复原配置"而非"补偿失败需人工核验"。
	f := newSiteFixture(t, true)
	injectSiteDBFailure(t, f.m.db, false)
	running := true
	reloads := 0
	f.m.runtime.running = func() (bool, bool) { return running, true }
	f.m.runtime.run = func(args ...string) error {
		cmd := strings.Join(args, " ")
		if cmd == "-s reload" {
			reloads++
			if reloads == 1 {
				running = false // 主 reload 报告失败且 nginx 随即挂掉
				return errors.New("injected reload failure")
			}
		}
		return f.run(args...)
	}
	w := f.request(http.MethodPut, "", f.edit())
	if siteResponseOK(w) {
		t.Fatalf("db failure must fail: %s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "补偿失败") {
		t.Fatalf("stopped nginx must not escalate compensation: %s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "已恢复原配置") {
		t.Fatalf("expect clean rollback message: %s", w.Body.String())
	}
	if reloads != 1 {
		t.Fatalf("reloads=%d, compensation reload must be skipped", reloads)
	}
	f.assertOld(t)
}

func TestToggleFailureDoesNotChangeState(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			f := newSiteFixture(t, enabled)
			injectSiteDBFailure(t, f.m.db, true)
			w := f.request(http.MethodPost, "/toggle", Site{})
			if siteResponseOK(w) {
				t.Fatal("expected failure")
			}
			f.assertOld(t)
		})
	}
}

func TestSiteLifecycleSerializesUpdateWithToggleOrDelete(t *testing.T) {
	for _, op := range []string{"toggle", "delete"} {
		t.Run(op, func(t *testing.T) {
			f := newSiteFixture(t, true)
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			f.m.runtime.run = func(args ...string) error {
				once.Do(func() { close(entered); <-release })
				return f.run(args...)
			}
			updated := make(chan *httptest.ResponseRecorder, 1)
			go func() { updated <- f.request(http.MethodPut, "", f.edit()) }()
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("update did not reach check")
			}
			other := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				if op == "toggle" {
					other <- f.request(http.MethodPost, "/toggle", Site{})
				} else {
					other <- f.request(http.MethodDelete, "", Site{})
				}
			}()
			select {
			case w := <-other:
				close(release)
				<-updated
				t.Fatalf("lifecycle interleaved: %s", w.Body.String())
			case <-time.After(30 * time.Millisecond):
			}
			close(release)
			if w := <-updated; !siteResponseOK(w) {
				t.Fatalf("update: %s", w.Body.String())
			}
			if w := <-other; !siteResponseOK(w) {
				t.Fatalf("%s: %s", op, w.Body.String())
			}
			var row Site
			err := f.m.db.First(&row, f.old.ID).Error
			if op == "delete" {
				if !errors.Is(err, gorm.ErrRecordNotFound) {
					t.Fatalf("deleted site resurrected: %v", err)
				}
			} else if err != nil || row.Enabled || row.Domains != "new.example" {
				t.Fatalf("toggle lost update: %+v, %v", row, err)
			}
			if f.running != "" {
				t.Fatal("site remains running")
			}
			if _, err := os.Stat(f.active); !os.IsNotExist(err) {
				t.Fatal("active config remains")
			}
		})
	}
}

func TestCreateFailureLeavesNoSiteOrConfig(t *testing.T) {
	f := newSiteFixture(t, true)
	s := Site{Name: "new-site", Type: "proxy", Domains: "new.example", Upstream: "http://127.0.0.1", Enabled: true}
	if err := f.m.db.Exec("CREATE TRIGGER fail BEFORE INSERT ON sites BEGIN SELECT RAISE(ABORT, 'injected'); END").Error; err != nil {
		t.Fatal(err)
	}
	nginxLifecycleMu.Lock()
	err := f.m.saveSite(&s, true)
	nginxLifecycleMu.Unlock()
	if err == nil {
		t.Fatal("expected DB failure")
	}
	var count int64
	if err := f.m.db.Model(&Site{}).Where("name = ?", s.Name).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("count=%d %v", count, err)
	}
	if _, err := os.Stat(filepath.Join(f.m.runtime.dir, "clupanel_new-site.conf")); !os.IsNotExist(err) {
		t.Fatal("new config leaked")
	}
	f.assertOld(t)
}

func TestCreateAutoFillsDefaultRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("站点根目录锚定 /www/wwwroot 为 Linux 语义，Windows filepath 判定不同")
	}
	const root = "/www/wwwroot/auto-root"
	// 目录名冲突概率极低；若已存在（真实站点占用）则保留原目录，不进清理
	existed := false
	if _, err := os.Stat(root); err == nil {
		existed = true
	}
	t.Cleanup(func() {
		if !existed {
			_ = os.RemoveAll(root)
		}
	})
	f := newSiteFixture(t, true)
	f.router.POST("/sites", f.m.create)
	data, _ := json.Marshal(Site{Name: "auto-root", Type: "static", Domains: "auto.example", AccessMode: "none"})
	req := httptest.NewRequest(http.MethodPost, "/sites", strings.NewReader(string(data)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	if !siteResponseOK(w) {
		t.Fatalf("create failed: %s", w.Body.String())
	}
	var resp struct {
		Code int  `json:"code"`
		Data Site `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Data.Root != root {
		t.Fatalf("root = %q, want %q", resp.Data.Root, root)
	}
	if _, err := os.Stat(filepath.Join(root, "index.html")); err != nil {
		t.Fatalf("placeholder missing: %v", err)
	}
	// 404 占位页（接入腾讯公益404 新版）
	data404, err := os.ReadFile(filepath.Join(root, "404.html"))
	if err != nil {
		t.Fatalf("404 placeholder missing: %v", err)
	}
	if !strings.Contains(string(data404), "volunteer.cdn-go.cn/404/latest/404.js") {
		t.Fatal("404 placeholder not wired to Tencent charity 404 (new entry)")
	}
}

func TestGenConfErrorPage(t *testing.T) {
	staticConf := genConf(&Site{Name: "s", Type: "static", Root: siteRootBase + "/s"})
	if !strings.Contains(staticConf, "error_page 404 /404.html;") {
		t.Fatal("static conf missing error_page 404 /404.html")
	}
	if !strings.Contains(staticConf, "try_files $uri $uri/ =404;") {
		t.Fatal("static conf must fall through to 404, not index.html")
	}
	if strings.Contains(staticConf, "try_files $uri $uri/ /index.html") {
		t.Fatal("static conf must not fall back to index.html")
	}
	phpConf := genConf(&Site{Name: "p", Type: "php", Root: siteRootBase + "/p"})
	if !strings.Contains(phpConf, "error_page 404 /404.html;") {
		t.Fatal("php conf missing error_page 404 /404.html")
	}
	if !strings.Contains(phpConf, "try_files $uri $uri/ /index.php?$query_string;") {
		t.Fatal("php conf framework fallback changed")
	}
	proxyConf := genConf(&Site{Name: "x", Type: "proxy", Upstream: "http://127.0.0.1:8080"})
	if strings.Contains(proxyConf, "error_page") {
		t.Fatal("proxy conf must not gain error_page")
	}
}

func TestAtomicConfigWriteFailurePreservesOldFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "site.conf")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	// 无效目标目录导致 rename 失败，旧文件和暂存清理均可验证，不用 chmod 模拟权限。
	dir := filepath.Join(filepath.Dir(path), "destination")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := atomicConfigWrite(dir, []byte("new"), 0o600); err == nil {
		t.Fatal("expected rename failure")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "old" {
		t.Fatalf("old changed: %s %v", data, err)
	}
	stages, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".site-stage-*"))
	if len(stages) != 0 {
		t.Fatalf("staging leaked: %v", stages)
	}
}

func newLogFormatModule(t *testing.T, confd string, run func(args ...string) error) *Module {
	t.Helper()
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
	m.runtime = &siteRuntime{dir: confd, run: run, write: os.WriteFile}
	return m
}

// 回归：替换模板必须是 ${1}access_log，写成 $1access_log 会被 Go 当作变量名
// "1access_log"（不存在）替换为空串，access_log 关键字丢失 → nginx unknown
// directive，启动自愈永远失败回滚（v0.42.68~v0.42.79 实际故障）。
func TestEnsureLogFormatUpgradesLegacyAccessLog(t *testing.T) {
	confd := t.TempDir()
	conf := filepath.Join(confd, "clupanel_panel-proxy.conf")
	orig := "server {\n    listen 443 ssl;\n    access_log /var/log/nginx/clupanel_panel-proxy.access.log;\n}\n"
	if err := os.WriteFile(conf, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	upgraded := "server {\n    listen 443 ssl;\n    access_log /var/log/nginx/clupanel_panel-proxy.access.log clupanel;\n}\n"
	var calls [][]string
	m := newLogFormatModule(t, confd, func(args ...string) error {
		calls = append(calls, args)
		if args[0] == "-t" {
			// nginx -t 读到的必须是已升级且 access_log 关键字完好的配置
			data, err := os.ReadFile(conf)
			if err != nil || string(data) != upgraded {
				t.Fatalf("nginx -t saw broken/missing upgrade: %q %v", data, err)
			}
		}
		return nil
	})
	if err := m.EnsureLogFormat(); err != nil {
		t.Fatalf("upgrade failed: %v", err)
	}
	data, err := os.ReadFile(conf)
	if err != nil || string(data) != upgraded {
		t.Fatalf("conf not upgraded: %q %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(confd, logFormatFile)); err != nil || !strings.Contains(string(data), "log_format clupanel") {
		t.Fatalf("log format file missing: %q %v", data, err)
	}
	if len(calls) != 2 || calls[0][0] != "-t" || calls[1][0] != "-s" {
		t.Fatalf("unexpected nginx calls: %v", calls)
	}
	// 幂等：已升级的 conf 不再命中正则，第二次调用无 nginx 调用、无变更
	before := len(calls)
	if err := m.EnsureLogFormat(); err != nil {
		t.Fatalf("second run failed: %v", err)
	}
	if len(calls) != before {
		t.Fatalf("second run not idempotent: %v", calls)
	}
}

func TestEnsureLogFormatRollsBackWhenNginxTestFails(t *testing.T) {
	confd := t.TempDir()
	conf := filepath.Join(confd, "clupanel_legacy.conf")
	orig := "server {\n    access_log /var/log/nginx/clupanel_legacy.access.log;\n}\n"
	if err := os.WriteFile(conf, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	stale := "log_format clupanel 'outdated';\n"
	if err := os.WriteFile(filepath.Join(confd, logFormatFile), []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newLogFormatModule(t, confd, func(args ...string) error {
		if args[0] == "-t" {
			return errors.New("nginx -t 失败(exit 1): unknown directive")
		}
		return nil
	})
	err := m.EnsureLogFormat()
	if err == nil || !strings.Contains(err.Error(), "已回滚") {
		t.Fatalf("expected rollback error, got %v", err)
	}
	data, err2 := os.ReadFile(conf)
	if err2 != nil || string(data) != orig {
		t.Fatalf("site conf not restored: %q %v", data, err2)
	}
	if data, err2 := os.ReadFile(filepath.Join(confd, logFormatFile)); err2 != nil || string(data) != stale {
		t.Fatalf("log format file not restored: %q %v", data, err2)
	}
}

func TestEnsureLogFormatSkipsWithoutNginxConfDir(t *testing.T) {
	called := false
	m := newLogFormatModule(t, filepath.Join(t.TempDir(), "no-such-confd"), func(args ...string) error {
		called = true
		return nil
	})
	if err := m.EnsureLogFormat(); err != nil {
		t.Fatalf("expected silent skip, got %v", err)
	}
	if called {
		t.Fatal("nginx invoked without conf.d")
	}
}
