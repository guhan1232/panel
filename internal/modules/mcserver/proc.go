// 进程托管：启动 / 停止 / 重启 / 崩溃守护（自动重启）/ Web 控制台数据源。
//
// 说明：execx 面向一次性命令（64KB 输出上限 + 超时整组终止），不适合常驻交互式
// 服务端进程；MC/BDS 需要 stdin 命令下发与 stdout 长时流式输出，故本模块在受控
// 范围内直接使用 os/exec（进程组管理 + 日志落盘 + 输入留痕），不接入 execx。
package mcserver

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/notify"
)

const (
	consoleRingCap   = 800 // 控制台内存环形缓冲行数（WS 连接时先回放）
	gracefulStopWait = 20 * time.Second
	restartDelay     = 5 * time.Second
)

// mcProc 一个运行中的实例进程。
type mcProc struct {
	srv        *McServer
	cmd        *exec.Cmd
	stdin      ioWriteCloser
	cancel     context.CancelFunc
	startedAt  time.Time
	manual     bool // 手动停止；由对应 serverLifecycle 锁保护
	done       chan struct{}
	outputDone chan struct{} // 输出泵退出后才能关闭日志并完成收尾

	subMu   sync.Mutex
	subs    map[chan string]struct{}
	ringMu  sync.Mutex
	ring    []string
	logFile *os.File
}

type ioWriteCloser interface {
	Write(p []byte) (int, error)
	Close() error
}

// procOf 运行中的进程。
func (m *Module) procOf(id uint) (*mcProc, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.procs[id]
	return p, ok
}

// serverLifecycle 串行化同一实例的启动、停止标记、退出回写和配置删除。
// restart 是允许自动重启的进程代次；手动启停会撤销旧代次的重启预约。
// 锁顺序：serverLifecycle → Module.mu；不持 Module.mu 等待生命周期锁/进程退出。
type serverLifecycle struct {
	sync.Mutex
	restart *mcProc
}

func (m *Module) lifecycle(id uint) *serverLifecycle {
	value, _ := m.lifecycles.LoadOrStore(id, &serverLifecycle{})
	return value.(*serverLifecycle)
}

// ---- 启停 ----

// StartServer 启动实例（byFrom 记录触发来源，便于日志）。
func (m *Module) StartServer(s *McServer, byFrom string) error {
	l := m.lifecycle(s.ID)
	l.Lock()
	defer l.Unlock()
	l.restart = nil
	return m.startServerLocked(s.ID, byFrom)
}

// startServerLocked 的检查、创建进程、PID 落库和注册均在实例锁内。
func (m *Module) startServerLocked(id uint, byFrom string) error {
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		return fmt.Errorf("面板正在关闭，不能启动实例")
	}
	if _, ok := m.procs[id]; ok {
		m.mu.Unlock()
		return fmt.Errorf("实例已在运行")
	}
	m.starting.Add(1)
	m.mu.Unlock()
	defer m.starting.Done()

	// 不使用等待锁前加载的旧配置，也不能重新启动已删除的实例。
	var latest McServer
	if err := m.db.First(&latest, id).Error; err != nil {
		return fmt.Errorf("加载实例失败: %w", err)
	}
	s := &latest
	if s.Status == StatusInstalling {
		return fmt.Errorf("实例正在安装中")
	}
	if s.Kind == "bedrock" {
		if _, err := os.Stat(filepath.Join(s.Dir, "bedrock_server")); err != nil {
			return fmt.Errorf("bedrock_server 不存在，请先完成安装")
		}
	} else if s.JarFile == "" && !forgeRunnable(s.Dir) {
		return fmt.Errorf("服务端核心不存在，请先完成安装")
	}

	cmdArgs, env, err := m.buildCommand(s)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, cmdArgs[0], cmdArgs[1:]...)
	cmd.Dir = s.Dir
	cmd.Env = append(os.Environ(), env...)
	cmd.SysProcAttr = procSysAttr() // unix 独立进程组，停止时可整组终止

	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return fmt.Errorf("stdin 管道创建失败: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		cancel()
		return fmt.Errorf("stdout 管道创建失败: %w", err)
	}
	cmd.Stderr = cmd.Stdout // 控制台输出统一并入 stdout 流
	success := false
	defer func() {
		if !success {
			_ = stdin.Close()
			_ = stdout.Close()
			cancel()
		}
	}()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动失败: %w", err)
	}
	res := m.db.Model(&McServer{}).Where("id = ?", id).
		Updates(map[string]any{"status": StatusRunning, "pid": cmd.Process.Pid, "last_exit": "",
			"proc_start_ticks": procStartTicksOf(cmd.Process.Pid)})
	if res.Error != nil || res.RowsAffected != 1 {
		// PID 未成功持久化不能留下无人托管的子进程；失败后允许重试。
		_ = killProcGroup(cmd)
		_ = cmd.Wait()
		return fmt.Errorf("保存进程状态失败: rows=%d, err=%v", res.RowsAffected, res.Error)
	}

	p := &mcProc{
		srv:        s,
		cmd:        cmd,
		stdin:      stdin,
		cancel:     cancel,
		startedAt:  time.Now(),
		done:       make(chan struct{}),
		outputDone: make(chan struct{}),
		subs:       map[chan string]struct{}{},
		ring:       []string{},
	}
	m.openProcLog(p)
	m.mu.Lock()
	m.procs[s.ID] = p
	m.mu.Unlock()

	slog.Info("MC 实例已启动", "server", s.Name, "core", s.Core, "mc", s.MCVersion, "pid", cmd.Process.Pid, "by", byFrom)

	go func() {
		defer close(p.outputDone)
		m.pumpOutput(p, stdout) // 输出流 → 环形缓冲 + 日志 + WS 广播
	}()
	go m.watchExit(p) // 退出守护：手动停止 / 崩溃自动重启 + 通知
	success = true
	return nil
}

