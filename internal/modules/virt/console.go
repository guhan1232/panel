// console.go —— 控制台 WebSocket（docs/Virtualization-Plan.md §6.7）：
//   - 文本控制台：KVM 用 virsh console、LXC 用 lxc-console、Incus 用 incus console，
//     全部走 PTY 桥（复用 term 模块的桥接方式），输入逐行留痕；
//   - VNC：libvirt 图形设备只监听 127.0.0.1，virsh vncdisplay 取端口，
//     面板在浏览器 WebSocket 与本机 VNC 端口之间转发（像素流不落盘）。
// 安全：控制台等同于物理接触机器（§9 R8）——权限与终端同级（RequireExecution，
// 在 main.go 注册处显式限角色），会话的开始、结束、来源 IP 单独记日志。
package virt

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"cnb.cool/hanyuxin/panel/internal/execx"
	"cnb.cool/hanyuxin/panel/internal/modules/term"
	"cnb.cool/hanyuxin/panel/internal/platform"
)

const consoleWSRead = 16 << 10 // 控制台输入很短，读限幅 16KB

var consoleUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		if r.Header.Get("Origin") == "" {
			return true
		}
		u, err := url.Parse(r.Header.Get("Origin"))
		return err == nil && u.Host == r.Host
	},
}

// virtWSMsg 控制台消息帧。
type virtWSMsg struct {
	Type string `json:"type"` // input | resize | connected | exit
	Data string `json:"data"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

// wsSerial gorilla 同一时刻仅允许一个写者：串行化输出协程与控制帧。
type wsSerial struct {
	mu sync.Mutex
	ws *websocket.Conn
}

func (w *wsSerial) writeJSON(v any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return w.ws.WriteJSON(v)
}

func (w *wsSerial) writeMessage(mt int, data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return w.ws.WriteMessage(mt, data)
}

// HandleConsoleWS 文本控制台：/api/ws/virt/console/:id（握手是 GET，注册处显式限角色）。
func (m *Module) HandleConsoleWS(c *gin.Context) {
	row, err := m.loadInstance(c.Param("id"))
	if err != nil {
		coreErrJSON(c, 400, err.Error())
		return
	}
	if !m.engineInstalled(row.Engine) {
		coreErrJSON(c, 400, "该实例所属入口未安装")
		return
	}
	target, err := m.engineOf(row.Engine).ConsoleTarget(row.Name)
	if err != nil || target.Kind != "pty" {
		coreErrJSON(c, 400, "该实例不支持文本控制台: "+errString(err))
		return
	}
	ws, err := consoleUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(consoleWSRead)
	w := &wsSerial{ws: ws}
	user := c.GetString("user")

	cols := uint16(parseIntOr(c.Query("cols"), 120))
	rows := uint16(parseIntOr(c.Query("rows"), 32))
	// 固定 argv PTY（引擎白名单命令，不经 shell）
	term_, terr := platform.StartCommandTerminal(cols, rows, target.Cmd[0], target.Cmd[1:]...)
	if terr != nil {
		_ = w.writeJSON(virtWSMsg{Type: "exit", Data: "控制台启动失败: " + terr.Error()})
		return
	}
	defer term_.Close()
	// 会话留痕：控制台等同于物理接触机器，开始/结束/来源 IP 记日志；输入逐行落终端记录表
	rec := term.NewLineRecorder(user, m.db)
	slog.Info("虚拟化控制台会话建立", "user", user, "instance", row.Name,
		"engine", row.Engine, "ip", c.ClientIP())
	_ = w.writeJSON(virtWSMsg{Type: "connected", Data: row.Name})
	defer slog.Info("虚拟化控制台会话结束", "user", user, "instance", row.Name, "ip", c.ClientIP())

	done := make(chan struct{})
	go func() { // pty → ws
		defer close(done)
		buf := make([]byte, 8192)
		for {
			n, rerr := term_.Read(buf)
			if n > 0 {
				if werr := w.writeMessage(websocket.TextMessage, buf[:n]); werr != nil {
					_ = ws.Close()
					return
				}
			}
			if rerr != nil {
				_ = ws.Close()
				return
			}
		}
	}()
	for { // ws → pty
		var msg virtWSMsg
		if err := ws.ReadJSON(&msg); err != nil {
			break
		}
		switch msg.Type {
		case "input":
			if _, werr := term_.Write([]byte(msg.Data)); werr != nil {
				slog.Debug("控制台写入失败", "err", werr)
			}
			rec.Feed(msg.Data)
		case "resize":
			_ = term_.Resize(msg.Cols, msg.Rows)
		}
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

// HandleVNCWS VNC 控制台：/api/ws/virt/vnc/:id（KVM 专用）。
// 流程：virsh vncdisplay 取显示号 → 127.0.0.1:5900+N → WS binary 双向转发。
// VNC 不设密码（§6.7）：只监听本机，访问受面板会话控制；画面是像素流，不记录输入。
func (m *Module) HandleVNCWS(c *gin.Context) {
	row, err := m.loadInstance(c.Param("id"))
	if err != nil {
		coreErrJSON(c, 400, err.Error())
		return
	}
	if row.Engine != engineKVM {
		coreErrJSON(c, 400, "VNC 控制台仅 KVM 入口提供")
		return
	}
	if !m.engineInstalled(engineKVM) {
		coreErrJSON(c, 400, "KVM 入口未安装")
		return
	}
	port, err := vncPortOf(row.Name)
	if err != nil {
		coreErrJSON(c, 400, "获取 VNC 端口失败（虚拟机需处于运行状态）: "+err.Error())
		return
	}
	// RUN-14：转发前核对 graphics 监听确为回环——老实例可能由默认配置生成
	//（listen 非 127.0.0.1 时像素流会对面板外暴露），不满足约束拒绝开放转发。
	if out, _, derr := execx.Run("virt:kvm", 15*time.Second, "virsh", "-c", "qemu:///system", "dumpxml", row.Name); derr == nil {
		loopback := false
		for _, ln := range strings.Split(out, "\n") {
			if g := strings.TrimSpace(ln); strings.Contains(g, "<graphics") && strings.Contains(g, "type='vnc'") {
				if strings.Contains(g, "listen='127.0.0.1'") || !strings.Contains(g, "listen=") {
					loopback = true
				}
				break
			}
		}
		if !loopback {
			coreErrJSON(c, 400, "VNC 监听不满足回环约束（graphics 非 127.0.0.1），已拒绝开放控制台；请重建虚拟机或在 virt-manager 中修正 graphics 监听地址")
			return
		}
	}
	ws, err := consoleUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(1 << 20) // VNC 帧更大（像素流），限 1MB
	w := &wsSerial{ws: ws}
	slog.Info("VNC 会话建立", "user", c.GetString("user"), "instance", row.Name,
		"port", port, "ip", c.ClientIP())
	defer slog.Info("VNC 会话结束", "user", c.GetString("user"), "instance", row.Name, "ip", c.ClientIP())

	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 5*time.Second)
	if err != nil {
		_ = w.writeJSON(virtWSMsg{Type: "exit", Data: "无法连接本机 VNC 端口: " + err.Error()})
		return
	}
	defer conn.Close()

	done := make(chan struct{})
	go func() { // tcp → ws（binary）
		defer close(done)
		buf := make([]byte, 32<<10)
		for {
			n, rerr := conn.Read(buf)
			if n > 0 {
				if werr := w.writeMessage(websocket.BinaryMessage, buf[:n]); werr != nil {
					_ = ws.Close()
					return
				}
			}
			if rerr != nil {
				_ = ws.Close()
				return
			}
		}
	}()
	for { // ws → tcp
		mt, data, rerr := ws.ReadMessage()
		if rerr != nil {
			break
		}
		if mt == websocket.TextMessage && strings.HasPrefix(string(data), `{"type"`) {
			continue // 控制帧（前端不会发，防御）
		}
		if _, werr := conn.Write(data); werr != nil {
			_ = ws.Close()
			break
		}
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

// vncPortOf 解析 virsh vncdisplay 输出（如 ":1" → 5901；"127.0.0.1:2" → 5902）。
func vncPortOf(name string) (int, error) {
	out, _, err := execx.Run("virt:kvm", 15*time.Second, "virsh", "-c", "qemu:///system", "vncdisplay", name)
	if err != nil {
		return 0, err
	}
	line := strings.TrimSpace(out)
	// 形如 ":0" / ":1" / "127.0.0.1:0"
	idx := strings.LastIndexByte(line, ':')
	if idx < 0 {
		return 0, fmt.Errorf("输出异常: %q", line)
	}
	display, err := strconv.Atoi(strings.TrimSpace(line[idx+1:]))
	if err != nil || display < 0 {
		return 0, fmt.Errorf("显示号解析失败: %q", line)
	}
	return 5900 + display, nil
}

// parseIntOr 查询参数解析（term 同款）。
func parseIntOr(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil && n > 0 && n < 500 {
		return n
	}
	return def
}

// coreErrJSON WS 升级前的业务错误（JSON 响应体）。
func coreErrJSON(c *gin.Context, code int, msg string) {
	c.JSON(http.StatusOK, gin.H{"code": code, "msg": msg})
}

// errString err 判空转字符串。
func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
