package core

// NET-OPT P1-6（E3）：API 响应 gzip。面板 JSON（列表/审计/文件编辑等）体积大、
// 重复率高，gzip 可降传输体积 70%+。设计要点：
//   - 1KB 阈值：先缓冲，不足阈值的小响应原样输出（免压缩头/字典开销）；
//     超过阈值时一次性决策（此时尚未向底层写任何字节，头部仍可修改）。
//   - 级别 1 速度优先：GOMEMLIMIT=64MiB + GOGC=50 的内存预算下不引入 CPU 峰值。
//   - 只压缩 application/json / text/*（c.JSON 与少量文本导出），
//     zip/octet-stream 等下载响应直通，不浪费 CPU 压缩已压缩格式。
//   - WS 全部注册在 r 根（不经 /api 组），中间件天然不触及；仍双保险跳过
//     /api/ws/ 前缀与 Upgrade 头。
//   - flush 后再写入（如 panic 后 Recovery 的响应）按丢弃处理——届时响应头
//     已不可回退，写任何内容都会破坏流语义。

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

const gzipMinSize = 1024

var gzipWriterPool = sync.Pool{
	New: func() any {
		w, _ := gzip.NewWriterLevel(io.Discard, 1)
		return w
	},
}

type apiGzipWriter struct {
	gin.ResponseWriter
	code      int
	buf       bytes.Buffer
	gz        *gzip.Writer
	passthru  bool
	committed bool
	closed    bool
}

func (w *apiGzipWriter) writeHeaderOnce() {
	w.ResponseWriter.WriteHeader(w.code)
}

func (w *apiGzipWriter) WriteHeader(code int) { w.code = code }

func (w *apiGzipWriter) Status() int { return w.code }

func (w *apiGzipWriter) Write(p []byte) (int, error) {
	if w.closed {
		return 0, nil
	}
	switch {
	case w.gz != nil:
		return w.gz.Write(p)
	case w.passthru:
		return w.ResponseWriter.Write(p)
	}
	w.buf.Write(p)
	if w.buf.Len() >= gzipMinSize {
		w.commit()
	}
	return len(p), nil
}

func (w *apiGzipWriter) Flush() {
	if w.gz != nil {
		_ = w.gz.Flush()
	}
	w.ResponseWriter.Flush()
}

// commit 阈值到达后一次性决策：压缩流或直通。此刻底层尚无字节写出，
// Content-Encoding 等头部仍可修改。
func (w *apiGzipWriter) commit() {
	w.committed = true
	if !gzipCompressible(w.Header().Get("Content-Type")) {
		w.passthru = true
		w.writeHeaderOnce()
		if w.buf.Len() > 0 {
			_, _ = w.ResponseWriter.Write(w.buf.Bytes())
		}
		w.buf.Reset()
		return
	}
	w.Header().Del("Content-Length")
	w.Header().Set("Content-Encoding", "gzip")
	w.writeHeaderOnce()
	w.gz = gzipWriterPool.Get().(*gzip.Writer)
	w.gz.Reset(w.ResponseWriter)
	_, _ = w.gz.Write(w.buf.Bytes())
	w.buf.Reset()
}

func gzipCompressible(ct string) bool {
	return strings.HasPrefix(ct, "application/json") || strings.HasPrefix(ct, "text/")
}

func gzipAccepts(r *http.Request) bool {
	if strings.HasPrefix(r.URL.Path, "/api/ws/") || strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return false
	}
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		if strings.TrimSpace(strings.SplitN(part, ";", 2)[0]) == "gzip" {
			return true
		}
	}
	return false
}

// Gzip API 响应 gzip 中间件（注册为组内最外层，覆盖整条 /api 链）。
func Gzip() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !gzipAccepts(c.Request) {
			c.Next()
			return
		}
		c.Header("Vary", "Accept-Encoding")
		w := &apiGzipWriter{ResponseWriter: c.Writer, code: http.StatusOK}
		c.Writer = w
		defer func() {
			w.closed = true
			if w.gz != nil {
				_ = w.gz.Close()
				gzipWriterPool.Put(w.gz)
				w.gz = nil
			} else if !w.committed {
				// 未过阈值的小响应：原样输出
				w.writeHeaderOnce()
				if w.buf.Len() > 0 {
					_, _ = w.ResponseWriter.Write(w.buf.Bytes())
				}
				w.buf.Reset()
			}
		}()
		c.Next()
	}
}