// buildCommand 组装启动命令。
// java：java -Xms -Xmx [jvm] -jar server.jar nogui；Forge：sh run.sh（内存参数已写入 user_jvm_args.txt）。
// bedrock：LD_LIBRARY_PATH=. ./bedrock_server。
func (m *Module) buildCommand(s *McServer) ([]string, []string, error) {
	if s.Kind == "bedrock" {
		return []string{filepath.Join(s.Dir, "bedrock_server")},
			[]string{"LD_LIBRARY_PATH=."}, nil
	}
	// Forge run.sh 模式（installer 生成的启动脚本，内存参数写入 user_jvm_args.txt）
	if forgeRunnable(s.Dir) {
		writeForgeJvmArgs(s)
		return []string{"/bin/sh", "run.sh"}, nil, nil
	}
	if s.JarFile == "" {
		return nil, nil, fmt.Errorf("服务端核心缺失，无法启动")
	}
	javaPath := s.JavaPath
	if javaPath == "" {
		javaPath = ResolveJava(m.db, m.dataDir, s.JavaMajor)
	}
	if javaPath == "" {
		javaPath = "java"
	}
	if javaPath != "java" {
		if _, err := os.Stat(javaPath); err != nil {
			return nil, nil, fmt.Errorf("Java 路径无效: %s", javaPath)
		}
	}
	args := []string{
		javaPath,
		"-Xms" + strconv.Itoa(s.MinMem) + "M",
		"-Xmx" + strconv.Itoa(s.MaxMem) + "M",
	}
	if s.JvmOpts != "" {
		args = append(args, strings.Fields(s.JvmOpts)...)
	}
	args = append(args, "-jar", s.JarFile, "nogui")
	return args, nil, nil
}

// forgeRunnable 目录下是否存在 Forge 启动脚本（run.sh）。
func forgeRunnable(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "run.sh"))
	return err == nil
}

// StopServer 优雅停止：发 stop 控制台命令 → 超时整组终止。
func (m *Module) StopServer(s *McServer, byFrom string) error {
	l := m.lifecycle(s.ID)
	l.Lock()
	pending := l.restart != nil
	l.restart = nil
	p, ok := m.procOf(s.ID)
	if !ok {
		if pending {
			err := m.db.Model(&McServer{}).Where("id = ?", s.ID).
				Updates(map[string]any{"status": StatusStopped, "last_exit": "手动停止"}).Error
			l.Unlock()
			return err
		}
		l.Unlock()
		return fmt.Errorf("实例未在运行")
	}
	p.manual = true
	l.Unlock() // watchExit 需要同一把锁收尾，绝不能持锁等待 done。
	slog.Info("MC 实例停止中", "server", s.Name, "by", byFrom)
	_, _ = p.stdin.Write([]byte("stop\n"))
	select {
	case <-p.done:
		return nil
	case <-time.After(gracefulStopWait):
		slog.Warn("MC 实例优雅停止超时，整组终止", "server", s.Name)
		_ = killProcGroup(p.cmd)
		select {
		case <-p.done:
			return nil
		case <-time.After(5 * time.Second):
			return fmt.Errorf("实例停止后仍未完成退出收尾")
		}
	}
}

