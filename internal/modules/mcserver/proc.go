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
	srv       *McServer
	cmd       *exec.Cmd
	stdin     ioWriteCloser
	cancel    context.CancelFunc
	startedAt time.Time
	manual    bool // 手动停止（守护重启的判定依据）
	done      chan struct{}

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

// ---- 启停 ----

// StartServer 启动实例（byFrom 记录触发来源，便于日志）。
func (m *Module) StartServer(s *McServer, byFrom string) error {
	if _, ok := m.procOf(s.ID); ok {
		return fmt.Errorf("实例已在运行")
	}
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
		cancel()
		return fmt.Errorf("stdout 管道创建失败: %w", err)
	}
	cmd.Stderr = cmd.Stdout // 控制台输出统一并入 stdout 流

	if err := cmd.Start(); err != nil {
		cancel()
		return fmt.Errorf("启动失败: %w", err)
	}

	p := &mcProc{
		srv:       s,
		cmd:       cmd,
		stdin:     stdin,
		cancel:    cancel,
		startedAt: time.Now(),
		done:      make(chan struct{}),
		subs:      map[chan string]struct{}{},
		ring:      []string{},
	}
	m.openProcLog(p)
	m.mu.Lock()
	m.procs[s.ID] = p
	m.mu.Unlock()

	m.db.Model(s).Updates(map[string]any{"status": StatusRunning, "pid": cmd.Process.Pid, "last_exit": ""})
	slog.Info("MC 实例已启动", "server", s.Name, "core", s.Core, "mc", s.MCVersion, "pid", cmd.Process.Pid, "by", byFrom)

	go m.pumpOutput(p, stdout) // 输出流 → 环形缓冲 + 日志 + WS 广播
	go m.watchExit(p)          // 退出守护：手动停止 / 崩溃自动重启 + 通知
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
	p, ok := m.procOf(s.ID)
	if !ok {
		return fmt.Errorf("实例未在运行")
	}
	slog.Info("MC 实例停止中", "server", s.Name, "by", byFrom)
	p.manual = true
	_, _ = p.stdin.Write([]byte("stop\n"))
	select {
	case <-p.done:
		return nil
	case <-time.After(gracefulStopWait):
		slog.Warn("MC 实例优雅停止超时，整组终止", "server", s.Name)
		_ = killProcGroup(p.cmd)
		select {
		case <-p.done:
		case <-time.After(5 * time.Second):
		}
	}
	return nil
}

// Shutdown 面板退出时调用：标记关闭，守护不再自动重启。
func (m *Module) Shutdown() {
	m.mu.Lock()
	m.closing = true
	m.mu.Unlock()
}

// StopAllForShutdown 面板退出前优雅停止全部运行中实例（并发下发 stop 控制台命令，
// 超时整组终止）。面板进程退出后 systemd 会按 cgroup 对遗留的 java 进程补刀，
// 服务端存档可能来不及落盘；先优雅停止可保证存档完整。
func (m *Module) StopAllForShutdown() {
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
func (m *Module) CleanupOrphans() {
	var rows []McServer
	m.db.Where("pid > 0").Find(&rows)
	for i := range rows {
		s := &rows[i]
		if pidAlive(s.Pid) {
			_ = killOrphanPid(s.Pid)
			slog.Info("清理 MC 实例遗留进程", "server", s.Name, "pid", s.Pid)
		}
		m.db.Model(s).Update("pid", 0)
	}
}

// ---- 输出与守护 ----

// pumpOutput 读取服务端 stdout：写入环形缓冲、日志文件并广播给控制台订阅者。
func (m *Module) pumpOutput(p *mcProc, r interface{ Read([]byte) (int, error) }) {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			if text := strings.TrimRight(line, "\r\n"); text != "" {
				m.pushConsole(p, text)
			}
		}
		if err != nil {
			return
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
	p.ringMu.Unlock()
	if p.logFile != nil {
		_, _ = p.logFile.WriteString(time.Now().Format("[15:04:05] ") + line + "\n")
	}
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
	// 先广播退出行（logFile 仍打开，退出行可落盘控制台文件），再关闭日志文件
	m.pushConsole(p, "[面板] 进程已退出")
	if p.logFile != nil {
		_ = p.logFile.Close()
		p.logFile = nil
	}
	m.mu.Lock()
	delete(m.procs, p.srv.ID)
	closing := m.closing
	m.mu.Unlock()

	s := p.srv
	m.db.Model(s).Update("pid", 0)
	switch {
	case p.manual:
		m.db.Model(s).Updates(map[string]any{"status": StatusStopped, "last_exit": "手动停止"})
		slog.Info("MC 实例已停止", "server", s.Name)
	case closing:
		m.db.Model(s).Update("status", StatusStopped)
	case s.AutoRestart:
		m.db.Model(s).Updates(map[string]any{"status": StatusStopped, "last_exit": "意外退出，守护重启中"})
		reason := "进程意外退出"
		if err != nil {
			reason = "进程退出: " + err.Error()
		}
		notify.Send(m.db, "MC 实例意外退出（守护已接管）",
			fmt.Sprintf("实例 %s(%s %s) %s，%d 秒后自动重启。", s.Name, s.Core, s.MCVersion, reason, int(restartDelay.Seconds())))
		slog.Warn("MC 实例意外退出，守护重启", "server", s.Name, "err", err)
		go func() {
			time.Sleep(restartDelay)
			m.mu.Lock()
			closing = m.closing
			m.mu.Unlock()
			if closing {
				return
			}
			// 重新加载最新配置再拉起
			var latest McServer
			if err := m.db.First(&latest, s.ID).Error; err != nil {
				return
			}
			if err := m.StartServer(&latest, "崩溃守护"); err != nil {
				slog.Error("MC 实例守护重启失败", "server", s.Name, "err", err)
				m.db.Model(&McServer{}).Where("id = ?", s.ID).
					Updates(map[string]any{"status": StatusError, "last_exit": "守护重启失败: " + err.Error()})
			}
		}()
	default:
		m.db.Model(s).Updates(map[string]any{"status": StatusStopped, "last_exit": "进程退出"})
		notify.Send(m.db, "MC 实例已停止",
			fmt.Sprintf("实例 %s(%s %s) 进程已退出（未开启守护重启）。", s.Name, s.Core, s.MCVersion))
		slog.Info("MC 实例进程退出", "server", s.Name, "err", err)
	}
	// done 最后关闭：StopServer（手动停止/面板退出）返回时全部收尾已落定，
	// 否则面板先退出会丢失 status/last_exit 收尾（曾表现为 last_exit 误记"面板重启"）
	close(p.done)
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
	m.pushConsole(p, "> " + line)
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
