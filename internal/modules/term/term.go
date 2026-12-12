// Package term Web 终端：WebSocket ↔ PTY。
package term

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/auth"
	"cnb.cool/hanyuxin/panel/internal/config"
	"cnb.cool/hanyuxin/panel/internal/execx"
	"cnb.cool/hanyuxin/panel/internal/keyref"
	"cnb.cool/hanyuxin/panel/internal/platform"
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		if r.Header.Get("Origin") == "" {
			return true
		}
		u, err := url.Parse(r.Header.Get("Origin"))
		return err == nil && u.Host == r.Host
	},
}

// maxWSRead 终端 WS 单帧读上限（64KB）：cred 消息含私钥也远小于此值。
const maxWSRead = 64 << 10

// wsWriter gorilla/websocket 同一时刻仅允许一个并发写者；
// 终端的输出协程、空闲提醒与退出帧可能并发写，统一经此串行化。
type wsWriter struct {
	mu sync.Mutex
	ws *websocket.Conn
}

func (w *wsWriter) writeJSON(v any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	// DATA-06：写期限防慢消费者阻塞（写循环挂在无期限 Write 上会卡死终端收尾）；
	// 写失败即主动关闭连接，让读循环/收尾流程退出，不留半开连接。
	_ = w.ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	err := w.ws.WriteJSON(v)
	if err != nil {
		_ = w.ws.Close()
	}
	return err
}

func (w *wsWriter) writeMessage(mt int, data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	err := w.ws.WriteMessage(mt, data)
	if err != nil {
		_ = w.ws.Close()
	}
	return err
}

// writePTYOutput PTY 原始字节以二进制帧发送（NET-OPT P0-6/B1）：按文本帧发时
// 8KB 读取可能把一个多字节 UTF-8 字符切成两帧，每帧单独看都是非法 UTF-8
// （输出非 UTF-8 内容时同理），表现为中文乱码、部分浏览器直接断开。
// 前端以 TextDecoder 流式解码跨帧拼接。
func (w *wsWriter) writePTYOutput(data []byte) error {
	return w.writeMessage(websocket.BinaryMessage, data)
}

// idleMonitor 终端会话空闲监控（NET-OPT B2）：最后一次输入超过 10 分钟发 idle 提醒帧
// （前端弹窗确认），提醒后仍未活动超过 15 分钟服务端主动断开——关掉的标签页若未
// 触发关闭帧，PTY 与 goroutine 不再无限期留存。SSH 终端原有此机制，本机/容器终端
// 现统一接入（行为与 SSH 一致）。
type idleMonitor struct {
	mu     sync.Mutex
	last   time.Time
	warned bool
}

func (im *idleMonitor) touch() {
	im.mu.Lock()
	im.last = time.Now()
	im.warned = false
	im.mu.Unlock()
}

func startIdleMonitor(w *wsWriter, done <-chan struct{}) *idleMonitor {
	const idleWarn = 10 * time.Minute
	const idleDrop = 15 * time.Minute
	im := &idleMonitor{last: time.Now()}
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				im.mu.Lock()
				idle := time.Since(im.last)
				wasWarned := im.warned
				im.mu.Unlock()
				if idle > idleWarn && !wasWarned {
					_ = w.writeJSON(wsMsg{Type: "idle", Data: fmt.Sprintf("已空闲 %s，确认继续使用？超过 %s 将自动断开", "10 分钟", "15 分钟")})
					im.mu.Lock()
					im.warned = true
					im.mu.Unlock()
				} else if idle > idleDrop {
					_ = w.writeJSON(wsMsg{Type: "exit", Data: "会话空闲超时，已自动断开"})
					_ = w.ws.Close()
					return
				}
			}
		}
	}()
	return im
}

type wsMsg struct {
	Type string `json:"type"` // input | resize | cred | idle | connected | exit
	Data string `json:"data"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
	// cred（快速连接）专用字段
	Host       string `json:"host,omitempty"`
	Port       int    `json:"port,omitempty"`
	Username   string `json:"username,omitempty"`
	AuthType   string `json:"auth_type,omitempty"`
	Password   string `json:"password,omitempty"`
	PrivateKey string `json:"private_key,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
}

