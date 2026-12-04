package filem

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"cnb.cool/hanyuxin/panel/internal/audit"
	"cnb.cool/hanyuxin/panel/internal/auth"
	"cnb.cool/hanyuxin/panel/internal/config"
	"cnb.cool/hanyuxin/panel/internal/core"
	"github.com/gin-gonic/gin"
)

func fileRouter(t *testing.T, readonly bool) (*gin.Engine, *Module, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	base := t.TempDir()
	data := filepath.Join(base, "data")
	db, err := core.OpenDB(data)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	cfg := &config.Config{DataDir: data}
	cfg.Server.Secret = strings.Repeat("ab", 32)
	svc := auth.New(db, cfg)
	if err := auth.SaveTokenRecord(db, &auth.APITokenRec{Token: "files-test", Mode: "custom", Scopes: []string{"files"}, ReadOnly: readonly}); err != nil {
		t.Fatal(err)
	}
	m := New(data, filepath.Join(base, "config.yaml"))
	r := gin.New()
	r.Use(audit.Middleware(audit.New(db, data)))
	m.Register(r.Group("/api", svc.Middleware(), svc.RequireRole(auth.RoleAdmin, auth.RoleOperator)))
	return r, m, base
}

// 业务错误遵循面板 HTTP 200 + code 协议；鉴权错误使用 HTTP 状态。
func fileCode(w *httptest.ResponseRecorder) int {
	if w.Code != 200 { return w.Code }
	var envelope struct { Code int `json:"code"` }
	if json.Unmarshal(w.Body.Bytes(), &envelope) == nil && envelope.Code != 0 { return envelope.Code }
	return 200
}

func fileRequest(r *gin.Engine, method, route string, raw []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/files/"+route, bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer files-test")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}
func fileJSON(r *gin.Engine, route string, value any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(value)
	return fileRequest(r, "POST", route, raw)
}
func putFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}
func digest(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }

