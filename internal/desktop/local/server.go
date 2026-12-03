//go:build windows

// Package local —— 客户端本地 HTTP/WS 服务（仅 127.0.0.1 随机端口）：
// 壳页面（服务器/终端/文件一体）、xterm 静态资产、远端文件操作端点、SSH 终端 WS 桥。
//
// B8 鉴权边界（防恶意网页跨站借用本地服务）：
//   - 启动生成随机令牌注入壳页面，/fs/*、/ws/ssh/* 一律要求携带（query ?t=）；
//   - Host 必须恰为 127.0.0.1:<port>（防 DNS rebinding 读取响应）；
//   - 带 Origin 头且非壳页面来源的请求一律拒绝；
//   - JSON 端点校验 Content-Type（text/plain 简单请求被 token 拦截）。
package local

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"

	"github.com/gorilla/websocket"

	"cnb.cool/hanyuxin/panel/internal/desktop/remote"
	"cnb.cool/hanyuxin/panel/internal/desktop/store"
	"cnb.cool/hanyuxin/panel/internal/desktop/ui"
)

// Server 本地服务。
type Server struct {
	Store       *store.Store
	Autotest    bool
	AutologPath string
	Token       string // B8：壳页面注入的本地访问令牌（main 启动时生成）
	Port        int    // 监听端口（Host/Origin 校验用）
}

// Handler 装配全部路由。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// 壳页面（服务器 / 终端 / 文件 一体）：注入本地令牌供 JS 携带
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		html := strings.Replace(string(ui.AppHTML()), "__LOCAL_TOKEN__", s.Token, 1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		w.Header().Set("X-Frame-Options", "DENY")
		_, _ = w.Write([]byte(html))
	})

	// xterm.js 等静态资产
	mux.Handle("/assets/", http.FileServer(http.FS(ui.Assets())))

	// SSH 终端 WebSocket 桥（阻塞至会话结束，每连接独立 goroutine）
	mux.HandleFunc("/ws/ssh/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/ws/ssh/")
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		_ = s.runTerminalSession(id, ws)
	})

	// 远端文件操作 JSON 端点
	for _, op := range []string{"list", "mkdir", "rm", "rename"} {
		mux.HandleFunc("/fs/"+op, s.fsHandler(op))
	}

	// 下载（流式）
	mux.HandleFunc("/fs/dl", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		sv := s.Store.Get(q.Get("id"))
		if sv == nil {
			http.NotFound(w, r)
			return
		}
		fs, err := remote.OpenFS(sv, q.Get("mode"))
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		defer fs.Close()
		p := q.Get("path")
		name := remote.BaseName(p)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+urlEscape(name))
		if err := fs.Download(p, w); err != nil {
			log.Printf("download %s: %v", p, err)
		}
	})

	// 上传（multipart）
	mux.HandleFunc("/fs/up", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		sv := s.Store.Get(q.Get("id"))
		if sv == nil {
			writeJSON(w, map[string]any{"ok": false, "msg": "面板不存在"})
			return
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "msg": err.Error()})
			return
		}
		defer file.Close()
		fs, err := remote.OpenFS(sv, q.Get("mode"))
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "msg": err.Error()})
			return
		}
		defer fs.Close()
		name := filepath.ToSlash(hdr.Filename)
		if idx := strings.LastIndex(name, "/"); idx >= 0 {
			name = name[idx+1:]
		}
		target := remote.JoinPath(q.Get("path"), name)
		if err := fs.Upload(target, file, hdr.Size); err != nil {
			writeJSON(w, map[string]any{"ok": false, "msg": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	})

	// autotest 日志通道（fetch 通道，不依赖绑定桥）
	if s.Autotest {
		mux.HandleFunc("/__autotest", func(w http.ResponseWriter, r *http.Request) {
			s.autolog("[FETCH] " + r.URL.Query().Get("m"))
			w.WriteHeader(http.StatusNoContent)
		})
	}

	return s.guard(mux)
}

