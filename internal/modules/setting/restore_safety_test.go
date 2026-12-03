package setting

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"cnb.cool/hanyuxin/panel/internal/config"
	"github.com/gin-gonic/gin"
)

func restoreTestWrite(t *testing.T, p, s string) {
	t.Helper()
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, []byte(s), 0600); e != nil {
		t.Fatal(e)
	}
}
func restoreTestBash(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		return "C:/Program Files/Git/bin/bash.exe"
	}
	p, e := exec.LookPath("bash")
	if e != nil {
		t.Skip("bash unavailable")
	}
	return p
}

func TestRestoreWorkerOfflineFailures(t *testing.T) {
	for _, tc := range []struct {
		name, inject, start string
		wantSuccess         bool
	}{
		{"success", "", ":", true},
		{"copy", "cp() { return 1; }\n", ":", false},
		{"verify", "diff() { return 1; }\n", ":", false},
		{"startup", "", "if [ ! -e start-attempt ]; then touch start-attempt; return 1; fi", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			data := filepath.Join(root, "data")
			cfg := filepath.Join(root, "config.yaml")
			task := filepath.Join(data, "restore-tasks", "task-123")
			for _, p := range []string{filepath.Join(data, "restore.lock"), filepath.Join(task, "check", "certs-managed")} {
				if e := os.MkdirAll(p, 0700); e != nil {
					t.Fatal(e)
				}
			}
			originals := map[string]string{cfg: "old-config", filepath.Join(data, "panel.db"): "old-db", filepath.Join(data, "panel.db-wal"): "old-wal", filepath.Join(data, "panel.db-shm"): "old-shm", filepath.Join(data, "certs-managed", "cert.pem"): "old-cert"}
			for p, s := range originals {
				restoreTestWrite(t, p, s)
			}
			for p, s := range map[string]string{"panel.db": "new-db", "config.yaml": "new-config", "certs-managed/cert.pem": "new-cert"} {
				restoreTestWrite(t, filepath.Join(task, "check", p), s)
			}
			script := buildRestoreScript(task, cfg, data, []string{"db", "config", "certs"}, ":", tc.start)
			script = strings.Replace(script, "umask 077", "sleep() { :; }\n"+tc.inject+"umask 077", 1)
			file := filepath.Join(root, "worker.sh")
			restoreTestWrite(t, file, script)
			cmd := exec.Command(restoreTestBash(t), filepath.ToSlash(file))
			cmd.Dir = root
			out, err := cmd.CombinedOutput()
			if tc.wantSuccess && err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			if !tc.wantSuccess && err == nil {
				t.Fatal("injected failure reported success")
			}
			state, e := os.ReadFile(filepath.Join(task, "status"))
			if e != nil {
				t.Fatal(e)
			}
			want := "failure"
			if tc.wantSuccess {
				want = "success"
			}
			if strings.TrimSpace(string(state)) != want {
				t.Fatalf("state=%s", state)
			}
			if !tc.wantSuccess {
				for p, s := range originals {
					b, e := os.ReadFile(p)
					if e != nil || string(b) != s {
						t.Fatalf("original changed %s: %q %v", p, b, e)
					}
				}
			} else {
				for _, p := range []string{filepath.Join(data, "panel.db-wal"), filepath.Join(data, "panel.db-shm")} {
					if _, e := os.Stat(p); !os.IsNotExist(e) {
						t.Fatalf("stale SQLite sidecar: %s", p)
					}
				}
				b, _ := os.ReadFile(filepath.Join(data, "certs-managed", "cert.pem"))
				if string(b) != "new-cert" {
					t.Fatalf("cert=%s", b)
				}
			}
			if _, e := os.Stat(filepath.Join(data, "restore.lock")); !os.IsNotExist(e) {
				t.Fatalf("lock not released: %v", e)
			}
		})
	}
}

func TestStaleRestoreLockReconcile(t *testing.T) {
	setup := func(t *testing.T, applied bool, active int) (*Module, string) {
		t.Helper()
		root := t.TempDir()
		data := filepath.Join(root, "data")
		task := filepath.Join(data, "restore-tasks", "task-123")
		for _, p := range []string{filepath.Join(data, "restore.lock"), task} {
			if e := os.MkdirAll(p, 0700); e != nil {
				t.Fatal(e)
			}
		}
		restoreTestWrite(t, filepath.Join(task, "status"), "running")
		if applied {
			restoreTestWrite(t, filepath.Join(task, "applied-0"), "1")
		}
		m := &Module{cfg: &config.Config{DataDir: data}, restoreCommand: func(_ string, _ time.Duration, cmd string, args ...string) (string, int, error) {
			if cmd != "systemctl" || len(args) == 0 || args[0] != "is-active" {
				return "", 1, errors.New("unexpected execution: " + cmd)
			}
			return "", active, nil
		}}
		return m, data
	}

	t.Run("dead worker without mutations releases lock", func(t *testing.T) {
		m, data := setup(t, false, 1)
		dir, release, err := m.reserveRestore()
		if err != nil {
			t.Fatalf("stale lock not recovered: %v", err)
		}
		release()
		if dir == "" {
			t.Fatal("no task dir")
		}
		b, e := os.ReadFile(filepath.Join(data, "restore-tasks", "task-123", "status"))
		if e != nil || strings.TrimSpace(string(b)) != "interrupted" {
			t.Fatalf("status=%q err=%v", b, e)
		}
	})

	t.Run("mutated worker keeps lock for manual recovery", func(t *testing.T) {
		m, data := setup(t, true, 1)
		_, release, err := m.reserveRestore()
		if release != nil {
			release()
		}
		if err == nil || !strings.Contains(err.Error(), "中断") {
			t.Fatalf("expected interrupted hint, got %v", err)
		}
		if _, e := os.Stat(filepath.Join(data, "restore.lock")); e != nil {
			t.Fatalf("lock must survive mutated recovery: %v", e)
		}
		b, _ := os.ReadFile(filepath.Join(data, "restore-tasks", "task-123", "status"))
		if strings.TrimSpace(string(b)) != "interrupted" {
			t.Fatalf("status=%q", b)
		}
	})

	t.Run("live worker is left alone", func(t *testing.T) {
		m, data := setup(t, false, 0)
		_, release, err := m.reserveRestore()
		if release != nil {
			release()
		}
		if err == nil || !strings.Contains(err.Error(), "正在执行") {
			t.Fatalf("expected live-worker hint, got %v", err)
		}
		b, _ := os.ReadFile(filepath.Join(data, "restore-tasks", "task-123", "status"))
		if strings.TrimSpace(string(b)) != "running" {
			t.Fatalf("status=%q", b)
		}
	})
}