func TestListRootDirectory(t *testing.T) {
	r, _, base := fileRouter(t, false)
	root := filepath.VolumeName(base) + string(filepath.Separator)
	w := fileRequest(r, "GET", "list?path="+url.QueryEscape(root), nil)
	if fileCode(w) != 200 {
		t.Fatalf("根目录列表失败: %d %s", fileCode(w), w.Body.String())
	}
	var response struct {
		Data struct {
			Path  string  `json:"path"`
			Items []Entry `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Data.Path != root {
		t.Fatalf("根目录路径被改写: got %q want %q", response.Data.Path, root)
	}
}

func TestChunkRoutesThroughAudit(t *testing.T) {
	r, m, base := fileRouter(t, false)
	target := filepath.Join(base, "result.bin")
	putFile(t, target, []byte("OLD"))
	id := strings.Repeat("a", 32)
	var all []byte
	for i, n := range []int{8191, 8192, 8193, 65536} {
		data := bytes.Repeat([]byte{byte('a' + i)}, n)
		all = append(all, data...)
		route := fmt.Sprintf("upload-chunk?path=%s&upload_id=%s&index=%d&sha256=%s", url.QueryEscape(target), id, i, digest(data))
		w := fileRequest(r, "POST", route, data)
		if fileCode(w) != 200 {
			t.Fatalf("上传 %d: %d %s", n, fileCode(w), w.Body.String())
		}
		part, err := os.ReadFile(filepath.Join(m.chunksDir(), id, fmt.Sprintf("%06d.part", i)))
		if err != nil || !bytes.Equal(part, data) {
			t.Fatalf("分片 %d 被截断: %v", n, err)
		}
	}
	finish := map[string]any{"path": target, "upload_id": id, "total": 4, "size": len(all), "sha256": digest(all)}
	for _, bad := range []map[string]any{
		{"path": target, "upload_id": id, "total": 5},
		{"path": target, "upload_id": id, "total": 4, "size": len(all) + 1},
		{"path": target, "upload_id": id, "total": 4, "sha256": strings.Repeat("0", 64)},
	} {
		w := fileJSON(r, "upload-finish", bad)
		if fileCode(w) == 200 {
			t.Fatal("损坏合并错误成功")
		}
		got, _ := os.ReadFile(target)
		if string(got) != "OLD" {
			t.Fatal("失败覆盖旧目标")
		}
	}
	partName := filepath.Join(m.chunksDir(), id, "000000.part")
	original, _ := os.ReadFile(partName)
	corrupt := append([]byte(nil), original...)
	corrupt[0] ^= 1
	putFile(t, partName, corrupt)
	if w := fileJSON(r, "upload-finish", finish); fileCode(w) == 200 {
		t.Fatal("同长度损坏未检查摘要")
	}
	got, _ := os.ReadFile(target)
	if string(got) != "OLD" {
		t.Fatal("损坏覆盖旧目标")
	}
	putFile(t, partName, original)
	w := fileJSON(r, "upload-finish", finish)
	if fileCode(w) != 200 {
		t.Fatalf("合并: %d %s", fileCode(w), w.Body.String())
	}
	got, _ = os.ReadFile(target)
	if !bytes.Equal(got, all) {
		t.Fatal("最终长度/摘要不一致")
	}
	if !strings.Contains(w.Body.String(), digest(all)) {
		t.Fatal("缺少最终摘要")
	}
}

func TestChunkRejectsLengthDigestAndIndex(t *testing.T) {
	r, _, base := fileRouter(t, false)
	target := filepath.Join(base, "old.bin")
	putFile(t, target, []byte("OLD"))
	id := strings.Repeat("b", 32)
	for _, tc := range []struct {
		index, extra string
		length       int64
	}{
		{"0", "", 10}, {"0", "", 2}, {"0", "", -1}, {"0", "", (64 << 20) + 1},
		{"0", "&sha256=" + strings.Repeat("0", 64), 4}, {"-1", "", 4}, {"../x", "", 4}, {"4096", "", 4},
	} {
		route := "/api/files/upload-chunk?path=" + url.QueryEscape(target) + "&upload_id=" + id + "&index=" + url.QueryEscape(tc.index) + tc.extra
		req := httptest.NewRequest("POST", route, strings.NewReader("DATA"))
		req.ContentLength = tc.length
		req.Header.Set("Authorization", "Bearer files-test")
		req.Header.Set("Content-Type", "application/octet-stream")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if fileCode(w) != 400 {
			t.Fatalf("应拒绝 %+v: %d %s", tc, fileCode(w), w.Body.String())
		}
		got, _ := os.ReadFile(target)
		if string(got) != "OLD" {
			t.Fatal("失败修改旧目标")
		}
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("当前平台不能建立临时软链: %v", err)
	}
}

func TestFileRoutesRealTargetsAndReadOnly(t *testing.T) {
	r, m, base := fileRouter(t, true)
	secret := filepath.Join(base, "config.yaml")
	putFile(t, secret, []byte("PRIVATE_TEST_SECRET"))
	normal := filepath.Join(base, "normal.txt")
	putFile(t, normal, []byte("NORMAL"))
	mc := filepath.Join(m.dataDir, "mcservers", "demo", "logs", "latest.log")
	putFile(t, mc, []byte("MC_LOG"))
	for _, p := range []string{normal, mc} {
		for _, route := range []string{"read", "download"} {
			w := fileRequest(r, "GET", route+"?path="+url.QueryEscape(p), nil)
			if fileCode(w) != 200 {
				t.Fatalf("正常/MC 访问失败: %s %s", p, w.Body.String())
			}
		}
	}
	if w := fileJSON(r, "save", map[string]any{"path": normal, "content": "WRITE"}); fileCode(w) != 403 {
		t.Fatal("只读 files Token 可写")
	}
	link := filepath.Join(base, "link.txt")
	symlink(t, secret, link)
	mcLink := filepath.Join(filepath.Dir(mc), "link.txt")
	symlink(t, secret, mcLink)
	parentLink := filepath.Join(base, "parent-link")
	symlink(t, m.dataDir, parentLink)
	for _, p := range []string{secret, link, mcLink, filepath.Join(parentLink, "panel.db")} {
		for _, route := range []string{"read", "download"} {
			w := fileRequest(r, "GET", route+"?path="+url.QueryEscape(p), nil)
			if fileCode(w) != 403 || strings.Contains(w.Body.String(), "PRIVATE_TEST_SECRET") {
				t.Fatalf("跨界链接可读: %s %d %s", p, fileCode(w), w.Body.String())
			}
		}
	}
	goodLink := filepath.Join(base, "good-link")
	symlink(t, normal, goodLink)
	if w := fileRequest(r, "GET", "read?path="+url.QueryEscape(goodLink), nil); fileCode(w) != 200 {
		t.Fatal(w.Body.String())
	}
	// 链接链经过禁止目录再回到普通文件也拒绝。
	inside := filepath.Join(m.dataDir, "redirect")
	symlink(t, normal, inside)
	chain := filepath.Join(base, "chain")
	symlink(t, inside, chain)
	if w := fileRequest(r, "GET", "read?path="+url.QueryEscape(chain), nil); fileCode(w) != 403 {
		t.Fatal("链接链穿越敏感区")
	}
}

func TestRenameAndArchiveRoutes(t *testing.T) {
	r, m, base := fileRouter(t, false)
	configPath := filepath.Join(base, "config.yaml")
	putFile(t, configPath, []byte("ARCHIVE_SECRET"))
	for _, src := range []string{configPath, m.dataDir, base} {
		w := fileJSON(r, "rename", map[string]any{"path": src, "name": "renamed"})
		if fileCode(w) == 200 {
			t.Fatalf("敏感源被重命名: %s", src)
		}
	}
	normal := filepath.Join(base, "normal.txt")
	putFile(t, normal, []byte("SAFE"))
	if w := fileJSON(r, "rename", map[string]any{"path": normal, "name": "../escape"}); fileCode(w) == 200 {
		t.Fatal("名称穿越")
	}
	if w := fileJSON(r, "rename", map[string]any{"path": normal, "name": "renamed.txt"}); fileCode(w) != 200 {
		t.Fatal(w.Body.String())
	}
	folder := filepath.Join(base, "public")
	putFile(t, filepath.Join(folder, "a.txt"), []byte("SAFE"))
	for _, format := range []string{"zip", "targz"} {
		if w := fileJSON(r, "compress", map[string]any{"paths": []string{base}, "format": format}); fileCode(w) == 200 {
			t.Fatal("父目录归档包含敏感子树")
		}
		w := fileJSON(r, "compress", map[string]any{"paths": []string{folder}, "format": format})
		if fileCode(w) != 200 {
			t.Fatalf("正常归档: %s", w.Body.String())
		}
	}
	mc := filepath.Join(m.dataDir, "mcservers", "demo")
	putFile(t, filepath.Join(mc, "latest.log"), []byte("MC"))
	if w := fileJSON(r, "compress", map[string]any{"paths": []string{mc}, "format": "zip"}); fileCode(w) != 200 {
		t.Fatal(w.Body.String())
	}
	link := filepath.Join(folder, "secret-link")
	symlink(t, configPath, link)
	for _, format := range []string{"zip", "targz"} {
		w := fileJSON(r, "compress", map[string]any{"paths": []string{folder}, "format": format})
		if fileCode(w) == 200 {
			t.Fatal("归档链接泄漏")
		}
	}
	// 跨界解压落点：每个条目都检查，不能沿已有目录链接写进 data。
	zpath := filepath.Join(base, "extract.zip")
	zf, err := os.Create(zpath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	entry, _ := zw.Create("nested/keep.txt")
	entry.Write([]byte("OVERWRITE"))
	zw.Close()
	zf.Close()
	dest := filepath.Join(base, "extract")
	if err := os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(m.dataDir, "keep.txt")
	putFile(t, keep, []byte("OLD"))
	symlink(t, m.dataDir, filepath.Join(dest, "nested"))
	if w := fileJSON(r, "decompress", map[string]any{"path": zpath}); fileCode(w) == 200 {
		t.Fatal("解压沿软链跨界")
	}
	got, _ := os.ReadFile(keep)
	if string(got) != "OLD" {
		t.Fatal("解压修改敏感目标")
	}
}

func TestRouteSymlinkReplacement(t *testing.T) {
	r, _, base := fileRouter(t, false)
	secret := filepath.Join(base, "config.yaml")
	putFile(t, secret, []byte("RACE_SECRET"))
	safe := filepath.Join(base, "safe.txt")
	putFile(t, safe, []byte("SAFE"))
	folder := filepath.Join(base, "racing")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(folder, "entry")
	symlink(t, safe, link)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			for _, target := range []string{secret, safe} {
				os.Remove(link)
				os.Symlink(target, link)
			}
		}
	}()
	defer func() { close(stop); wg.Wait() }()
	for i := 0; i < 100; i++ {
		w := fileRequest(r, "GET", "download?path="+url.QueryEscape(link), nil)
		if strings.Contains(w.Body.String(), "RACE_SECRET") {
			t.Fatal("链接替换泄漏秘密")
		}
		if i%10 == 0 {
			w := fileJSON(r, "compress", map[string]any{"paths": []string{folder}, "format": "zip"})
			if fileCode(w) == 200 {
				zr, err := zip.OpenReader(filepath.Join(base, "racing.zip"))
				if err != nil {
					t.Fatal(err)
				}
				for _, e := range zr.File {
					f, err := e.Open()
					if err != nil {
						t.Fatal(err)
					}
					b, _ := io.ReadAll(f)
					f.Close()
					if bytes.Contains(b, []byte("RACE_SECRET")) {
						zr.Close()
						t.Fatal("归档竞态泄漏")
					}
				}
				zr.Close()
			}
		}
	}
}

func TestDeniedMcserversException(t *testing.T) {
	base := t.TempDir()
	data := filepath.Join(base, "data")
	m := New(data)

	// MC 实例子树放行（含根目录本身、嵌套日志目录）
	for _, p := range []string{
		filepath.Join(data, "mcservers"),
		filepath.Join(data, "mcservers", "ccccc"),
		filepath.Join(data, "mcservers", "ccccc", "logs", "latest.log"),
	} {
		if err := m.denied(p); err != nil {
			t.Fatalf("mcservers 子树应放行 %s: %v", p, err)
		}
	}

	// 数据目录其余位置仍拒止（数据库、证书、目录根等）
	for _, p := range []string{
		data,
		filepath.Join(data, "panel.db"),
		filepath.Join(data, "panel.db-wal"),
		filepath.Join(data, "certs"),
		filepath.Join(data, "certs", "panel.crt"),
		filepath.Join(data, "appstore", "scripts", "java-env"),
		filepath.Join(data, "recycle"),
	} {
		if err := m.denied(p); err == nil {
			t.Fatalf("应拒绝 %s", p)
		}
	}

	// extraDenied 独立生效，不受 mcservers 例外影响
	cfg := filepath.Join(base, "config.yaml")
	m2 := New(data, cfg)
	if err := m2.denied(cfg); err == nil {
		t.Fatal("config.yaml 应拒绝")
	}
	if err := m2.denied(filepath.Join(data, "mcservers", "ccccc")); err != nil {
		t.Fatalf("extraDenied 不应影响 mcservers 放行: %v", err)
	}
}