// guard 本地服务鉴权中间件（B8）：Host/Origin/token 三层校验。
// 壳页面与静态资产放行（token 本身就在壳页面注入）；/fs/* 与 /ws/ssh/* 要求令牌。
func (s *Server) guard(next http.Handler) http.Handler {
	expectedHost := "127.0.0.1"
	if s.Port > 0 {
		expectedHost = fmt.Sprintf("127.0.0.1:%d", s.Port)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 1) Host 校验：恰为 127.0.0.1[:port]，防 DNS rebinding 后读取响应
		if r.Host != expectedHost {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		// 2) Origin 校验：带 Origin 头时必须来自壳页面自身（跨站请求一律拒绝）
		if o := r.Header.Get("Origin"); o != "" {
			u, err := url.Parse(o)
			if err != nil || u.Host != expectedHost {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
		}
		// 3) 敏感端点令牌校验（防恶意网页借简单请求提交 JSON / 连 WS）
		if strings.HasPrefix(r.URL.Path, "/fs/") || strings.HasPrefix(r.URL.Path, "/ws/ssh/") {
			if s.Token == "" || subtle.ConstantTimeCompare(
				[]byte(r.URL.Query().Get("t")), []byte(s.Token)) != 1 {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) autolog(msg string) {
	if !s.Autotest || s.AutologPath == "" {
		return
	}
	_ = appendFile(s.AutologPath, timeNow()+" "+msg+"\n")
}

// fsHandler 远端文件操作（list / mkdir / rm / rename）。
func (s *Server) fsHandler(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID    string `json:"id"`
			Mode  string `json:"mode"`
			Path  string `json:"path"`
			To    string `json:"to"`
			IsDir bool   `json:"is_dir"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, map[string]any{"ok": false, "msg": err.Error()})
			return
		}
		sv := s.Store.Get(req.ID)
		if sv == nil {
			writeJSON(w, map[string]any{"ok": false, "msg": "面板不存在"})
			return
		}
		fs, err := remote.OpenFS(sv, req.Mode)
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "msg": err.Error()})
			return
		}
		defer fs.Close()
		switch op {
		case "list":
			entries, e := fs.List(req.Path)
			if e != nil {
				writeJSON(w, map[string]any{"ok": false, "msg": e.Error()})
				return
			}
			writeJSON(w, map[string]any{"ok": true, "entries": entries})
		case "mkdir":
			s.replyErr(w, fs.Mkdir(req.Path))
		case "rm":
			s.replyErr(w, fs.Remove(req.Path, req.IsDir))
		case "rename":
			s.replyErr(w, fs.Rename(req.Path, req.To))
		}
	}
}

func (s *Server) replyErr(w http.ResponseWriter, err error) {
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "msg": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// ---- SSH 终端 WebSocket 桥 ----

var upgrader = websocket.Upgrader{
	ReadBufferSize:  32 * 1024,
	WriteBufferSize: 32 * 1024,
	// B8：Origin 必须是壳页面自身来源（guard 已做 Host/token 校验，此处双保险）
	CheckOrigin: func(r *http.Request) bool {
		o := r.Header.Get("Origin")
		if o == "" {
			return true // 非浏览器客户端（无 Origin）由 guard 的 token 校验兜底
		}
		u, err := url.Parse(o)
		return err == nil && u.Host == r.Host
	},
}

// runTerminalSession 单个终端会话：WS ⇄ SSH 全双工桥，阻塞至任一侧断开。
// WS 协议：{"type":"resize",cols,rows} 控制消息；其余字节为终端 stdin。
func (s *Server) runTerminalSession(id string, ws *websocket.Conn) error {
	sv := s.Store.Get(id)
	if sv == nil {
		_ = ws.WriteJSON(map[string]interface{}{"type": "error", "msg": "面板不存在"})
		return nil
	}
	cli, err := remote.DialSSH(sv)
	if err != nil {
		_ = ws.WriteJSON(map[string]interface{}{"type": "error", "msg": err.Error()})
		return err
	}
	defer cli.Close()

	sess, err := cli.NewSession()
	if err != nil {
		_ = ws.WriteJSON(map[string]interface{}{"type": "error", "msg": err.Error()})
		return err
	}
	defer sess.Close()

	if err := sess.RequestPty("xterm-256color", 24, 80, sshTerminalModes); err != nil {
		_ = ws.WriteJSON(map[string]interface{}{"type": "error", "msg": "PTY 请求失败：" + err.Error()})
		return err
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		return err
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		return err
	}
	if err := sess.Shell(); err != nil {
		_ = ws.WriteJSON(map[string]interface{}{"type": "error", "msg": "shell 启动失败：" + err.Error()})
		return err
	}

	c := &wsWriter{conn: ws}
	done := make(chan struct{})
	var once sync.Once
	stop := func() { once.Do(func() { close(done) }) }

	// SSH → WS
	go func() {
		defer stop()
		buf := make([]byte, 32*1024)
		for {
			n, rerr := stdout.Read(buf)
			if n > 0 {
				if werr := c.writeBinary(buf[:n]); werr != nil {
					return
				}
			}
			if rerr != nil {
				return
			}
		}
	}()

	// WS → SSH（stdin + resize）
	go func() {
		defer stop()
		for {
			_, msg, err := ws.ReadMessage()
			if err != nil {
				return
			}
			var ctl struct {
				Type string `json:"type"`
				Cols int    `json:"cols"`
				Rows int    `json:"rows"`
			}
			if len(msg) > 0 && msg[0] == '{' && json.Unmarshal(msg, &ctl) == nil && ctl.Type == "resize" {
				if ctl.Cols > 0 && ctl.Rows > 0 {
					_ = sess.WindowChange(ctl.Rows, ctl.Cols)
				}
				continue
			}
			if _, err := stdin.Write(msg); err != nil {
				return
			}
		}
	}()

	<-done
	_ = c.writeJSON(map[string]interface{}{"type": "closed"})
	return nil
}
