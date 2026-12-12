// Package webui 嵌入前端构建产物（web/dist），随二进制发布。
package webui

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
)

//go:embed all:web/dist
var dist embed.FS

// FS 返回以 web/dist 为根的前端文件系统。
func FS() fs.FS {
	sub, err := fs.Sub(dist, "web/dist")
	if err != nil {
		panic(err)
	}
	return sub
}

var (
	indexOnce sync.Once
	indexData []byte
	indexErr  error
)

// ServeIndex 输出 SPA 入口页（history 路由回退）。
func ServeIndex(w http.ResponseWriter, r *http.Request, fsys fs.FS) {
	// NET-OPT P1-5（E4）：嵌入 FS 运行期内容不变，入口页只读一次
	indexOnce.Do(func() { indexData, indexErr = fs.ReadFile(fsys, "index.html") })
	if indexErr != nil {
		http.Error(w, "前端未构建：请先执行 make build-web", http.StatusInternalServerError)
		return
	}
	// index.html 禁止缓存：升级换版后引用的资源哈希会变，浏览器缓存旧页会导致 404；
	// 带哈希的 /assets/* 由 ServeStatic 设长缓存。
	w.Header().Set("Cache-Control", "no-store")
	// 构建脚本同时为 index.html 生成 .br/.gz 兄弟文件，支持压缩传输
	if enc := negotiateEncoding(r); enc != "" {
		if data, err := fs.ReadFile(fsys, "index.html."+enc); err == nil && len(data) > 0 {
			w.Header().Set("Content-Encoding", enc)
			w.Header().Add("Vary", "Accept-Encoding")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			// 显式写状态头：gin NoRoute 下依赖隐式 200 会被先行 WriteHeader(404) 污染
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// 显式写状态头：gin NoRoute 下依赖隐式 200 会被先行 WriteHeader(404) 污染
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(indexData)
}

// ServeStatic 输出嵌入的静态资源并按类型设置缓存策略（带哈希文件名 → 长缓存）。
func ServeStatic(w http.ResponseWriter, r *http.Request, fsys fs.FS) {
	p := strings.TrimPrefix(r.URL.Path, "/")
	if strings.HasPrefix(p, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	// NET-OPT P1-5（E2）：优先发送构建期生成的 .br/.gz 兄弟文件，
	// 免逐请求压缩的 CPU 开销，大 JS（vendor-react 等）传输量降约 70%；
	// Content-Type 仍以原文件名推断（http.ServeContent）。
	if enc := negotiateEncoding(r); enc != "" {
		if data, err := fs.ReadFile(fsys, p+"."+enc); err == nil {
			w.Header().Set("Content-Encoding", enc)
			w.Header().Add("Vary", "Accept-Encoding")
			http.ServeContent(w, r, path.Base(p), time.Time{}, bytes.NewReader(data))
			return
		}
	}
	data, err := fs.ReadFile(fsys, p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, path.Base(p), time.Time{}, bytes.NewReader(data))
}

// negotiateEncoding 简化内容协商：优先 br，其次 gzip。
// 真实浏览器一律同时发送这两个 token（带不带 q 值都命中），不做 q 值算术。
func negotiateEncoding(r *http.Request) string {
	accept := r.Header.Get("Accept-Encoding")
	for _, enc := range []string{"br", "gzip"} {
		for _, part := range strings.Split(accept, ",") {
			if token := strings.TrimSpace(strings.SplitN(part, ";", 2)[0]); token == enc {
				return enc
			}
		}
	}
	return ""
}
