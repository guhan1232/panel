// Package mcserver MC 开服模块（对标 MSLX 的「开服」能力，聚焦开服本身）：
// 一键创建 Minecraft Java 版 / 基岩版服务端实例——多镜像源下载服务端核心、
// 自动准备 Java 环境（联动运行时管理）、生成 eula / server.properties，
// 进程托管（崩溃守护、自动重启）+ Web 控制台。
//
// 与面板既有模块联动（MSLX 的备份/定时任务/FRP/文件编辑等周边能力分别由这些模块承接）：
//   - 运行时管理：Java 环境（EnsureJava 复用软件商店的 OpenJDK 安装链路）
//   - 防火墙：创建实例后自动放行端口（ufw / firewalld）
//   - 计划任务：一键创建实例目录定时备份任务
//   - 网站：为动态地图 / 状态页一键创建反向代理站点
//   - 文件管理：前端跳转实例目录；终端：跳转系统 Shell
//   - 通知中心：实例意外退出 / 崩溃守护重启时推送通知
package mcserver

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/modules/cron"
)

// 实例状态。
const (
	StatusStopped    = "stopped"
	StatusRunning    = "running"
	StatusInstalling = "installing"
	StatusError      = "error"
)

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,31}$`)
var portRe = regexp.MustCompile(`^\d{2,5}$`)

// McServer MC 服务端实例。
// 一个实例对应 data/mcservers/<name>/ 下的一套完整服务端目录。
type McServer struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	Name        string `gorm:"size:64;uniqueIndex" json:"name"`
	Kind        string `gorm:"size:16" json:"kind"`          // java | bedrock
	Core        string `gorm:"size:32" json:"core"`          // vanilla|paper|purpur|fabric|forge|bds
	MCVersion   string `gorm:"size:32" json:"mc_version"`    // 1.21.4
	CoreVersion string `gorm:"size:32" json:"core_version"`  // Paper build / Forge build
	Port        int    `json:"port"`
	Dir         string `gorm:"size:256" json:"dir"`          // 实例根目录（绝对路径）
	JarFile     string `gorm:"size:128" json:"jar_file"`     // 服务端 jar 相对名；Forge 为空（启动时探测 run.sh）
	JavaMajor   int    `json:"java_major"`                   // 8/11/17/21
	JavaPath    string `gorm:"size:256" json:"java_path"`    // java 可执行文件（空 = 用系统 PATH）
	MinMem      int    `json:"min_mem"`                      // MB
	MaxMem      int    `json:"max_mem"`                      // MB
	JvmOpts     string `gorm:"type:text" json:"jvm_opts"`    // 额外 JVM 参数
	Seed        string `gorm:"size:64" json:"seed"`          // 世界种子
	OfflineMode bool   `json:"offline_mode"`                 // 离线模式（关闭正版验证）
	AutoStart   bool   `json:"auto_start"`                   // 面板启动时自动拉起
	AutoRestart bool   `json:"auto_restart"`                 // 崩溃自动重启（守护）
	OpenFirewall bool  `json:"open_firewall"`                // 已自动放行防火墙端口
	Notes       string `gorm:"size:256" json:"notes"`
	Status      string `gorm:"size:16" json:"status"`        // stopped|running|installing|error
	Pid         int    `json:"pid"`                          // 运行中进程 PID（面板重启清理孤儿进程用）
	ProcStartTicks int64 `gorm:"default:0" json:"-"`         // RUN-08：进程启动代次（/proc starttime），孤儿清理身份比对
	LastExit    string `gorm:"size:256" json:"last_exit"`    // 上次退出/失败原因
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// installTask 安装进度任务（内存态，供前端轮询；面板重启丢失可接受）。
type installTask struct {
	ID       string    `json:"id"`
	ServerID uint      `json:"server_id"`
	Status   string    `json:"status"` // running|done|error
	Step     string    `json:"step"`
	Progress int       `json:"progress"`
	Logs     []string  `json:"logs"`
	Err      string    `json:"err,omitempty"`
	StartAt  time.Time `json:"start_at"`

	mu sync.Mutex
}

func (t *installTask) logf(format string, a ...any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Logs = append(t.Logs, time.Now().Format("15:04:05")+" "+fmt.Sprintf(format, a...))
	if len(t.Logs) > 200 {
		t.Logs = t.Logs[len(t.Logs)-200:]
	}
}

// taskView 任务对外视图（脱锁快照，供 JSON 序列化）。
type taskView struct {
	ID       string   `json:"id"`
	ServerID uint     `json:"server_id"`
	Status   string   `json:"status"`
	Step     string   `json:"step"`
	Progress int      `json:"progress"`
	Logs     []string `json:"logs"`
	Err      string   `json:"err,omitempty"`
	StartAt  time.Time `json:"start_at"`
}

func (t *installTask) view() taskView {
	t.mu.Lock()
	defer t.mu.Unlock()
	logs := make([]string, len(t.Logs))
	copy(logs, t.Logs)
	return taskView{
		ID: t.ID, ServerID: t.ServerID, Status: t.Status, Step: t.Step,
		Progress: t.Progress, Logs: logs, Err: t.Err, StartAt: t.StartAt,
	}
}

// Module MC 开服模块。
type Module struct {
	db      *gorm.DB
	dataDir string
	cronMod *cron.Module // 联动计划任务（一键定时备份），可为 nil

	mu      sync.Mutex
	procs   map[uint]*mcProc
	tasks   map[string]*installTask
	taskSeq int
	closing bool
	closed  chan struct{}
	starting sync.WaitGroup // Add 与 closing 检查同在 mu 下；关机先禁止 Add，再 Wait
	lifecycles sync.Map // uint → *serverLifecycle；不删除锁，避免同 ID 出现两把锁
}

// New 创建模块。
func New(db *gorm.DB, dataDir string) *Module {
	return &Module{
		db:      db,
		dataDir: dataDir,
		procs:   map[uint]*mcProc{},
		tasks:   map[string]*installTask{},
		closed:  make(chan struct{}),
	}
}

// SetCron 注入计划任务模块（联动一键定时备份）。
func (m *Module) SetCron(c *cron.Module) { m.cronMod = c }

// DataDir 面板数据目录（联动模块创建备份任务等场景使用）。
func (m *Module) DataDir() string { return m.dataDir }

// ServerRoot 实例根目录。
func (m *Module) ServerRoot() string { return filepath.Join(m.dataDir, "mcservers") }

// Start 迁移表并恢复实例状态；AutoStart 实例延迟拉起。
func (m *Module) Start() error {
	if err := m.db.AutoMigrate(&McServer{}); err != nil {
		return err
	}
	// 清理上次运行遗留的实例进程（避免端口占用），随后 running 状态一律重置
	m.CleanupOrphans()
	// 上面板时子进程必然已随上次退出：running 一律重置
	m.db.Model(&McServer{}).Where("status = ?", StatusRunning).
		Updates(map[string]any{"status": StatusStopped, "last_exit": "面板重启"})
	// RUN-07：安装任务是内存态，重启即中断——installing 收敛为 error（对账），
	// 不能停留在 installing 让界面永远显示安装中；用户可重新发起安装。
	m.db.Model(&McServer{}).Where("status = ?", StatusInstalling).
		Updates(map[string]any{"status": StatusError, "last_exit": "面板重启中断安装，请重新安装"})
	// 开机自启实例延迟拉起（等待 systemd/网络就绪）
	var rows []McServer
	if err := m.db.Where("auto_start = ?", true).Find(&rows).Error; err != nil {
		return err
	}
	for i := range rows {
		s := rows[i]
		go func() {
			timer := time.NewTimer(6 * time.Second)
			defer timer.Stop()
			select {
			case <-m.closed:
				return
			case <-timer.C:
			}
			l := m.lifecycle(s.ID)
			l.Lock()
			defer l.Unlock()
			l.restart = nil
			if err := m.startServerLocked(s.ID, "面板自启"); err != nil {
				m.recordStartFailureLocked(s.ID, "自启失败", err)
			}
		}()
	}
	return nil
}

// Register 注册路由。api 挂只读接口，rw 挂写接口（operator 及以上）。
func (m *Module) Register(api, rw gin.IRouter) {
	g := api.Group("/mcservers")
	g.GET("", m.list)
	g.GET("/meta", m.meta)
	g.GET("/versions", m.versions) // ?core=&source=
	g.GET("/javas", m.javas)
	g.GET("/tasks", m.tasksH) // 安装任务列表（前端过滤活跃任务轮询）
	g.GET("/console/:id", m.consoleH) // 控制台快照（实时推送走 WS）

	w := rw.Group("/mcservers")
	w.POST("", m.create)
	// 实例操作统一挂在 /i/:id 段，避免与静态段（meta/versions/javas/tasks）混排
	iw := rw.Group("/mcservers/i")
	iw.PUT("/:id", m.update)
	iw.DELETE("/:id", m.remove)
	iw.POST("/:id/start", m.startH)
	iw.POST("/:id/stop", m.stopH)
	iw.POST("/:id/restart", m.restartH)
	iw.POST("/:id/firewall", m.firewallH)
	iw.POST("/:id/backup-task", m.backupTaskH)
	iw.POST("/:id/proxy-site", m.proxySiteH)
}

// ---- 查询 ----

func (m *Module) loadServer(idStr string) (*McServer, error) {
	id, err := strconv.ParseUint(idStr, 10, 64)
	if err != nil || id == 0 {
		return nil, fmt.Errorf("实例 ID 非法")
	}
	var s McServer
	if err := m.db.First(&s, id).Error; err != nil {
		return nil, fmt.Errorf("实例不存在")
	}
	return &s, nil
}

func (m *Module) list(c *gin.Context) {
	var rows []McServer
	m.db.Order("id").Find(&rows)
	m.mu.Lock()
	defer m.mu.Unlock()
	items := make([]gin.H, 0, len(rows))
	for i := range rows {
		s := &rows[i]
		item := gin.H{"server": s, "running": false, "uptime": 0, "task": nil}
		if p, ok := m.procs[s.ID]; ok {
			item["running"] = true
			item["uptime"] = int(time.Since(p.startedAt).Seconds())
			item["pid"] = p.cmd.Process.Pid
		}
		// 活跃安装任务随列表下发（前端免二次轮询）
		for _, t := range m.tasks {
			if t.ServerID == s.ID && t.Status == "running" {
				v := t.view()
				item["task"] = &v
			}
		}
		items = append(items, item)
	}
	core.OK(c, items)
}

func (m *Module) tasksH(c *gin.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]taskView, 0, len(m.tasks))
	for _, t := range m.tasks {
		out = append(out, t.view())
	}
	core.OK(c, out)
}

// ---- 创建与安装 ----

type createReq struct {
	Name         string `json:"name"`
	Core         string `json:"core"`
	MCVersion    string `json:"mc_version"`
	CoreVersion  string `json:"core_version"`
	Port         int    `json:"port"`
	Source       string `json:"source"` // official | bmclapi
	JavaMajor    int    `json:"java_major"`
	MinMem       int    `json:"min_mem"`
	MaxMem       int    `json:"max_mem"`
	JvmOpts      string `json:"jvm_opts"`
	Seed         string `json:"seed"`
	OfflineMode  bool   `json:"offline_mode"`
	Eula         bool   `json:"eula"`
	AutoRestart  bool   `json:"auto_restart"`
	AutoStart    bool   `json:"auto_start"`
	OpenFirewall bool   `json:"open_firewall"`
	Notes        string `json:"notes"`
}

func (m *Module) create(c *gin.Context) {
	var req createReq
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	def, ok := coreDefByKey(req.Core)
	if !ok {
		core.Err(c, 400, "未知服务端核心: "+req.Core)
		return
	}
	if !req.Eula {
		core.Err(c, 400, "需同意 Minecraft 最终用户许可协议（EULA）才能创建服务器")
		return
	}
	if !nameRe.MatchString(req.Name) {
		core.Err(c, 400, "实例名需为 2-32 位小写字母/数字/短横线，且以字母或数字开头")
		return
	}
	if req.MCVersion == "" {
		core.Err(c, 400, "请选择游戏版本")
		return
	}
	if req.Port == 0 {
		req.Port = def.DefaultPort
	}
	if req.Port < 1024 || req.Port > 65535 {
		core.Err(c, 400, "端口需在 1024-65535 之间")
		return
	}
	if req.MinMem <= 0 {
		req.MinMem = 512
	}
	if req.MaxMem <= 0 {
		req.MaxMem = 2048
	}
	if req.MaxMem < req.MinMem {
		req.MaxMem = req.MinMem
	}
	if req.Source == "" {
		req.Source = "bmclapi"
	}
	var count int64
	m.db.Model(&McServer{}).Where("name = ?", req.Name).Count(&count)
	if count > 0 {
		core.Err(c, 400, "同名实例已存在")
		return
	}
	dir := filepath.Join(m.ServerRoot(), req.Name)
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		entries, _ := os.ReadDir(dir)
		if len(entries) > 0 {
			core.Err(c, 400, "目录 "+dir+" 已存在且非空，请更换实例名")
			return
		}
	}
	// Java 大版本：0 = 按核心与 MC 版本自动推荐
	if req.JavaMajor == 0 && def.Kind == "java" {
		req.JavaMajor = RecommendJava(req.Core, req.MCVersion)
	}

	s := McServer{
		Name: req.Name, Kind: def.Kind, Core: req.Core,
		MCVersion: req.MCVersion, CoreVersion: req.CoreVersion,
		Port: req.Port, Dir: dir,
		JavaMajor: req.JavaMajor, MinMem: req.MinMem, MaxMem: req.MaxMem,
		JvmOpts: req.JvmOpts, Seed: req.Seed, OfflineMode: req.OfflineMode,
		AutoRestart: req.AutoRestart, AutoStart: req.AutoStart, Notes: req.Notes,
		Status: StatusInstalling,
	}
	if err := m.db.Create(&s).Error; err != nil {
		core.Err(c, 500, "创建实例记录失败: "+err.Error())
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		m.db.Delete(&s)
		core.Err(c, 500, "创建实例目录失败: "+err.Error())
		return
	}

	m.mu.Lock()
	m.taskSeq++
	t := &installTask{ID: fmt.Sprintf("t%d", m.taskSeq), ServerID: s.ID, Status: "running", Step: "准备安装", StartAt: time.Now(), Logs: []string{}}
	m.tasks[t.ID] = t
	m.mu.Unlock()

	go m.runInstall(t, &s, &req)
	slog.Info("MC 实例开始安装", "server", s.Name, "core", s.Core, "mc", s.MCVersion, "port", s.Port)
	core.OK(c, gin.H{"server": s, "task": t.ID})
}

// runInstall 后台安装：Java（联动运行时管理）→ 核心下载 → 配置 → 防火墙。
func (m *Module) runInstall(t *installTask, s *McServer, req *createReq) {
	fail := func(err error) {
		t.mu.Lock()
		t.Status = "error"
		t.Err = err.Error()
		t.mu.Unlock()
		m.db.Model(&McServer{}).Where("id = ?", s.ID).
			Updates(map[string]any{"status": StatusError, "last_exit": "安装失败: " + err.Error()})
		slog.Warn("MC 实例安装失败", "server", s.Name, "err", err)
	}
	if err := m.installCore(t, s, req); err != nil {
		fail(err)
		return
	}
	// 联动防火墙：自动放行端口
	if req.OpenFirewall {
		t.mu.Lock()
		t.Step = "放行防火墙端口"
		t.Progress = 92
		t.mu.Unlock()
		t.logf("放行端口 %d/tcp ...", s.Port)
		tool := openFirewallPorts([]string{strconv.Itoa(s.Port)})
		if tool != "" {
			t.logf("已通过 %s 放行（云服务器还需在控制台安全组放行）", tool)
			m.db.Model(&McServer{}).Where("id = ?", s.ID).Update("open_firewall", true)
		} else {
			t.logf("本机未启用防火墙，跳过放行")
		}
	}
	t.mu.Lock()
	t.Status = "done"
	t.Step = "安装完成"
	t.Progress = 100
	t.mu.Unlock()
	m.db.Model(&McServer{}).Where("id = ?", s.ID).Update("status", StatusStopped)
	slog.Info("MC 实例安装完成", "server", s.Name, "dir", s.Dir)
}

// ---- 更新 / 删除 ----

type updateReq struct {
	Port        *int    `json:"port"`
	MinMem      *int    `json:"min_mem"`
	MaxMem      *int    `json:"max_mem"`
	JvmOpts     *string `json:"jvm_opts"`
	Seed        *string `json:"seed"`
	OfflineMode *bool   `json:"offline_mode"`
	AutoRestart *bool   `json:"auto_restart"`
	AutoStart   *bool   `json:"auto_start"`
	JavaPath    *string `json:"java_path"`
	JavaMajor   *int    `json:"java_major"`
	Notes       *string `json:"notes"`
}

func (m *Module) update(c *gin.Context) {
	s, err := m.loadServer(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	// RUN-07：安装进行中拒绝修改——安装流程按创建参数写配置/目录，并发修改
	// 会让安装产物与用户所见参数不一致。
	m.mu.Lock()
	for _, t := range m.tasks {
		if t.ServerID == s.ID && t.Status == "running" {
			m.mu.Unlock()
			core.Err(c, 409, "实例正在安装中，请等待安装完成后修改")
			return
		}
	}
	m.mu.Unlock()
	var req updateReq
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	l := m.lifecycle(s.ID)
	l.Lock()
	defer l.Unlock()
	s, err = m.loadServer(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if _, ok := m.procOf(s.ID); ok {
		core.Err(c, 400, "实例运行中，请先停止再修改配置")
		return
	}
	if req.Port != nil {
		if *req.Port < 1024 || *req.Port > 65535 {
			core.Err(c, 400, "端口需在 1024-65535 之间")
			return
		}
		s.Port = *req.Port
	}
	if req.MinMem != nil && *req.MinMem > 0 {
		s.MinMem = *req.MinMem
	}
	if req.MaxMem != nil && *req.MaxMem > s.MinMem {
		s.MaxMem = *req.MaxMem
	}
	if req.JvmOpts != nil {
		s.JvmOpts = *req.JvmOpts
	}
	if req.Seed != nil {
		s.Seed = *req.Seed
	}
	if req.OfflineMode != nil {
		s.OfflineMode = *req.OfflineMode
	}
	if req.AutoRestart != nil {
		s.AutoRestart = *req.AutoRestart
	}
	if req.AutoStart != nil {
		s.AutoStart = *req.AutoStart
	}
	if req.JavaPath != nil {
		s.JavaPath = *req.JavaPath
	}
	if req.JavaMajor != nil && *req.JavaMajor > 0 {
		s.JavaMajor = *req.JavaMajor
	}
	if req.Notes != nil {
		s.Notes = *req.Notes
	}
	if s.MinMem > s.MaxMem {
		s.MaxMem = s.MinMem
	}
	if err := m.db.Save(s).Error; err != nil {
		core.Err(c, 500, "保存失败: "+err.Error())
		return
	}
	// 联动：端口 / 正版验证 / 种子等配置同步写入 server.properties（重启后生效）
	if s.Kind == "java" {
		upsertJavaProps(s)
	} else {
		upsertBedrockProps(s)
	}
	core.OK(c, s)
}

func (m *Module) remove(c *gin.Context) {
	s, err := m.loadServer(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	l := m.lifecycle(s.ID)
	l.Lock()
	defer l.Unlock()
	if _, ok := m.procOf(s.ID); ok {
		core.Err(c, 400, "实例运行中，请先停止")
		return
	}
	// RUN-07：安装进行中拒绝删除——安装 goroutine 仍在写目录/放端口，先删记录
	// 会留下孤儿写入且任务引用已删实例；等待安装结束（完成/失败）后再删。
	m.mu.Lock()
	for _, t := range m.tasks {
		if t.ServerID == s.ID && t.Status == "running" {
			m.mu.Unlock()
			core.Err(c, 409, "实例正在安装中，请等待安装完成后删除")
			return
		}
	}
	m.mu.Unlock()
	purge := c.Query("purge") == "1"
	if err := m.db.Delete(s).Error; err != nil {
		core.Err(c, 500, "删除失败: "+err.Error())
		return
	}
	l.restart = nil
	if purge && s.Dir != "" && len(s.Dir) > len(m.ServerRoot()) {
		if err := os.RemoveAll(s.Dir); err != nil {
			core.OK(c, gin.H{"purged": false, "msg": "实例已删除，但目录清理失败: " + err.Error()})
			return
		}
	}
	core.OK(c, gin.H{"purged": purge})
}
