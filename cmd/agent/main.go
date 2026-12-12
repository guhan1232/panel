// clupanel-agent —— 云枢面板多节点 Agent：反连面板上报指标并执行下发的命令。
//
// 用法: clupanel-agent -s ws://<面板IP>:<端口> -t <节点token> [-name <节点名>]
package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
	"cnb.cool/hanyuxin/panel/internal/platform"
)

type fileEntry struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	IsDir   bool   `json:"is_dir"`
	Mode    string `json:"mode"`
	ModTime string `json:"mod_time"`
}

type msgOut struct {
	Type     string      `json:"type"`
	Hostname string      `json:"hostname,omitempty"`
	OS       string      `json:"os,omitempty"`
	Arch     string      `json:"arch,omitempty"`
	Version  string      `json:"version,omitempty"`
	ID       string      `json:"id,omitempty"`
	Output   string      `json:"output,omitempty"`
	Exit     int         `json:"exit,omitempty"`
	Err      string      `json:"err,omitempty"`
	Sample   *sample     `json:"sample,omitempty"`
	Data     string      `json:"data,omitempty"`     // file read 的 base64
	Entries  []fileEntry `json:"entries,omitempty"`  // file ls
	DataB64  bool        `json:"data_b64,omitempty"` // Output 是否 base64（term_out 二进制安全）
	Token    string      `json:"token,omitempty"`    // hello 携带接入 token（不出现在 URL）
	Name     string      `json:"name,omitempty"`     // hello 携带节点名
}

type sample struct {
	CPU      float64 `json:"cpu"`
	MemPct   float64 `json:"mem_pct"`
	MemUsed  uint64  `json:"mem_used"`
	MemTotal uint64  `json:"mem_total"`
	Recv     uint64  `json:"recv"`
	Sent     uint64  `json:"sent"`
	Load1    float64 `json:"load1"`
}

type msgIn struct {
	Type       string `json:"type"`
	ID         string `json:"id"`
	Script     string `json:"script"`
	TimeoutSec int    `json:"timeout_sec"`
	Path       string `json:"path,omitempty"`
	Data       string `json:"data,omitempty"` // file write 的 base64 内容 / term_in 输入
	Force      bool   `json:"force,omitempty"`
	Cols       uint16 `json:"cols,omitempty"` // term_open/term_resize 窗口尺寸（NET-OPT B3）
	Rows       uint16 `json:"rows,omitempty"`
}

type conn struct {
	ws *websocket.Conn
	mu sync.Mutex
}

// wsWriteTimeout 单帧写期限：面板侧 TCP 卡住时不拖死采样器/命令回传（与面板 P0-2 对称）。
const wsWriteTimeout = 10 * time.Second

// NET-OPT P0-3：心跳参数。ping 每 20s 一次，面板 gorilla 默认处理器自动回 pong；
// 60s 内未收到任何帧（含 pong）判定链路死亡，断线重连，不再等 TCP 重传超时。
const (
	pingInterval  = 20 * time.Second
	pingTimeout   = 5 * time.Second
	agentReadIdle = 60 * time.Second
)

// NET-OPT A9：exec/file 并发上限，超出的在 channel 上排队（面板侧各有超时兜底）。
var taskSlots = make(chan struct{}, 8)

// NET-OPT P0-5：文件分片参数。片大小不超过 1MB 原始字节，保证 base64 编码后
// 仍低于面板 4MB 单帧读上限。
const (
	fileChunkSize = 1 << 20
	maxFileRead   = 8 << 20
)

// execCancels 运行中脚本执行任务的取消函数注册表（execID → cancel）。
// RUN-11 取消协议：面板下发 exec_cancel 时终止对应远端脚本进程——
// 取消成功必须表示副作用停止，不靠面板侧放弃等待来伪造。
var execCancels sync.Map

func (c *conn) send(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.ws.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	if err := c.ws.WriteJSON(v); err != nil {
		_ = c.ws.Close()
		return err
	}
	return nil
}

// sendBinary 二进制帧发送（NET-OPT B4）：终端输出不再走 JSON+base64 文本帧。
func (c *conn) sendBinary(p []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.ws.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	if err := c.ws.WriteMessage(websocket.BinaryMessage, p); err != nil {
		_ = c.ws.Close()
		return err
	}
	return nil
}

// heartbeat 周期 ping 保活。WriteControl 可与其他写并发，无需经 conn.mu；
// 写失败即关闭连接，让读循环退出触发重连。
func heartbeat(ctx context.Context, ws *websocket.Conn) {
	t := time.NewTicker(pingInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(pingTimeout)); err != nil {
				_ = ws.Close()
				return
			}
		}
	}
}