// Shutdown 面板退出时调用：标记关闭，守护不再自动重启。
func (m *Module) Shutdown() {
	m.mu.Lock()
	if !m.closing {
		m.closing = true
		close(m.closed)
	}
	m.mu.Unlock()
}

// StopAllForShutdown 面板退出前优雅停止全部运行中实例（并发下发 stop 控制台命令，
// 超时整组终止）。面板进程退出后 systemd 会按 cgroup 对遗留的 java 进程补刀，
// 服务端存档可能来不及落盘；先优雅停止可保证存档完整。
func (m *Module) StopAllForShutdown() {
	m.Shutdown()      // 调用方的 defer Shutdown 太晚：快照前即禁止手动/守护/开机自启。
	m.starting.Wait() // 已通过关闭检查的启动必须先完成注册（或失败清理）。
	m.mu.Lock()
	servers := make([]*McServer, 0, len(m.procs))
	for _, p := range m.procs {
		servers = append(servers, p.srv)
	}
	m.mu.Unlock()
	if len(servers) == 0 {
		return
	}
	slog.Info("面板退出，优雅停止全部 MC 实例", "count", len(servers))
	var wg sync.WaitGroup
	for _, s := range servers {
		wg.Add(1)
		go func(s *McServer) {
			defer wg.Done()
			_ = m.StopServer(s, "面板退出")
		}(s)
	}
	wg.Wait()
}

// CleanupOrphans 面板启动时清理上次运行遗留的实例进程（避免端口占用）。
// RUN-08：不能仅信 PID 存活——崩溃/重启后的 PID 复用可能把无关进程误杀；
// 用进程启动代次（starttime）与 DB 记录比对，一致才整组终止；缺代次（旧版本
// 记录）或不匹配（PID 已被无关进程复用）只清旧记录并告警，不盲杀。
func (m *Module) CleanupOrphans() {
	var rows []McServer
	m.db.Where("pid > 0").Find(&rows)
	for i := range rows {
		s := &rows[i]
		if pidAlive(s.Pid) {
			if s.ProcStartTicks <= 0 {
				slog.Warn("MC 遗留 PID 缺少启动代次（旧版本记录），不自动终止；如端口被占用请人工确认后处理",
					"server", s.Name, "pid", s.Pid)
			} else if procStartTicksOf(s.Pid) == s.ProcStartTicks {
				_ = killOrphanPid(s.Pid)
				slog.Info("清理 MC 实例遗留进程", "server", s.Name, "pid", s.Pid)
			} else {
				slog.Warn("MC 遗留 PID 已被无关进程复用（启动代次不匹配），仅清理记录不终止",
					"server", s.Name, "pid", s.Pid)
			}
		}
		m.db.Model(s).Update("pid", 0)
	}
}

// ---- 输出与守护 ----

// maxConsoleLine 控制台单行字节上限（RUN-09 字节预算）：超长行截断并打标记，
// 防异常/恶意日志的超长无换行输出撑爆内存（此前 ReadString 无上限）。
const maxConsoleLine = 64 << 10

// pumpOutput 读取服务端 stdout：写入环形缓冲、日志文件并广播给控制台订阅者。
func (m *Module) pumpOutput(p *mcProc, r interface{ Read([]byte) (int, error) }) {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, truncated, err := readConsoleLine(br)
		if len(line) > 0 {
			text := strings.TrimRight(line, "\r\n")
			if truncated {
				text += " …[超长行已截断]"
			}
			if text != "" {
				m.pushConsole(p, text)
			}
		}
		if err != nil {
			return
		}
	}
}

// readConsoleLine 逐字节累积读行，单行不超过 maxConsoleLine（RUN-09）：
// 超限后丢弃剩余内容直到换行/EOF，返回截断标记（不先全读整行再截）。
func readConsoleLine(br *bufio.Reader) (string, bool, error) {
	var sb strings.Builder
	truncated := false
	for {
		b, err := br.ReadByte()
		if err != nil {
			return sb.String(), truncated, err
		}
		if b == '\n' {
			return sb.String(), truncated, nil
		}
		if sb.Len() < maxConsoleLine {
			sb.WriteByte(b)
		} else {
			truncated = true
		}
	}
}