// TerminalLog 终端命令行记录。
type TerminalLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Username  string    `gorm:"size:64;index" json:"username"`
	Line      string    `gorm:"size:512" json:"line"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
}

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]|\x1b\][^\x07\x1b]*\x07|\x1b[()][B0]`)

// Register 注册终端路由（须挂在鉴权中间件之后）与命令记录查询。
func Register(api gin.IRouter, db *gorm.DB) {
	if err := db.AutoMigrate(&TerminalLog{}); err != nil {
		slog.Warn("终端记录表迁移失败", "err", err)
	}
	api.GET("/ws/terminal", auth.RequireExecution(), func(c *gin.Context) { handle(c, db) })
}

// RegisterDockerExec 容器终端 WS：?name=<容器名>&sh=bash。
// docker exec 交互（复用本机终端 PTY 通道）；sh 缺省 bash，bash 不存在自动回退 sh。
// 输入逐行落 TerminalLog（与本机/SSH 终端同一记录器），保证留痕完整。
func RegisterDockerExec(api gin.IRouter, db *gorm.DB) {
	api.GET("/ws/docker-exec", auth.RequireExecution(), func(c *gin.Context) { handleDockerExec(c, db) })
}

// RegisterSSH 多标签 SSH 终端 WS：?host_id=N 或 ?quick=1（临时连接，凭据在首条消息里，用后即弃）。
func RegisterSSH(api gin.IRouter, db *gorm.DB, cfg *config.Config) {
	initCrypt(cfg)
	if err := db.AutoMigrate(&SSHHost{}); err != nil {
		slog.Warn("SSH 主机表迁移失败", "err", err)
	}
	api.GET("/ws/ssh", auth.RequireExecution(), func(c *gin.Context) { handleSSH(c, db) })
}