func main() {
	server := flag.String("s", "", "面板地址，如 ws://1.2.3.4:24567")
	token := flag.String("t", "", "节点接入 token（面板-节点管理页获取；建议配合 systemd EnvironmentFile 传入，避免出现在 ps/命令历史）")
	tokenFile := flag.String("token-file", "", "token 文件路径（0600，优先于 -t；面板 SSH 接入默认使用此方式，token 不出现在 ps/unit）")
	name := flag.String("name", "", "节点名称（默认取主机名）")
	caPin := flag.String("ca-pin", "", "面板 TLS 证书 SPKI SHA256 指纹（hex 或 base64，须通过可信渠道核对）。指定后仅允许 TLS 并严格校验 pin；未指定时使用系统 CA 校验")
	flag.Parse()

	// token 解析：-token-file 优先（0600 文件，防 ps/命令历史泄露）
	if *tokenFile != "" {
		if b, err := os.ReadFile(*tokenFile); err == nil {
			t := strings.TrimSpace(string(b))
			if t != "" {
				*token = t
			}
		} else {
			fmt.Fprintf(os.Stderr, "读取 token 文件失败: %v\n", err)
			os.Exit(1)
		}
	}
	if *server == "" || *token == "" {
		fmt.Fprintln(os.Stderr, "用法: clupanel-agent -s ws://<面板IP>:<端口> -t <token> [-name <节点名>] [-ca-pin <指纹>]（或 -token-file <路径> 替代 -t）")
		os.Exit(1)
	}
	nodeName := *name
	if nodeName == "" {
		hn, _ := os.Hostname()
		nodeName = hn
	}

	hi, _ := host.Info()
	hostname := hi.Hostname

	slog.Info("clupanel-agent 启动", "version", core.Version, "server", *server, "name", nodeName)

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	// NET-OPT A12：指数退避（上限 60s）+ 随机抖动，避免面板重启时全部 agent 同一
	// 时刻重连；连接稳定运行达到 backoffReset 后重置，避免一次抖动后长期保持大退避。
	const backoffBase = 3 * time.Second
	const backoffMax = 60 * time.Second
	const backoffReset = 60 * time.Second
	backoff := backoffBase
	for {
		select {
		case <-quit:
			slog.Info("agent 退出")
			return
		default:
		}
		start := time.Now()
		if err := run(*server, *token, nodeName, hostname, *caPin, quit); err != nil {
			slog.Warn("连接中断", "err", err, "reconnect_in", backoff)
		}
		if time.Since(start) >= backoffReset {
			backoff = backoffBase
		} else if backoff < backoffMax {
			backoff *= 2
		}
		select {
		case <-quit:
			slog.Info("agent 退出")
			return
		case <-time.After(backoff + rand.N(backoff/2)):
		}
	}
}

func run(server, token, nodeName, hostname, caPin string, quit <-chan os.Signal) error {
	wsURL, err := toWSUrl(server)
	if err != nil {
		return err
	}
	// token/name 不再进入 URL 查询参数（可能落入反代访问日志），改为握手后首条 hello 携带；
	// 面板同时兼容旧版 query 方式（v0.42.20+ 优先 hello）。
	dialURL := wsURL + "/api/ws/agent"
	tlsCfg, err := agentTLSConfig(wsURL, caPin)
	if err != nil {
		return err
	}
	dialer := &websocket.Dialer{TLSClientConfig: tlsCfg, HandshakeTimeout: 15 * time.Second}
	ws, _, err := dialer.Dial(dialURL, nil)
	if err != nil {
		return fmt.Errorf("连接面板失败: %w", err)
	}
	defer ws.Close()
	c := &conn{ws: ws}

	hi, _ := host.Info()
	if err := c.send(msgOut{
		Type: "hello", Hostname: hostname, OS: hi.OS + " " + hi.Platform,
		Arch: hi.KernelArch, Version: core.Version,
		Token: token, Name: nodeName,
	}); err != nil {
		return err
	}
	slog.Info("已连接面板并注册")

	// 连接断开时结束全部终端子进程，避免残留交互 shell
	defer cleanupTerms()

	// 指标采样上报（15s）
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go sampler(ctx, c)
	// NET-OPT P0-3：心跳保活（面板 pong 自动刷新读期限）
	go heartbeat(ctx, ws)
	// pong 到达时刷新读期限
	ws.SetPongHandler(func(string) error {
		return ws.SetReadDeadline(time.Now().Add(agentReadIdle))
	})

	// 读取面板下发
	for {
		_ = ws.SetReadDeadline(time.Now().Add(agentReadIdle))
		var in msgIn
		if err := ws.ReadJSON(&in); err != nil {
			return err
		}
		switch in.Type {
		case "exec":
			go func() {
				taskSlots <- struct{}{}
				defer func() { <-taskSlots }()
				handleExec(c, in)
			}()
		case "exec_cancel":
			// RUN-11 取消协议：终止对应执行任务的脚本进程（不存在时忽略——
			// 可能已完成，面板侧对账会收到正常结束的结果）。
			if fn, ok := execCancels.Load(in.ID); ok {
				fn.(context.CancelFunc)()
				slog.Info("已取消远端脚本执行", "id", in.ID)
			}
		case "file":
			go func() {
				taskSlots <- struct{}{}
				defer func() { <-taskSlots }()
				handleFile(c, in)
			}()
		case "term_open":
			handleTermOpen(c, in)
		case "term_in":
			handleTermIn(in)
		case "term_resize":
			handleTermResize(in)
		case "term_close":
			handleTermClose(in)
		}
	}
}

