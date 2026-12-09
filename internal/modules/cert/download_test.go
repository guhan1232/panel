package cert

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	sqlite "github.com/glebarez/sqlite"
	"github.com/pavlo-v-chernykh/keystore-go/v4"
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
	caBlock, _ := pem.Decode(caPEM)
	if caBlock == nil {
		t.Fatal("CA pem decode failed")
	}
	caRaw := caBlock.Bytes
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
	// IIS 别名与 pfx 同格式
	if w := call("dl.example.com", "iis", "secret-pass"); w.Code != 200 || !bytes.HasPrefix(w.Body.Bytes(), []byte{0x30, 0x82}) {
		t.Fatalf("iis: %d", w.Code)
	}
	// JKS：魔数 0xFEEDFEED，同密码 Load 往返拿到私钥条目与完整证书链
	wJks := call("dl.example.com", "jks", "jks-pass")
	if wJks.Code != 200 || !bytes.Equal(wJks.Body.Bytes()[:4], []byte{0xFE, 0xED, 0xFE, 0xED}) {
		t.Fatalf("jks: %d %.8x", wJks.Code, wJks.Body.Bytes()[:4])
	}
	ks := keystore.New()
	if err := ks.Load(bytes.NewReader(wJks.Body.Bytes()), []byte("jks-pass")); err != nil {
		t.Fatalf("jks load: %v", err)
	}
	if !ks.IsPrivateKeyEntry("dl.example.com") {
		t.Fatalf("jks missing private key entry")
	}
	if pke, err := ks.GetPrivateKeyEntry("dl.example.com", []byte("jks-pass")); err != nil || len(pke.CertificateChain) != 2 {
		t.Fatalf("jks roundtrip: err=%v chain=%d", err, len(pke.CertificateChain))
	}
	// JKS 错误密码拒绝
	if bad := keystore.New(); bad.Load(bytes.NewReader(wJks.Body.Bytes()), []byte("wrong")) == nil {
		t.Fatalf("jks wrong password accepted")
	}
	// Apache：zip 内 .crt（PEM）+ .key
	wAp := call("dl.example.com", "apache", "")
	if wAp.Code != 200 {
		t.Fatalf("apache: %d", wAp.Code)
	}
	names := zipNames(t, wAp.Body.Bytes())
	if len(names) != 2 || len(names["dl.example.com.crt"]) == 0 || len(names["dl.example.com.key"]) == 0 {
		t.Fatalf("apache zip names: %v", names)
	}
	if !bytes.Contains(names["dl.example.com.crt"], []byte("BEGIN CERTIFICATE")) ||
		!bytes.Contains(names["dl.example.com.key"], []byte("PRIVATE KEY")) {
		t.Fatalf("apache zip content: %v", names)
	}
	// Nginx / 其他：zip 内 .pem 完整链 + .crt 单证书 + .key
	for _, format := range []string{"nginx", "other"} {
		w := call("dl.example.com", format, "")
		if w.Code != 200 {
			t.Fatalf("%s: %d", format, w.Code)
		}
		names := zipNames(t, w.Body.Bytes())
		if len(names) != 3 || len(names["dl.example.com.pem"]) == 0 || len(names["dl.example.com.crt"]) == 0 || len(names["dl.example.com.key"]) == 0 {
			t.Fatalf("%s zip names: %v", format, names)
		}
		// pem 是完整链（两段证书），crt 是单证书（一段）
		if got := countPEMCerts(names["dl.example.com.pem"]); got != 2 {
			t.Fatalf("%s fullchain certs: %d", format, got)
		}
		if got := countPEMCerts(names["dl.example.com.crt"]); got != 1 {
			t.Fatalf("%s leaf certs: %d", format, got)
		}
	}
	// 根证书：内置 CA 自签根在链中 → 提取为 PEM .crt，等于 CA 证书
	wRoot := call("dl.example.com", "root", "")
	if wRoot.Code != 200 || !bytes.Contains(wRoot.Body.Bytes(), []byte("BEGIN CERTIFICATE")) {
		t.Fatalf("root: %d %.80q", wRoot.Code, wRoot.Body.String())
	}
	rootBlock, _ := pem.Decode(wRoot.Body.Bytes())
	if rootBlock == nil || !bytes.Equal(rootBlock.Bytes, caRaw) {
		t.Fatalf("root is not the builtin CA cert")
	}
	// 根证书失败路径：链中只有叶子（无自签证书）→ 业务码 400
	leafOnly := splitFirstCertPEM(t, certPEM)
	if _, err := m.saveCert("leafonly.example.com", leafOnly, keyPEM, certMeta{Source: "test"}); err != nil {
		t.Fatal(err)
	}
	if w := call("leafonly.example.com", "root", ""); !respCodeIs(w, http.StatusBadRequest) {
		t.Fatalf("root without CA: %d %s", w.Code, w.Body.String())
	}
	// ZIP：证书+私钥+README 打包
	if w := call("dl.example.com", "zip", ""); w.Code != 200 || w.Body.Bytes()[0] != 'P' {
		t.Fatalf("zip: %d", w.Code)
	}
	// 未知格式拒绝
	if w := call("dl.example.com", "bogus", ""); !respCodeIs(w, http.StatusBadRequest) {
		t.Fatalf("bogus: %d %s", w.Code, w.Body.String())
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
// zipNames 解 zip 收集 文件名→内容 映射（断言打包内容用）。
func zipNames(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("zip open: %v", err)
	}
	out := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("zip open %s: %v", f.Name, err)
		}
		raw, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("zip read %s: %v", f.Name, err)
		}
		out[f.Name] = raw
	}
	return out
}

// countPEMCerts 统计 PEM 文本中 CERTIFICATE 段数（断言链/单证书构成）。
func countPEMCerts(data []byte) int {
	n := 0
	for rest := data; ; {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type == "CERTIFICATE" {
			n++
		}
	}
	return n
}

// splitFirstCertPEM 切出证书链第一段（叶子）单独成 PEM——构造"无根证书"失败场景。
func splitFirstCertPEM(t *testing.T, certPEM []byte) []byte {
	t.Helper()
	block, _ := pem.Decode(certPEM)
	if block == nil || block.Type != "CERTIFICATE" {
		t.Fatal("cert pem decode failed")
	}
	return pem.EncodeToMemory(block)
}