func TestPanelRestoreHTTPTransfersOwnershipAndExcludesConcurrentTask(t *testing.T) {
	gin.SetMode(gin.TestMode)
	root := t.TempDir()
	cfgPath := filepath.Join(root, "config.yaml")
	content := "server:\n  listen: ':12345'\ndata_dir: " + filepath.ToSlash(root) + "\n"
	restoreTestWrite(t, cfgPath, content)
	var launched string
	m := &Module{cfg: &config.Config{DataDir: root, Path: cfgPath}, restoreCommand: func(_ string, _ time.Duration, cmd string, args ...string) (string, int, error) {
		if cmd == "systemctl" {
			return "", 0, nil
		}
		if cmd != "systemd-run" {
			return "", 1, errors.New("unexpected execution")
		}
		launched = filepath.Dir(args[len(args)-1])
		return "", 0, nil
	}}
	router := gin.New()
	router.POST("/restore", m.panelRestore)
	request := func() *httptest.ResponseRecorder {
		var z bytes.Buffer
		zw := zip.NewWriter(&z)
		w, e := zw.Create("config.yaml")
		if e != nil {
			t.Fatal(e)
		}
		_, _ = w.Write([]byte(content))
		if e = zw.Close(); e != nil {
			t.Fatal(e)
		}
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		part, e := mw.CreateFormFile("file", "restore.zip")
		if e != nil {
			t.Fatal(e)
		}
		_, _ = part.Write(z.Bytes())
		_ = mw.WriteField("items", "config")
		_ = mw.Close()
		req := httptest.NewRequest("POST", "/restore", &b)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	res := request()
	if res.Code != 200 {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	var body struct {
		Data struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	if e := json.Unmarshal(res.Body.Bytes(), &body); e != nil {
		t.Fatal(e)
	}
	if body.Data.Status != "accepted" {
		t.Fatalf("not accepted: %s", res.Body.String())
	}
	if launched == "" {
		t.Fatal("not dispatched")
	}
	if _, e := os.Stat(filepath.Join(launched, "check", "config.yaml")); e != nil {
		t.Fatalf("HTTP return deleted source: %v", e)
	}
	res = request()
	var rejected struct { Code int `json:"code"` }
	if err := json.Unmarshal(res.Body.Bytes(), &rejected); err != nil || rejected.Code != 409 {
		t.Fatalf("concurrent restore admitted: %d %s", res.Code, res.Body.String())
	}
}

func TestPanelRestoreValidationOffline(t *testing.T) {
	root := t.TempDir()
	cfg := &config.Config{DataDir: root}
	if e := validatePanelRestore(root, []string{"bogus"}, cfg); e == nil {
		t.Fatal("unknown item accepted")
	}
	restoreTestWrite(t, filepath.Join(root, "panel.db"), "not sqlite")
	if e := validatePanelRestore(root, []string{"db"}, cfg); e == nil {
		t.Fatal("corrupt DB accepted")
	}
	if e := os.Remove(filepath.Join(root, "panel.db")); e != nil {
		t.Fatal(e)
	}
	db, e := sql.Open("sqlite", filepath.Join(root, "panel.db"))
	if e != nil {
		t.Fatal(e)
	}
	_, e = db.Exec("CREATE TABLE sample (id INTEGER)")
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	if e = validatePanelRestore(root, []string{"db"}, cfg); e != nil {
		t.Fatal(e)
	}
	restoreTestWrite(t, filepath.Join(root, "config.yaml"), "server: [invalid")
	if e = validatePanelRestore(root, []string{"config"}, cfg); e == nil {
		t.Fatal("invalid YAML accepted")
	}
	restoreTestWrite(t, filepath.Join(root, "certs-managed", "example", "fullchain.pem"), "broken cert")
	if e = validatePanelRestore(root, []string{"certs"}, cfg); e == nil {
		t.Fatal("invalid certificate accepted")
	}
}