// agentTLSConfig 将系统 CA 信任与显式 SPKI pin 信任分开。pin 是唯一信任锚，
// 不先做 CA 校验（允许自签）；任何 pin 不匹配均在 WebSocket/hello 发送前失败。
func agentTLSConfig(wsURL, caPin string) (*tls.Config, error) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	pin := strings.TrimSpace(caPin)
	if pin == "" {
		return cfg, nil
	}
	u, err := url.Parse(wsURL)
	if err != nil || u.Scheme != "wss" || u.Host == "" {
		return nil, fmt.Errorf("配置 --ca-pin 时必须使用 https/wss，禁止明文传输")
	}
	// 配置错误在连接前报出，而不是退回无校验模式。
	hexPin, hexErr := hex.DecodeString(pin)
	base64Pin, base64Err := base64.StdEncoding.DecodeString(pin)
	if (hexErr != nil || len(hexPin) != sha256.Size) && (base64Err != nil || len(base64Pin) != sha256.Size) {
		return nil, fmt.Errorf("--ca-pin 必须是 SHA256 hex 或 base64 指纹")
	}
	cfg.InsecureSkipVerify = true //nolint:gosec // 由下面的严格 pin 校验替代 CA 校验，绝不无条件放行
	cfg.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return fmt.Errorf("面板未出示证书")
		}
		return verifyCAPin([][]byte{cs.PeerCertificates[0].Raw}, pin)
	}
	return cfg, nil
}

// verifyCAPin 校验面板证书 SPKI SHA256 指纹（接受 hex 或 base64 两种写法）。
func verifyCAPin(rawCerts [][]byte, pin string) error {
	if len(rawCerts) == 0 {
		return fmt.Errorf("面板未出示证书")
	}
	cert, err := x509.ParseCertificate(rawCerts[0])
	if err != nil {
		return fmt.Errorf("解析面板证书失败: %w", err)
	}
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	got := hex.EncodeToString(sum[:])
	want := strings.ToLower(strings.TrimSpace(pin))
	if got == want {
		return nil
	}
	if b, err := base64.StdEncoding.DecodeString(pin); err == nil && len(b) == sha256.Size {
		if got == hex.EncodeToString(b) {
			return nil
		}
	}
	return fmt.Errorf("面板证书指纹不匹配: got sha256/%s，请核对 --ca-pin", got)
}