// handleSSH SSH 远程终端会话。
// 连接方式二选一：
//  1. ?host_id=N —— 使用收藏主机存储的加密凭据；
//  2. 首条 wsMsg{Type:"cred", ...} —— 临时快速连接，凭据仅存于本次会话内存，连接结束即丢弃。
//
// 会话空闲（无 input）超过 idleSeconds 触发提醒帧 {type:"idle"}，前端弹窗确认；再超时服务端断开。
func handleSSH(c *gin.Context, db *gorm.DB) {
	ws, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(maxWSRead)
	w := &wsWriter{ws: ws}
	user := c.GetString("user")
	rec := &lineRecorder{user: user, db: db}

	cols := uint16(parseIntDefault(c.Query("cols"), 120))
	rows := uint16(parseIntDefault(c.Query("rows"), 32))

	var cli *SSHSession
	var hostName string

	if hid := parseIntDefault(c.Query("host_id"), 0); hid > 0 {
		var h SSHHost
		if err := db.First(&h, hid).Error; err != nil {
			_ = w.writeJSON(wsMsg{Type: "exit", Data: "主机不存在或已删除"})
			return
		}
		if h.Name == "" {
			h.Name = h.Host
		}
		hostName = h.Name
		cli, err = sshDial(db, &h, cols, rows)
	} else {
		// 等待首条凭据消息
		var m wsMsg
		if err := ws.ReadJSON(&m); err != nil || m.Type != "cred" {
			return
		}
		hostName = m.Host
		cli, err = dialQuick(db, m, cols, rows)
	}
	if err != nil {
		_ = w.writeJSON(wsMsg{Type: "exit", Data: "SSH 连接失败: " + err.Error()})
		return
	}
	defer cli.Close()
	slog.Info("SSH 终端会话建立", "user", user, "host", hostName, "ip", c.ClientIP())
	_ = w.writeJSON(wsMsg{Type: "connected", Data: hostName})

	// 空闲监控：最后一次 input 时间；提醒后仍未活动则断开
	done := make(chan struct{})
	defer close(done)
	im := startIdleMonitor(w, done)

	var wg sync.WaitGroup
	// ssh pty → ws
	wg.Add(1)
	go func() {
		defer wg.Done()
		buf := make([]byte, 8192)
		for {
			n, err := cli.Read(buf)
			if n > 0 {
				if werr := w.writePTYOutput(buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				_ = ws.Close()
				return
			}
		}
	}()

	// ws → ssh pty
	for {
		var m wsMsg
		if err := ws.ReadJSON(&m); err != nil {
			break
		}
		switch m.Type {
		case "input":
			im.touch()
			if _, werr := cli.Write([]byte(m.Data)); werr != nil {
				slog.Debug("SSH 终端写入失败", "err", werr)
			}
			rec.Feed(m.Data)
		case "resize":
			_ = cli.Resize(m.Cols, m.Rows)
		}
	}
	cli.Close()
	wg.Wait()
	slog.Info("SSH 终端会话结束", "user", user, "host", hostName, "ip", c.ClientIP())
}

// dialQuick 临时快速连接（凭据仅在内存中短暂使用，不落库）。
// B3：快速连接同样走 TOFU 指纹校验（按 host:port 维度持久化，重连陌生主机即告警）。
func dialQuick(db *gorm.DB, m wsMsg, cols, rows uint16) (*SSHSession, error) {
	keyMat := m.PrivateKey
	if m.AuthType == "key" && strings.TrimSpace(keyMat) != "" {
		resolved, err := keyref.ResolveKeyMaterial(keyMat)
		if err != nil {
			return nil, err
		}
		keyMat = resolved
	}
	h := &SSHHost{
		Host: m.Host, Port: m.Port, Username: m.Username,
		AuthType: m.AuthType, Password: encrypt(m.Password),
		PrivateKey: encrypt(keyMat), Passphrase: encrypt(m.Passphrase),
	}
	if h.Port <= 0 {
		h.Port = 22
	}
	return sshDial(db, h, cols, rows)
}

// lineRecorder 逐行记录终端输入（回车触发落库，剥离 ANSI 转义）。
type lineRecorder struct {
	user string
	db   *gorm.DB
	mu   sync.Mutex
	buf  strings.Builder
}

// secretRe 命令行中的敏感参数（密码/令牌/密钥）。
var secretRe = regexp.MustCompile(`(-p|--password[= ]|PWD=|PASSWD=|PASSWORD=|TOKEN=|SECRET=|API[_-]?KEY=)\S*`)

// maskSecrets 终端命令落库前掩码敏感参数。
func maskSecrets(line string) string {
	return secretRe.ReplaceAllString(line, "$1***")
}

func (r *lineRecorder) Feed(data string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf.WriteString(data)
	for {
		b := r.buf.String()
		idx := strings.IndexAny(b, "\r\n")
		if idx < 0 {
			return
		}
		line := b[:idx]
		r.buf.Reset()
		r.buf.WriteString(b[idx+1:])
		line = ansiRe.ReplaceAllString(line, "")
		line = maskSecrets(line)
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(line) > 500 {
			line = line[:500]
		}
		db := r.db
		user := r.user
		entry := TerminalLog{Username: user, Line: line, CreatedAt: time.Now()}
		db.Create(&entry)
	}
}

// NewLineRecorder 供容器终端、节点终端等通道复用的行记录器，
// 保证所有终端入口留痕一致（进入 TerminalLog 表）。
func NewLineRecorder(user string, db *gorm.DB) *lineRecorder {
	return &lineRecorder{user: user, db: db}
}

func handle(c *gin.Context, db *gorm.DB) {
	ws, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(maxWSRead)
	w := &wsWriter{ws: ws}
	user := c.GetString("user")
	rec := &lineRecorder{user: user, db: db}

	cols := uint16(parseIntDefault(c.Query("cols"), 120))
	rows := uint16(parseIntDefault(c.Query("rows"), 32))
	term, err := platform.StartTerminal(cols, rows)
	if err != nil {
		_ = w.writeJSON(wsMsg{Type: "exit", Data: err.Error()})
		return
	}
	defer term.Close()
	slog.Info("终端会话建立", "user", c.GetString("user"), "ip", c.ClientIP())

	// NET-OPT B2：本机终端同样接入空闲监控（与 SSH 一致，10 分钟提醒 / 15 分钟断开）
	done := make(chan struct{})
	defer close(done)
	im := startIdleMonitor(w, done)

	var wg sync.WaitGroup
	// pty → ws
	wg.Add(1)
	go func() {
		defer wg.Done()
		buf := make([]byte, 8192)
		for {
			n, err := term.Read(buf)
			if n > 0 {
				if werr := w.writePTYOutput(buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				_ = ws.Close()
				return
			}
		}
	}()

	// ws → pty
	for {
		var m wsMsg
		if err := ws.ReadJSON(&m); err != nil {
			break
		}
		switch m.Type {
		case "input":
			im.touch()
			if _, err := term.Write([]byte(m.Data)); err != nil {
				slog.Debug("终端写入失败", "err", err)
			}
			rec.Feed(m.Data)
		case "resize":
			_ = term.Resize(m.Cols, m.Rows)
		}
	}
	term.Close()
	wg.Wait()
	slog.Info("终端会话结束", "user", c.GetString("user"), "ip", c.ClientIP())
}

func parseIntDefault(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil && n > 0 && n < 500 {
		return n
	}
	return def
}

// handleDockerExec 容器内终端会话：校验容器存在且运行中后走 PTY 桥接（同本机终端）。
func handleDockerExec(c *gin.Context, db *gorm.DB) {
	ws, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(maxWSRead)
	w := &wsWriter{ws: ws}

	name := c.Query("name")
	if name == "" || strings.ContainsAny(name, `/\ "';$`) {
		_ = w.writeJSON(wsMsg{Type: "exit", Data: "容器名非法"})
		return
	}
	// 容器存在且运行中才允许 exec
	out, _, err := execx.Run("term", 10*time.Second, "docker", "inspect", "-f", "{{.State.Running}}", name)
	if err != nil {
		_ = w.writeJSON(wsMsg{Type: "exit", Data: "容器不存在或 docker 不可用"})
		return
	}
	if strings.TrimSpace(out) != "true" {
		_ = w.writeJSON(wsMsg{Type: "exit", Data: "容器未运行，请先启动容器"})
		return
	}

	cols := uint16(parseIntDefault(c.Query("cols"), 120))
	rows := uint16(parseIntDefault(c.Query("rows"), 32))
	sh := c.Query("sh")
	if sh == "" {
		sh = "bash"
	}
	term, err := platform.StartExecTerminal(cols, rows, name, sh)
	if err != nil && sh == "bash" {
		term, err = platform.StartExecTerminal(cols, rows, name, "sh") // bash 不存在回退 sh
	}
	if err != nil {
		_ = w.writeJSON(wsMsg{Type: "exit", Data: "容器终端启动失败: " + err.Error()})
		return
	}
	defer term.Close()
	user := c.GetString("user")
	rec := &lineRecorder{user: user, db: db}
	slog.Info("容器终端会话建立", "user", user, "container", name, "ip", c.ClientIP())

	// NET-OPT B2：容器终端同样接入空闲监控（与 SSH 一致，10 分钟提醒 / 15 分钟断开）
	done := make(chan struct{})
	defer close(done)
	im := startIdleMonitor(w, done)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		buf := make([]byte, 8192)
		for {
			n, rerr := term.Read(buf)
			if n > 0 {
				if werr := w.writePTYOutput(buf[:n]); werr != nil {
					return
				}
			}
			if rerr != nil {
				_ = ws.Close()
				return
			}
		}
	}()
	for {
		var m wsMsg
		if err := ws.ReadJSON(&m); err != nil {
			break
		}
		switch m.Type {
		case "input":
			im.touch()
			if _, err := term.Write([]byte(m.Data)); err != nil {
				slog.Debug("容器终端写入失败", "err", err)
			}
			rec.Feed(m.Data)
		case "resize":
			_ = term.Resize(m.Cols, m.Rows)
		}
	}
	term.Close()
	wg.Wait()
	slog.Info("容器终端会话结束", "user", user, "container", name, "ip", c.ClientIP())
}
