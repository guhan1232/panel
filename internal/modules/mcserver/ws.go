// Web 控制台 WebSocket：实时输出推送 + 命令下发（gorilla/websocket，同源校验与读限幅同终端模块）。
package mcserver

import (
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"cnb.cool/hanyuxin/panel/internal/core"
)

const maxWSRead = 16 << 10 // 控制台命令很短，读限幅 16KB

var wsUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		if r.Header.Get("Origin") == "" {
			return true
		}
		u, err := url.Parse(r.Header.Get("Origin"))
		return err == nil && u.Host == r.Host
	},
}

type mcWSMsg struct {
	Type string `json:"type"` // input | log | status | exit
	Data string `json:"data"`
}

// HandleConsoleWS 控制台实时通道：/api/ws/mc/:id（挂会话鉴权 + operator 角色组）。
func (m *Module) HandleConsoleWS(c *gin.Context) {
	s, err := m.loadServer(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	ws, err := wsUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(maxWSRead)

	writeMu := make(chan struct{}, 1)
	writeMu <- struct{}{}
	writeJSON := func(v any) bool {
		<-writeMu                    // 串行化：gorilla 同一时刻仅允许一个写者
		defer func() { writeMu <- struct{}{} }()
		ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return ws.WriteJSON(v) == nil
	}

	// 历史回放 + 实时订阅
	p, running := m.procOf(s.ID)
	var sub chan string
	if running {
		for _, line := range p.consoleHistory() {
			if !writeJSON(mcWSMsg{Type: "log", Data: line}) {
				return
			}
		}
		sub = p.subscribe()
		defer p.unsubscribe(sub)
	} else {
		for _, line := range readLastLog(s.Dir, 200) {
			if !writeJSON(mcWSMsg{Type: "log", Data: line}) {
				return
			}
		}
	}
	if !writeJSON(mcWSMsg{Type: "status", Data: statusText(s, running)}) {
		return
	}

	// 输出推送。done 由输出泵与读循环两个 goroutine 竞争关闭，必须用 Once
	// 收敛为单次关闭——双 close 会 panic 且 goroutine panic 直接击杀面板进程
	// （systemd 随即重启面板，cgroup 连带杀死 MC 实例进程）。
	done := make(chan struct{})
	closeDone := sync.OnceFunc(func() { close(done) })
	go func() {
		defer closeDone()
		if !running {
			return
		}
		for {
			select {
			case <-done: // 客户端已断开
				return
			case line, ok := <-sub:
				if !ok {
					return
				}
				if !writeJSON(mcWSMsg{Type: "log", Data: line}) {
					return
				}
			}
		}
	}()

	// 读循环：命令下发（实例停止时提示）
	go func() {
		defer func() {
			if sub != nil {
				p.unsubscribe(sub)
			}
			select {
			case <-done:
			default:
				closeDone()
			}
		}()
		for {
			var msg mcWSMsg
			if err := ws.ReadJSON(&msg); err != nil {
				return
			}
			if msg.Type != "input" || msg.Data == "" {
				continue
			}
			if !running {
				_ = writeJSON(mcWSMsg{Type: "log", Data: "[面板] 实例未在运行，命令未发送"})
				continue
			}
			if err := m.SendCommand(s, msg.Data); err != nil {
				_ = writeJSON(mcWSMsg{Type: "log", Data: "[面板] " + err.Error()})
			}
		}
	}()

	<-done
	_ = ws.WriteControl(websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(2*time.Second))
}

func statusText(s *McServer, running bool) string {
	if running {
		return "运行中 · " + s.Core + " " + s.MCVersion + " · 端口 " + strconv.Itoa(s.Port)
	}
	return "已停止 · " + s.LastExit
}