// pushConsole 一行控制台输出：环形缓冲 + 落盘 + 广播。
func (m *Module) pushConsole(p *mcProc, line string) {
	p.ringMu.Lock()
	p.ring = append(p.ring, line)
	if len(p.ring) > consoleRingCap {
		p.ring = p.ring[len(p.ring)-consoleRingCap:]
	}
	if p.logFile != nil {
		_, _ = p.logFile.WriteString(time.Now().Format("[15:04:05] ") + line + "\n")
	}
	p.ringMu.Unlock() // logFile 的写入、关闭与置空也受 ringMu 保护。
	p.subMu.Lock()
	for ch := range p.subs {
		select {
		case ch <- line:
		default: // 订阅者消费不过来则丢帧，不影响服务端运行
		}
	}
	p.subMu.Unlock()
}

// watchExit 等待进程退出并按策略处理（手动停止 / 崩溃守护重启）。
func (m *Module) watchExit(p *mcProc) {
	err := p.cmd.Wait()
	_ = p.stdin.Close()
	if p.outputDone != nil {
		<-p.outputDone
	}
	// 输出泵已停止；先落盘退出行，再关闭日志文件。
	m.pushConsole(p, "[面板] 进程已退出")
	p.ringMu.Lock()
	if p.logFile != nil {
		_ = p.logFile.Close()
		p.logFile = nil
	}
	p.ringMu.Unlock()

	s := p.srv
	l := m.lifecycle(s.ID)
	l.Lock()
	defer l.Unlock()
	// done 最后关闭且仍在实例锁内：成功停止返回即表示输出、状态与句柄收尾完成。
	defer close(p.done)
	defer p.cancel()
	m.mu.Lock()
	current := m.procs[s.ID] == p
	closing := m.closing
	m.mu.Unlock()
	if !current {
		return // 旧代次只回收自身资源，不能清 PID、删新句柄或预约守护重启。
	}

	lastExit := "进程退出"
	restart := !p.manual && !closing && s.AutoRestart
	switch {
	case p.manual:
		lastExit = "手动停止"
	case closing:
		lastExit = "面板关闭"
	case restart:
		lastExit = "意外退出，守护重启中"
	}
	if updateErr := m.db.Model(&McServer{}).Where("id = ?", s.ID).
		Updates(map[string]any{"pid": 0, "status": StatusStopped, "last_exit": lastExit}).Error; updateErr != nil {
		slog.Error("MC 实例退出状态保存失败", "server", s.Name, "err", updateErr)
	}
	switch {
	case restart:
		l.restart = p
		reason := "进程意外退出"
		if err != nil {
			reason = "进程退出: " + err.Error()
		}
		notify.Send(m.db, "MC 实例意外退出（守护已接管）",
			fmt.Sprintf("实例 %s(%s %s) %s，%d 秒后自动重启。", s.Name, s.Core, s.MCVersion, reason, int(restartDelay.Seconds())))
		slog.Warn("MC 实例意外退出，守护重启", "server", s.Name, "err", err)
		go m.restartAfter(p)
	case !p.manual && !closing:
		notify.Send(m.db, "MC 实例已停止",
			fmt.Sprintf("实例 %s(%s %s) 进程已退出（未开启守护重启）。", s.Name, s.Core, s.MCVersion))
		slog.Info("MC 实例进程退出", "server", s.Name, "err", err)
	default:
		slog.Info("MC 实例已停止", "server", s.Name)
	}
	m.mu.Lock()
	if m.procs[s.ID] == p {
		delete(m.procs, s.ID)
	}
	m.mu.Unlock()
}

func (m *Module) restartAfter(p *mcProc) {
	timer := time.NewTimer(restartDelay)
	defer timer.Stop()
	select {
	case <-m.closed:
		return
	case <-timer.C:
		m.restartExited(p)
	}
}

// restartExited 在相同实例锁内验证预约代次、启动与失败回写。
func (m *Module) restartExited(p *mcProc) {
	l := m.lifecycle(p.srv.ID)
	l.Lock()
	defer l.Unlock()
	if l.restart != p {
		return
	}
	l.restart = nil
	m.mu.Lock()
	closing := m.closing
	_, running := m.procs[p.srv.ID]
	m.mu.Unlock()
	if closing || running {
		return
	}
	var latest McServer
	if err := m.db.First(&latest, p.srv.ID).Error; err != nil || !latest.AutoRestart {
		return
	}
	if err := m.startServerLocked(latest.ID, "崩溃守护"); err != nil {
		m.recordStartFailureLocked(latest.ID, "守护重启失败", err)
	}
}