func handleExec(c *conn, in msgIn) {
	timeout := time.Duration(in.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// RUN-11：注册取消函数，面板可经 exec_cancel 终止本脚本进程。
	if in.ID != "" {
		execCancels.Store(in.ID, cancel)
		defer execCancels.Delete(in.ID)
	}
	output, exit, err := execx.RunShellContext(ctx, "agent:"+in.ID, in.Script)
	res := msgOut{Type: "exec_result", ID: in.ID, Output: output, Exit: exit}
	if err != nil {
		res.Err = err.Error()
	}
	if err := c.send(res); err != nil {
		slog.Warn("回传执行结果失败", "id", in.ID, "err", err)
	}
}

// handleFile 文件操作：ls | read | write | delete。
// 设计说明：Agent 管理通道等效 root（面板下发任意命令的既有能力），文件接口
// 不做"允许路径"白名单；仅拒绝 `..` 字面量穿越误用，删除另有系统目录拒止名单。
func handleFile(c *conn, in msgIn) {
	res := msgOut{Type: "file_result", ID: in.ID}
	defer func() {
		if r := recover(); r != nil {
			res.Err = fmt.Sprintf("panic: %v", r)
			_ = c.send(res)
		}
	}()
	// 路径安全：禁止 .. 穿越（误用防护；能力上 agent 本身等效 root）
	if strings.Contains(in.Path, "..") {
		res.Err = "路径不允许包含 .."
		_ = c.send(res)
		return
	}
	// Script 字段在此协议中作为 file op 传递（ls/read/write/delete）
	switch in.Script {
	case "ls":
		entries, err := os.ReadDir(in.Path)
		if err != nil {
			res.Err = err.Error()
			break
		}
		out := []fileEntry{}
		for _, e := range entries {
			fi, _ := e.Info()
			var size int64
			var mode, mt string
			if fi != nil {
				size = fi.Size()
				mode = fi.Mode().String()
				mt = fi.ModTime().Format("2006-01-02 15:04:05")
			}
			out = append(out, fileEntry{Name: e.Name(), Size: size, IsDir: e.IsDir(), Mode: mode, ModTime: mt})
		}
		res.Entries = out
	case "read":
		// NET-OPT P0-5（A6/F2）：分片流式读取——1MB 一片（base64 后约 1.37MB，
		// 低于面板 4MB 单帧读上限），先发 file_chunk 若干再发不带 Data 的
		// file_result 终帧。旧版 agent 的"整文件单帧"超过 4MB 时会被面板
		// SetReadLimit 直接关闭整条连接。老面板会忽略 file_chunk（未知类型），
		// 升级顺序：先面板后 agent。
		fi, err := os.Stat(in.Path)
		if err != nil {
			res.Err = err.Error()
			break
		}
		if fi.IsDir() {
			res.Err = "不能读取目录"
			break
		}
		if fi.Size() > maxFileRead {
			res.Err = "文件超过 8MB，请用其他方式传输"
			break
		}
		f, err := os.Open(in.Path)
		if err != nil {
			res.Err = err.Error()
			break
		}
		buf := make([]byte, fileChunkSize)
		for {
			n, rerr := f.Read(buf)
			if n > 0 {
				if serr := c.send(msgOut{Type: "file_chunk", ID: in.ID, Data: base64.StdEncoding.EncodeToString(buf[:n])}); serr != nil {
					_ = f.Close()
					return // 连接已断，终帧无从送达，面板侧断开清理会失败该调用
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				res.Err = rerr.Error()
				break
			}
		}
		_ = f.Close()
	case "write":
		data, err := base64.StdEncoding.DecodeString(in.Data)
		if err != nil {
			res.Err = err.Error()
			break
		}
		if err := os.WriteFile(in.Path, data, 0o644); err != nil {
			res.Err = err.Error()
			break
		}
	case "delete":
		if !in.Force {
			res.Err = "删除需确认"
			break
		}
		if deleteDenied(in.Path) {
			res.Err = "该路径属于系统关键目录，禁止删除"
			break
		}
		if err := os.RemoveAll(in.Path); err != nil {
			res.Err = err.Error()
		}
	default:
		res.Err = "未知文件操作"
	}
	if err := c.send(res); err != nil {
		slog.Warn("回传文件结果失败", "id", in.ID, "err", err)
	}
}

// protectedDeletePaths 删除拒止名单：系统关键目录本身不可删（目录内文件不受限）。
var protectedDeletePaths = []string{
	"/", "/bin", "/boot", "/dev", "/etc", "/lib", "/lib32", "/lib64",
	"/proc", "/run", "/sbin", "/sys", "/usr", "/var",
}

func deleteDenied(p string) bool {
	p = filepath.Clean(strings.TrimSpace(p))
	for _, d := range protectedDeletePaths {
		if p == d {
			return true
		}
	}
	return false
}

// ---- 节点终端：PTY 子进程流式转发 ----

// agentTerm NET-OPT B3：终端以 PTY 启动（有 TTY、可传窗口大小），
// 替代此前 StdinPipe/StdoutPipe 的无 TTY 方式。
type agentTerm struct {
	t *platform.Terminal
}

var terms = struct {
	mu sync.Mutex
	m  map[string]*agentTerm
}{m: map[string]*agentTerm{}}

func handleTermOpen(c *conn, in msgIn) {
	t, err := platform.StartAgentTerminal(in.Cols, in.Rows)
	if err != nil {
		_ = c.send(msgOut{Type: "term_out", ID: in.ID, Output: "打开终端失败: " + err.Error()})
		return
	}
	terms.mu.Lock()
	terms.m[in.ID] = &agentTerm{t: t}
	terms.mu.Unlock()
	slog.Info("节点终端会话开启", "id", in.ID, "cols", in.Cols, "rows", in.Rows)
	// NET-OPT B4：输出走二进制帧（termID\npayload），去掉 base64+JSON 双重封装
	// （体积省约三分之一，面板也不用再解码）；读缓冲 64KB 自然合并突发输出。
	go func() {
		prefix := []byte(in.ID + "\n")
		buf := make([]byte, 64<<10)
		for {
			nr, rerr := t.Read(buf)
			if nr > 0 {
				frame := make([]byte, 0, len(prefix)+nr)
				frame = append(frame, prefix...)
				frame = append(frame, buf[:nr]...)
				if serr := c.sendBinary(frame); serr != nil {
					break
				}
			}
			if rerr != nil {
				_ = c.send(msgOut{Type: "term_out", ID: in.ID, Output: "\r\n[会话已结束]"})
				break
			}
		}
		terms.mu.Lock()
		delete(terms.m, in.ID)
		terms.mu.Unlock()
		t.Close()
	}()
}

func handleTermIn(in msgIn) {
	terms.mu.Lock()
	t := terms.m[in.ID]
	terms.mu.Unlock()
	if t == nil {
		return
	}
	data, err := base64.StdEncoding.DecodeString(in.Data)
	if err == nil {
		_, _ = t.t.Write(data)
	}
}

// handleTermResize NET-OPT B3：窗口尺寸变化同步到 PTY。
func handleTermResize(in msgIn) {
	terms.mu.Lock()
	t := terms.m[in.ID]
	terms.mu.Unlock()
	if t != nil {
		_ = t.t.Resize(in.Cols, in.Rows)
	}
}

func handleTermClose(in msgIn) {
	terms.mu.Lock()
	t := terms.m[in.ID]
	terms.mu.Unlock()
	if t != nil {
		t.t.Close()
	}
}

// cleanupTerms 连接断开时结束全部终端子进程，避免残留交互 shell。
func cleanupTerms() {
	terms.mu.Lock()
	defer terms.mu.Unlock()
	for id, t := range terms.m {
		t.t.Close()
		delete(terms.m, id)
		slog.Info("节点终端会话随连接断开已结束", "id", id)
	}
}

func sampler(ctx context.Context, c *conn) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	var lastNetTime time.Time
	var last gnet.IOCountersStat
	emit := func() {
		s := &sample{}
		if p, err := cpu.Percent(0, false); err == nil && len(p) > 0 {
			s.CPU = p[0]
		}
		if vm, err := mem.VirtualMemory(); err == nil {
			s.MemPct = vm.UsedPercent
			s.MemUsed = vm.Used
			s.MemTotal = vm.Total
		}
		if n, err := gnet.IOCounters(false); err == nil && len(n) > 0 {
			now := time.Now()
			if !lastNetTime.IsZero() {
				if dt := now.Sub(lastNetTime).Seconds(); dt > 0 {
					dR := int64(n[0].BytesRecv - last.BytesRecv)
					dS := int64(n[0].BytesSent - last.BytesSent)
					if dR < 0 {
						dR = 0
					}
					if dS < 0 {
						dS = 0
					}
					s.Recv = uint64(float64(dR) / dt)
					s.Sent = uint64(float64(dS) / dt)
				}
			}
			last = n[0]
			lastNetTime = now
		}
		if l, err := load.Avg(); err == nil {
			s.Load1 = l.Load1
		}
		if err := c.send(msgOut{Type: "metric", Sample: s}); err != nil {
			slog.Debug("指标上报失败", "err", err)
		}
	}
	emit() // 连接后立即上报一次（首次 CPU 为 0 属正常）
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			emit()
		}
	}
}

func toWSUrl(server string) (string, error) {
	s := strings.TrimSpace(server)
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") &&
		!strings.HasPrefix(s, "ws://") && !strings.HasPrefix(s, "wss://") {
		s = "ws://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("面板地址非法: %s", server)
	}
	switch u.Scheme {
	case "http", "ws":
		u.Scheme = "ws"
	case "https", "wss":
		u.Scheme = "wss"
	}
	return u.String(), nil
}
