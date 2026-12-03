package appstore

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"cnb.cool/hanyuxin/panel/internal/archive"
)

func dataTestWrite(t *testing.T, p, s string) {
	t.Helper()
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, []byte(s), 0600); e != nil {
		t.Fatal(e)
	}
}
func dataTestRead(t *testing.T, p string) string {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
func dataTestCopy(src, dst string) error {
	return filepath.Walk(src, func(p string, fi os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		rel, e := filepath.Rel(src, p)
		if e != nil {
			return e
		}
		target := filepath.Join(dst, rel)
		if fi.IsDir() {
			return os.MkdirAll(target, fi.Mode().Perm())
		}
		b, e := os.ReadFile(p)
		if e != nil {
			return e
		}
		return os.WriteFile(target, b, fi.Mode().Perm())
	})
}
func dataTestTar(src, out string) error {
	f, e := os.Create(out)
	if e != nil {
		return e
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	e = filepath.Walk(src, func(p string, fi os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		if fi.IsDir() {
			return nil
		}
		rel, e := filepath.Rel(src, p)
		if e != nil {
			return e
		}
		h, e := tar.FileInfoHeader(fi, "")
		if e != nil {
			return e
		}
		h.Name = filepath.ToSlash(rel)
		if e = tw.WriteHeader(h); e != nil {
			return e
		}
		r, e := os.Open(p)
		if e != nil {
			return e
		}
		_, e = io.Copy(tw, r)
		return errors.Join(e, r.Close())
	})
	return errors.Join(e, tw.Close(), gz.Close(), f.Close())
}

type offlineDocker struct {
	t                                        *testing.T
	m                                        *Module
	config                                   string
	volumes                                  map[string]string
	calls                                    []string
	failUp, failImport, failCopy, failExport bool
}

func (d *offlineDocker) run(_ string, _ time.Duration, cmd string, args ...string) (string, int, error) {
	d.calls = append(d.calls, cmd+" "+strings.Join(args, " "))
	fail := func(s string) (string, int, error) { return "", 1, errors.New(s) }
	if cmd == "cp" {
		src := filepath.Clean(strings.TrimSuffix(args[1], "/."))
		dst := filepath.Clean(args[2])
		if d.failCopy && strings.Contains(src, "incoming") {
			d.failCopy = false
			dataTestWrite(d.t, filepath.Join(dst, "partial"), "partial")
			return fail("copy injected")
		}
		if e := dataTestCopy(src, dst); e != nil {
			return "", 1, e
		}
		return "", 0, nil
	}
	if cmd != "docker" {
		return fail("unexpected command " + cmd)
	}
	if args[0] == "compose" {
		for _, a := range args {
			switch a {
			case "config":
				return d.config, 0, nil
			case "ps":
				return "", 0, nil
			case "stop", "down":
				return "", 0, nil
			case "up":
				if d.failUp {
					d.failUp = false
					dataTestWrite(d.t, filepath.Join(d.m.dir("demo"), "data", "value"), "changed-by-failed-up")
					for _, p := range d.volumes {
						dataTestWrite(d.t, filepath.Join(p, "value"), "changed-by-failed-up")
					}
					return fail("startup injected")
				}
				return "", 0, nil
			}
		}
	}
	if args[0] == "volume" {
		switch args[1] {
		case "inspect":
			if _, ok := d.volumes[args[2]]; !ok {
				return fail("volume missing")
			}
			return "[]", 0, nil
		case "ls":
			names := []string{}
			for n := range d.volumes {
				names = append(names, n)
			}
			sort.Strings(names)
			return strings.Join(names, "\n"), 0, nil
		case "rm":
			delete(d.volumes, args[2])
			return "", 0, nil
		}
	}
	if args[0] == "run" {
		mounts := map[string]string{}
		for i, a := range args {
			if a == "--mount" {
				parts := strings.Split(args[i+1], ",")
				var src, dst string
				for _, p := range parts {
					if strings.HasPrefix(p, "src=") {
						src = strings.TrimPrefix(p, "src=")
					}
					if strings.HasPrefix(p, "dst=") {
						dst = strings.TrimPrefix(p, "dst=")
					}
				}
				mounts[dst] = src
			}
		}
		if source, ok := mounts["/source"]; ok {
			if d.failExport {
				return fail("export injected")
			}
			var file string
			for _, a := range args {
				if strings.HasPrefix(a, "/backup/") {
					file = filepath.Join(mounts["/backup"], strings.TrimPrefix(a, "/backup/"))
				}
			}
			if p, ok := d.volumes[source]; ok {
				if e := dataTestTar(p, file); e != nil {
					return "", 1, e
				}
				return "", 0, nil
			}
			return fail("unknown volume")
		}
		if target, ok := mounts["/target"]; ok {
			p, exists := d.volumes[target]
			if !exists {
				return fail("unknown target")
			}
			if e := os.RemoveAll(p); e != nil {
				return "", 1, e
			}
			if d.failImport {
				d.failImport = false
				dataTestWrite(d.t, filepath.Join(p, "value"), "partial-import")
				return fail("volume import injected")
			}
			if e := archive.UnTarGz(mounts["/volume.tar.gz"], p); e != nil {
				return "", 1, e
			}
			return "", 0, nil
		}
	}
	return fail("unexpected docker args: " + strings.Join(args, " "))
}

func newOfflineDocker(t *testing.T, withVolume bool) (*Module, *offlineDocker) {
	t.Helper()
	root := t.TempDir()
	m := &Module{dataDir: root}
	d := &offlineDocker{t: t, m: m, volumes: map[string]string{}, config: `{"name":"demo","services":{"app":{}},"volumes":{}}`}
	m.dataCommand = d.run
	dataTestWrite(t, m.composeFile("demo"), "old-compose")
	dataTestWrite(t, filepath.Join(m.dir("demo"), "data", "value"), "A")
	if withVolume {
		d.config = `{"name":"demo","services":{"app":{"volumes":[{"type":"volume","source":"db"}]}},"volumes":{"db":{"name":"custom-db"}}}`
		p := filepath.Join(root, "fake-docker-volume")
		dataTestWrite(t, filepath.Join(p, "value"), "A")
		d.volumes["custom-db"] = p
	}
	return m, d
}
func offlineBackup(t *testing.T, m *Module) string {
	t.Helper()
	root := t.TempDir()
	stage := filepath.Join(root, "stage")
	if _, e := m.stageAppBackup(context.Background(), "demo", stage); e != nil {
		t.Fatal(e)
	}
	out := filepath.Join(root, "demo.tar.gz")
	if e := packAppBackup(context.Background(), stage, out); e != nil {
		t.Fatal(e)
	}
	return out
}

func TestComposeActualVolumeMapping(t *testing.T) {
	for _, tc := range []struct{ name, json, want string }{
		{"project-prefix", `{"name":"myproject","services":{"db":{"volumes":[{"type":"volume","source":"data"}]}},"volumes":{"data":{"name":"myproject_data"}}}`, "myproject_data"},
		{"custom-external", `{"name":"myproject","services":{"db":{"volumes":[{"type":"volume","source":"data"}]}},"volumes":{"data":{"name":"custom-storage","external":true}}}`, "custom-storage"},
		{"no-volumes", `{"name":"myproject","services":{"web":{"volumes":[{"type":"bind","source":"/tmp/data"}]}},"volumes":{}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, e := composeVolumeMapping([]byte(tc.json))
			if e != nil {
				t.Fatal(e)
			}
			if tc.want == "" {
				if len(v) != 0 {
					t.Fatal(v)
				}
			} else if len(v) != 1 || v[0].Name != tc.want {
				t.Fatal(v)
			}
		})
	}
	for _, bad := range []string{`not-json`, `{"services":{"db":{"volumes":[{"type":"volume","source":"data"}]}},"volumes":{"data":{}}}`, `{"services":{"db":{"volumes":[{"type":"volume"}]}}}`} {
		if _, e := composeVolumeMapping([]byte(bad)); e == nil {
			t.Fatalf("accepted: %s", bad)
		}
	}
}

func TestAppBackupOfflineRoundTripAndRollback(t *testing.T) {
	for _, mode := range []string{"success", "no-volumes", "copy-failure", "volume-failure", "startup-failure"} {
		t.Run(mode, func(t *testing.T) {
			m, d := newOfflineDocker(t, mode != "no-volumes")
			backup := offlineBackup(t, m)
			dataTestWrite(t, filepath.Join(m.dir("demo"), "data", "value"), "B")
			for _, p := range d.volumes {
				dataTestWrite(t, filepath.Join(p, "value"), "B")
				dataTestWrite(t, filepath.Join(p, "new-after-backup"), "remove-on-restore")
			}
			d.failCopy = mode == "copy-failure"
			d.failImport = mode == "volume-failure"
			d.failUp = mode == "startup-failure"
			rollback, e := m.restoreAppBackup(context.Background(), "demo", backup)
			want := "A"
			if strings.HasSuffix(mode, "failure") {
				want = "B"
				if e == nil {
					t.Fatal("failure reported success")
				}
			} else if e != nil {
				t.Fatal(e)
			}
			if got := dataTestRead(t, filepath.Join(m.dir("demo"), "data", "value")); got != want {
				t.Fatalf("bind=%s want %s", got, want)
			}
			for _, p := range d.volumes {
				if got := dataTestRead(t, filepath.Join(p, "value")); got != want {
					t.Fatalf("volume=%s want %s", got, want)
				}
				_, statErr := os.Stat(filepath.Join(p, "new-after-backup"))
				if want == "A" && !os.IsNotExist(statErr) {
					t.Fatal("volume restore overlaid instead of replaced")
				}
				if want == "B" && statErr != nil {
					t.Fatal("rollback lost later files")
				}
			}
			if rollback == "" {
				t.Fatal("no rollback archive")
			}
			unpack := filepath.Join(t.TempDir(), "verify")
			if e := archive.UnTarGz(rollback, unpack); e != nil {
				t.Fatal(e)
			}
			if _, e := m.validateAppBackup(unpack, "demo"); e != nil {
				t.Fatalf("rollback incomplete: %v", e)
			}
		})
	}
}

func TestAppBackupRejectsMissingAndCorruptVolumesBeforeStop(t *testing.T) {
	for _, mode := range []string{"missing-file", "missing-manifest-entry", "checksum", "corrupt-archive", "legacy-layout"} {
		t.Run(mode, func(t *testing.T) {
			m, d := newOfflineDocker(t, true)
			stage := t.TempDir()
			mf, e := m.stageAppBackup(context.Background(), "demo", stage)
			if e != nil {
				t.Fatal(e)
			}
			file := volumeArchive(stage, mf.Volumes[0])
			switch mode {
			case "missing-file":
				if e = os.Remove(file); e != nil {
					t.Fatal(e)
				}
			case "missing-manifest-entry":
				mf.Volumes = nil
			case "checksum":
				dataTestWrite(t, file, "bad")
			case "corrupt-archive":
				dataTestWrite(t, file, "bad")
				mf.Volumes[0].SHA256, e = fileDigest(file)
				if e != nil {
					t.Fatal(e)
				}
			case "legacy-layout":
				if e = os.Remove(filepath.Join(stage, "manifest.json")); e != nil {
					t.Fatal(e)
				}
			}
			if mode != "legacy-layout" {
				b, _ := json.Marshal(mf)
				if e = os.WriteFile(filepath.Join(stage, "manifest.json"), b, 0600); e != nil {
					t.Fatal(e)
				}
			}
			d.calls = nil
			if _, e = m.validateAppBackup(stage, "demo"); e == nil {
				t.Fatal("invalid backup accepted")
			}
			for _, call := range d.calls {
				if strings.Contains(call, " stop") || strings.Contains(call, " run ") {
					t.Fatalf("destructive call before validation: %s", call)
				}
			}
		})
	}
}

func TestMissingActualVolumeNeverExportsNewEmptyVolume(t *testing.T) {
	m, d := newOfflineDocker(t, true)
	delete(d.volumes, "custom-db")
	_, e := m.stageAppBackup(context.Background(), "demo", t.TempDir())
	if e == nil {
		t.Fatal("missing volume accepted")
	}
	for _, c := range d.calls {
		if strings.HasPrefix(c, "docker run") {
			t.Fatal("missing volume mounted (would create an empty volume)")
		}
	}
}

func TestComposeReinstallOfflinePreservesOriginalData(t *testing.T) {
	for _, withVolume := range []bool{false, true} {
		t.Run(fmt.Sprint(withVolume), func(t *testing.T) {
			m, d := newOfflineDocker(t, withVolume)
			oldCompose := dataTestRead(t, m.composeFile("demo"))
			oldValue := dataTestRead(t, filepath.Join(m.dir("demo"), "data", "value"))
			d.failUp = true
			_, e := m.installComposeData("demo", "new-compose")
			if e == nil || !strings.Contains(e.Error(), "安装未完成") {
				t.Fatalf("err=%v", e)
			}
			if got := dataTestRead(t, m.composeFile("demo")); got != oldCompose {
				t.Fatalf("old compose changed: %s", got)
			}
			if got := dataTestRead(t, filepath.Join(m.dir("demo"), "data", "value")); got != oldValue {
				t.Fatalf("old bind data changed: %s", got)
			}
			for _, p := range d.volumes {
				if got := dataTestRead(t, filepath.Join(p, "value")); got != "A" {
					t.Fatalf("old volume changed: %s", got)
				}
			}
		})
	}
}

func TestComposeInstallFailureRemovesOnlyNewDirectory(t *testing.T) {
	m, d := newOfflineDocker(t, false)
	if e := os.RemoveAll(m.dir("demo")); e != nil {
		t.Fatal(e)
	}
	d.failUp = true
	if _, e := m.installComposeData("demo", "new-compose"); e == nil {
		t.Fatal("failure reported success")
	}
	if _, e := os.Stat(m.dir("demo")); !os.IsNotExist(e) {
		t.Fatalf("new directory not cleaned: %v", e)
	}
}

func TestComposeBindGuardAllowsSocketAndReadOnly(t *testing.T) {
	dir := t.TempDir()
	inside := filepath.Join(dir, "data")
	if e := os.MkdirAll(inside, 0o755); e != nil {
		t.Fatal(e)
	}
	vols := []composeServiceVolume{
		{Type: "bind", Source: "/etc/localtime", ReadOnly: true},
		{Type: "bind", Source: inside},
		{Type: "volume", Source: "data"},
	}
	if runtime.GOOS != "windows" {
		sock := filepath.Join(t.TempDir(), "docker.sock")
		ln, err := net.Listen("unix", sock)
		if err != nil {
			t.Skipf("unix socket unavailable: %v", err)
		}
		// Close() 默认 unlink socket 文件，validateComposeBinds 会因此拒判；
		// 保持监听到测试结束（也贴近真实 docker.sock 常驻形态）。
		t.Cleanup(func() { _ = ln.Close() })
		vols = append([]composeServiceVolume{{Type: "bind", Source: sock}}, vols...)
	}
	cfg := resolvedCompose{Services: map[string]struct {
		Volumes []composeServiceVolume `json:"volumes"`
	}{
		"app": {Volumes: vols},
	}}
	if e := validateComposeBinds(dir, cfg); e != nil {
		t.Fatalf("socket/read-only/instance binds must pass: %v", e)
	}
	svc := cfg.Services["app"]
	svc.Volumes = append(svc.Volumes,
		composeServiceVolume{Type: "bind", Source: filepath.Join(filepath.Dir(dir), "outside")})
	cfg.Services["app"] = svc
	if e := validateComposeBinds(dir, cfg); e == nil || !strings.Contains(e.Error(), "不支持自动安全回滚") {
		t.Fatalf("writable external bind must fail: %v", e)
	}
}