// 已运行或正在关机不属于启动失败，不能覆盖一个新代次的数据库状态。
func (m *Module) recordStartFailureLocked(id uint, reason string, err error) {
	m.mu.Lock()
	closing := m.closing
	_, running := m.procs[id]
	m.mu.Unlock()
	if closing || running {
		return
	}
	slog.Error("MC 实例启动失败", "server_id", id, "reason", reason, "err", err)
	m.db.Model(&McServer{}).Where("id = ?", id).
		Updates(map[string]any{"status": StatusError, "last_exit": reason + ": " + err.Error()})
}

// openProcLog 打开面板控制台日志文件（每次启动重写 console.log）。
// 不能与 MC 本体 logs/latest.log 同名双写：vanilla 由 log4j 独立写该文件，
// 两路写入各自持有偏移会交错错乱（实测日志出现重复/截断行）。
func (m *Module) openProcLog(p *mcProc) {
	dir := filepath.Join(p.srv.Dir, "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	f, err := os.Create(filepath.Join(dir, "console.log"))
	if err != nil {
		return
	}
	p.logFile = f
	_, _ = f.WriteString("# 启动于 " + time.Now().Format("2006-01-02 15:04:05") + "\n")
}

// consoleHistory 控制台环形缓冲快照。
func (p *mcProc) consoleHistory() []string {
	p.ringMu.Lock()
	defer p.ringMu.Unlock()
	out := make([]string, len(p.ring))
	copy(out, p.ring)
	return out
}

// subscribe / unsubscribe 控制台实时输出订阅。
func (p *mcProc) subscribe() chan string {
	ch := make(chan string, 256)
	p.subMu.Lock()
	p.subs[ch] = struct{}{}
	p.subMu.Unlock()
	return ch
}

func (p *mcProc) unsubscribe(ch chan string) {
	p.subMu.Lock()
	delete(p.subs, ch)
	p.subMu.Unlock()
}

// SendCommand 向实例控制台发送命令（输入随控制台留痕）。
func (m *Module) SendCommand(s *McServer, line string) error {
	p, ok := m.procOf(s.ID)
	if !ok {
		return fmt.Errorf("实例未在运行")
	}
	if strings.TrimSpace(line) == "" {
		return nil
	}
	if _, err := p.stdin.Write([]byte(line + "\n")); err != nil {
		return fmt.Errorf("命令发送失败: %w", err)
	}
	m.pushConsole(p, "> "+line)
	return nil
}

// ---- Handlers ----

func (m *Module) startH(c *gin.Context) {
	s, err := m.loadServer(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if err := m.StartServer(s, "面板操作"); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	core.OK(c, gin.H{"status": StatusRunning})
}

func (m *Module) stopH(c *gin.Context) {
	s, err := m.loadServer(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if err := m.StopServer(s, "面板操作"); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	core.OK(c, gin.H{"status": StatusStopped})
}

func (m *Module) restartH(c *gin.Context) {
	s, err := m.loadServer(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if _, ok := m.procOf(s.ID); ok {
		if err := m.StopServer(s, "面板操作"); err != nil {
			core.Err(c, 400, err.Error())
			return
		}
		time.Sleep(1 * time.Second)
	}
	if err := m.StartServer(s, "面板操作"); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	core.OK(c, gin.H{"status": StatusRunning})
}

// consoleH 最近控制台输出（HTTP 快照；实时推送走 WS）。
func (m *Module) consoleH(c *gin.Context) {
	s, err := m.loadServer(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if p, ok := m.procOf(s.ID); ok {
		core.OK(c, gin.H{"running": true, "lines": p.consoleHistory()})
		return
	}
	core.OK(c, gin.H{"running": false, "lines": readLastLog(s.Dir, 200)})
}

// readLastLog 进程未运行时回放最近一次的控制台输出（面板 console.log 优先，
// 旧实例无该文件时回退 MC 本体 latest.log）。
func readLastLog(dir string, n int) []string {
	data, err := os.ReadFile(filepath.Join(dir, "logs", "console.log"))
	if err != nil {
		data, err = os.ReadFile(filepath.Join(dir, "logs", "latest.log"))
	}
	if err != nil {
		return []string{}
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}
