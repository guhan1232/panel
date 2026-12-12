package webui

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// findCompressedAsset 找一个构建产物中带 .gz 兄弟文件的 JS/CSS 资源（构建哈希随版本变化）。
func findCompressedAsset(t *testing.T, fsys fs.FS) string {
	t.Helper()
	var found string
	err := fs.WalkDir(fsys, "assets", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || found != "" {
			return err
		}
		if strings.HasSuffix(p, ".js.gz") {
			found = strings.TrimSuffix(p, ".gz")
		}
		return nil
	})
	if err != nil || found == "" {
		t.Skip("构建产物中没有带 .gz 的 JS 资源（先执行 npm run build）")
	}
	return found
}

// NET-OPT P1-5（E2）：Accept-Encoding 含 br/gzip 且兄弟预压缩文件存在时，
// 直接发送压缩体并带 Content-Encoding/Vary；Content-Type 按原文件名推断。
func TestServeStaticPrecompressed(t *testing.T) {
	fsys := FS()
	orig := findCompressedAsset(t, fsys)

	req := httptest.NewRequest(http.MethodGet, "/"+orig, nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, br, zstd")
	w := httptest.NewRecorder()
	ServeStatic(w, req, fsys)
	if w.Code != http.StatusOK {
		t.Fatalf("预压缩响应应 200: %d", w.Code)
	}
	if enc := w.Header().Get("Content-Encoding"); enc != "br" && enc != "gzip" {
		t.Fatalf("应协商出 br 或 gzip，实际 %q", enc)
	}
	if w.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatal("缺少 Vary: Accept-Encoding")
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Fatalf("Content-Type 应按原文件名推断为 javascript: %q", ct)
	}
	body, _ := io.ReadAll(w.Body)
	raw, _ := fs.ReadFile(fsys, orig+"."+w.Header().Get("Content-Encoding"))
	if len(body) != len(raw) {
		t.Fatalf("响应体应与预压缩文件等长: %d vs %d", len(body), len(raw))
	}

	// 不支持压缩的客户端：回退原文
	req2 := httptest.NewRequest(http.MethodGet, "/"+orig, nil)
	w2 := httptest.NewRecorder()
	ServeStatic(w2, req2, fsys)
	if w2.Header().Get("Content-Encoding") != "" {
		t.Fatalf("无 Accept-Encoding 不应带 Content-Encoding: %q", w2.Header().Get("Content-Encoding"))
	}
	plain, _ := fs.ReadFile(fsys, orig)
	body2, _ := io.ReadAll(w2.Body)
	if len(body2) != len(plain) {
		t.Fatalf("回退响应应与原文等长: %d vs %d", len(body2), len(plain))
	}

	// 优先 br：单独声明 br 时必须选 br
	req3 := httptest.NewRequest(http.MethodGet, "/"+orig, nil)
	req3.Header.Set("Accept-Encoding", "br")
	w3 := httptest.NewRecorder()
	ServeStatic(w3, req3, fsys)
	if w3.Header().Get("Content-Encoding") != "br" {
		t.Fatalf("声明 br 应发送 br，实际 %q", w3.Header().Get("Content-Encoding"))
	}
}

// NET-OPT P1-5（E4）：入口页带 Accept-Encoding 时走预压缩版本，Content-Type/状态头正确。
func TestServeIndexPrecompressed(t *testing.T) {
	fsys := FS()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Encoding", "br, gzip")
	w := httptest.NewRecorder()
	ServeIndex(w, req, fsys)
	if w.Code != http.StatusOK {
		t.Fatalf("入口页应 200: %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type 不符: %q", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("入口页必须 no-store: %q", cc)
	}
}
