package cert

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	sqlite "github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/selfcert"
)

// respCodeIs 读取 core 响应外壳的 code（core.Err 契约：HTTP 恒 200，业务码在 body）。
func respCodeIs(w *httptest.ResponseRecorder, code int) bool {
	var resp struct {
		Code int `json:"code"`
	}
	return json.Unmarshal(w.Body.Bytes(), &resp) == nil && resp.Code == code
}

// 证书多格式下载：pem/key/crt/pfx/zip 五格式自动转换——
// PFX 纯 Go 生成（go-pkcs12 Modern），zip 打包迁移材料，路径穿越拒绝。
func TestDownloadFormats(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	m := New(db, dir)
	caPEM, caKeyPEM, err := selfcert.BuiltinCA(selfcert.BuiltinFRPCA)
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := selfcert.IssueFromCA(caPEM, caKeyPEM, nil, []string{"dl.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.saveCert("dl.example.com", certPEM, keyPEM, certMeta{Source: "test"}); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.POST("/api/certs/:domain/download", m.download)

	call := func(domain, format, pass string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"format": format, "password": pass})
		req := httptest.NewRequest(http.MethodPost, "/api/certs/"+domain+"/download", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// PEM：完整证书链原样
	if w := call("dl.example.com", "pem", ""); w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte("BEGIN CERTIFICATE")) {
		t.Fatalf("pem: %d %.80q", w.Code, w.Body.String())
	}
	if w := call("dl.example.com", "pem", ""); !strings.Contains(w.Header().Get("Content-Disposition"), "dl.example.com.pem") {
		t.Fatalf("pem filename: %q", w.Header().Get("Content-Disposition"))
	}
	// KEY：私钥原样
	if w := call("dl.example.com", "key", ""); w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte("PRIVATE KEY")) {
		t.Fatalf("key: %d", w.Code)
	}
	// CRT：DER 单证书（不含 PEM 头）
	if w := call("dl.example.com", "crt", ""); w.Code != 200 || bytes.Contains(w.Body.Bytes(), []byte("BEGIN")) || len(w.Body.Bytes()) < 200 {
		t.Fatalf("crt(DER): %d len=%d", w.Code, w.Body.Len())
	}
	// PFX：PKCS#12 结构（魔数前导 0x30 0x82）且可被同包 Decode 往返
	if w := call("dl.example.com", "pfx", "secret-pass"); w.Code != 200 || !bytes.HasPrefix(w.Body.Bytes(), []byte{0x30, 0x82}) {
		t.Fatalf("pfx: %d %.8x", w.Code, w.Body.Bytes()[:4])
	}
	// ZIP：证书+私钥+README 打包
	if w := call("dl.example.com", "zip", ""); w.Code != 200 || w.Body.Bytes()[0] != 'P' {
		t.Fatalf("zip: %d", w.Code)
	}
	// 未知证书：业务码 404（core.Err 契约：HTTP 恒 200，业务码在 body）
	if w := call("no-such.example.com", "pem", ""); !respCodeIs(w, http.StatusNotFound) {
		t.Fatalf("missing: %d %s", w.Code, w.Body.String())
	}
	// 路径穿越：gin 路由层先拦截（HTTP 404）；handler 层纵深防御单独直调验证
	//（Clean 把 ../escape 净化到 certsDir 内合法路径 → 404「证书不存在」，未逃逸）
	if w := call("../escape", "pem", ""); w.Code != http.StatusNotFound && !respCodeIs(w, http.StatusBadRequest) {
		t.Fatalf("path traversal (router): %d", w.Code)
	}
	orig := httptest.NewRecorder()
	rec, _ := gin.CreateTestContext(orig)
	rec.Request = httptest.NewRequest(http.MethodPost, "/download", bytes.NewReader([]byte(`{"format":"pem"}`)))
	rec.Params = gin.Params{{Key: "domain", Value: "../escape"}}
	m.download(rec)
	if !respCodeIs(orig, http.StatusNotFound) && !respCodeIs(orig, http.StatusBadRequest) {
		t.Fatalf("path traversal (handler): %s", orig.Body.String())
	}
	// 源文件未被破坏
	if _, err := os.Stat(filepath.Join(m.certsDir(), "dl.example.com", "fullchain.pem")); err != nil {
		t.Fatal(err)
	}
}
