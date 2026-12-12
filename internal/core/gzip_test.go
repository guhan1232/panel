package core

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func gzipTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api", Gzip())
	api.GET("/small", func(c *gin.Context) { OK(c, gin.H{"ok": true}) })
	api.GET("/large", func(c *gin.Context) {
		OK(c, gin.H{"data": strings.Repeat("面板指标数据-", 300)}) // > 1KB
	})
	api.GET("/zip", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/zip", bytes.Repeat([]byte{0x50, 0x4b}, 1024))
	})
	api.GET("/ws-skip", func(c *gin.Context) {
		OK(c, gin.H{"data": strings.Repeat("x", 3000)})
	})
	return r
}

func gzipCall(path, acceptEnc string, upgrade string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if acceptEnc != "" {
		req.Header.Set("Accept-Encoding", acceptEnc)
	}
	if upgrade != "" {
		req.Header.Set("Upgrade", upgrade)
		req.Header.Set("Connection", "Upgrade")
	}
	w := httptest.NewRecorder()
	gzipTestRouter().ServeHTTP(w, req)
	return w
}

// NET-OPT P1-6（E3）：小响应原样输出；大 JSON 压缩且可解压还原；
// 已压缩格式（zip）与 WS/Upgrade 请求直通。
func TestGzipMiddleware(t *testing.T) {
	// 小响应：不压缩
	w := gzipCall("/api/small", "gzip, deflate, br", "")
	if w.Header().Get("Content-Encoding") != "" {
		t.Fatalf("小响应不应压缩: %q", w.Header().Get("Content-Encoding"))
	}
	if !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("小响应体不符: %s", w.Body.String())
	}

	// 大 JSON：压缩、可解压还原
	w = gzipCall("/api/large", "gzip, deflate, br", "")
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("大 JSON 应压缩: %q", w.Header().Get("Content-Encoding"))
	}
	if w.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatal("缺 Vary: Accept-Encoding")
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatalf("响应体不是合法 gzip: %v", err)
	}
	raw, _ := io.ReadAll(zr)
	if !strings.Contains(string(raw), "面板指标数据-") {
		t.Fatalf("解压后应还原原始 JSON: %.60s", raw)
	}

	// 无 Accept-Encoding：不压缩
	w = gzipCall("/api/large", "", "")
	if w.Header().Get("Content-Encoding") != "" {
		t.Fatalf("无 Accept-Encoding 不应压缩: %q", w.Header().Get("Content-Encoding"))
	}

	// zip 下载：直通不压缩
	w = gzipCall("/api/zip", "gzip, deflate, br", "")
	if w.Header().Get("Content-Encoding") != "" {
		t.Fatalf("zip 响应不应压缩: %q", w.Header().Get("Content-Encoding"))
	}
	if len(w.Body.Bytes()) != 2048 {
		t.Fatalf("zip 响应体应原样透传: %d", len(w.Body.Bytes()))
	}

	// WebSocket 升级请求：跳过
	w = gzipCall("/api/large", "gzip, deflate, br", "websocket")
	if w.Header().Get("Content-Encoding") != "" {
		t.Fatalf("Upgrade 请求不应压缩: %q", w.Header().Get("Content-Encoding"))
	}
}
