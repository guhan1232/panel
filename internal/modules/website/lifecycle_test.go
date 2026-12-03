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
	f := &siteFixture{m: m, old: s, active: filepath.Join(dir, "hanyuxin_"+s.Name+".conf")}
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
	m.runtime = &siteRuntime{dir: dir, run: f.run, write: atomicConfigWrite}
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
	if _, err := os.Stat(filepath.Join(f.m.runtime.dir, "hanyuxin_new-site.conf")); !os.IsNotExist(err) {
		t.Fatal("new config leaked")
	}
	f.assertOld(t)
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
