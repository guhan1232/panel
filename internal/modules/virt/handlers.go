// handlers.go —— HTTP 处理与路由（docs/Virtualization-Plan.md §6.4）。
// 权限：查看 protected；创建与电源操作 operator；安装/卸载/删除实例/改门槛 admin；
// 控制台 WS 挂终端执行权限（在 main.go 注册处显式限角色）。
package virt

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// Register 注册路由。
func (m *Module) Register(protected, protectedRW, protectedAdmin *gin.RouterGroup) {
	g := protected.Group("/virt")
	g.GET("/check", m.checkH)
	g.GET("/instances", m.listInstancesH)
	g.GET("/instances/:id/metrics", m.metricsH)
	g.GET("/instances/:id/forwards", m.listForwardsH)
	g.GET("/images", m.listImagesH)
	g.GET("/tasks", m.listTasksH)
	g.GET("/config", m.getConfigH)

	w := protectedRW.Group("/virt")
	w.POST("/sync", m.syncH)
	w.POST("/instances", m.createH)
	w.POST("/instances/:id/start", m.powerAction("start"))
	w.POST("/instances/:id/stop", m.powerAction("stop"))
	w.POST("/instances/:id/restart", m.powerAction("restart"))
	w.POST("/instances/:id/force-stop", m.powerAction("force-stop"))
	w.POST("/instances/:id/resize", m.resizeH)
	w.POST("/instances/:id/eject-iso", m.ejectISOH)
	w.POST("/instances/:id/forwards", m.addForwardH)
	w.DELETE("/instances/:id/forwards/:port", m.delForwardH)
	w.POST("/images", m.addImageH)
	w.POST("/images/url", m.pullImageH)
	w.POST("/tasks/:id/cancel", m.cancelTaskH)

	a := protectedAdmin.Group("/virt")
	a.POST("/engines/:kind/install", m.installH)
	a.POST("/engines/:kind/uninstall", m.uninstallH)
	a.DELETE("/instances/:id", m.deleteH)
	a.DELETE("/images/:id", m.deleteImageH)
	a.PUT("/config", m.putConfigH)
}

// kindValid 入口类型校验。
func kindValid(kind string) bool {
	return kind == engineLXC || kind == engineKVM || kind == engineIncus
}

// checkH GET /virt/check：环境检测报告（每次打开页面时重算并短缓存）。
func (m *Module) checkH(c *gin.Context) {
	host := m.cachedHost()
	max := MaxInstance(host)
	thr := thresholdsOfCfg(m.cfg)
	maxTier := 0
	installedCount := 0
	reports := make([]EngineReport, 0, len(engineKinds))
	for _, kind := range engineKinds {
		e := m.engineOf(kind)
		r, err := e.Check()
		if err != nil {
			core.Err(c, 500, "检测失败: "+err.Error())
			return
		}
		if r.Installed {
			installedCount++
		}
		// 同装分档（§6.3）：各入口口径一致，取一次即可；Incus 安装入口按 LXC 门槛
		if n := TierCount(host, thr[kind], m.cfg); n > maxTier {
			maxTier = n
		}
		reports = append(reports, r)
	}
	installed := m.GetInstalledKinds()
	resp := gin.H{
		"host":              host,
		"max_instance":      max,
		"max_tier":          maxTier,
		"installed_count":   installedCount,
		"installed":         installed,
		"allocable_mem_gb":  AllocableMem(host.MemTotalGB, installed, m.cfg),
		"reserve_gb":        BaseReserve(host.MemTotalGB, m.cfg.BaseReserveGB) + TotalOverhead(installed, m.cfg),
		"engines":           reports,
		"config":            m.cfg,
		"running_vm_mem_gb": m.runningVMMem(),
	}
	core.OK(c, resp)
}

// installH POST /virt/engines/:kind/install：安装入口（仅 admin）。
// 三重检查：门槛（§6.3 落地 1）、同装分档、从第二个入口起的预留检查（§6.10）。
func (m *Module) installH(c *gin.Context) {
	kind := c.Param("kind")
	if !kindValid(kind) {
		core.Err(c, 400, "未知入口类型")
		return
	}
	if kind == engineIncus && !incusDistroAllowed(m.cachedHost().OsID, m.cachedHost().OsMajor) {
		core.Err(c, 400, "当前发行版不在 Incus 支持范围（Debian 13 起、Ubuntu 24.04 起）")
		return
	}
	installed := m.GetInstalledKinds()
	for _, k := range installed {
		if k == kind {
			core.Err(c, 400, "该入口已安装")
			return
		}
	}
	host := m.cachedHost()
	thr := thresholdsOfCfg(m.cfg)[kind]
	if !gatePassed(engineGate(host, thr)) {
		core.Err(c, 400, "宿主机未达到该入口门槛，详见检测结果")
		return
	}
	// 降配后门槛复查（§9 R10 不禁止已装入口，但新装必须达标——已由上一条覆盖）
	// 同装分档：已装数量不能达到上限
	if len(installed) >= TierCount(host, thr, m.cfg) {
		core.Err(c, 400, fmt.Sprintf(
			"已达同装上限：当前配置最多安装 %d 个入口（同装分档），且多入口会各自占用网络与内存，建议只装一个",
			TierCount(host, thr, m.cfg)))
		return
	}
	// 从第二个入口起：装上之后预留之外至少还要剩 2G 可分配（§6.10）
	if ok, short := InstallOverheadCheck(host.MemTotalGB, installed, kind, m.cfg); !ok {
		core.Err(c, 400, fmt.Sprintf("安装后预留内存不足：还差 %.1fG（预留之外需至少 %.0fG 可分配）", short, MinAllocAfterInstall))
		return
	}
	// 已在安装中？
	var row VirtEngine
	if err := m.db.Where("kind = ?", kind).First(&row).Error; err == nil && row.State == EngineInstalling {
		core.Err(c, 400, "该入口正在安装中")
		return
	}
	_ = m.markEngineState(kind, EngineInstalling, "")
	// 注意：安装是长任务，不能绑定请求 context（请求返回后即取消），用独立 context
	ctx, cancel := context.WithCancel(context.Background())
	t := m.tasks.Start("install", kind, cancel)
	go func() {
		defer cancel() // RUN-11：任务结束后释放 ctx，取消注册由 Task 持有
		if err := m.engineOf(kind).Install(ctx, t); err != nil {
			t.finish(err)
			_ = m.markEngineState(kind, EngineFailed, "")
			return
		}
		t.finish(nil)
	}()
	core.OK(c, gin.H{"task": t.Snapshot()})
}

// uninstallH POST /virt/engines/:kind/uninstall：卸载入口（仅 admin）。
// 不变量：入口里还有实例时不允许卸载。
func (m *Module) uninstallH(c *gin.Context) {
	kind := c.Param("kind")
	if !kindValid(kind) {
		core.Err(c, 400, "未知入口类型")
		return
	}
	if !m.engineInstalled(kind) {
		core.Err(c, 400, "该入口未安装")
		return
	}
	// 引擎实时检查 + DB 兜底
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if list, err := m.engineOf(kind).List(ctx); err == nil && len(list) > 0 {
		core.Err(c, 400, fmt.Sprintf("该入口下还有 %d 个实例，卸载前请先全部删除", len(list)))
		return
	}
	var cnt int64
	m.db.Model(&VirtInstance{}).Where("engine = ?", kind).Count(&cnt)
	if cnt > 0 {
		core.Err(c, 400, fmt.Sprintf("该入口下还有 %d 个实例记录，请先刷新实例列表并全部删除", cnt))
		return
	}
	// RUN-11：卸载任务注册真实取消——取消时终止卸载脚本进程（副作用
	// 确认停止），不再伪造"已停止"；此前空函数让取消只改状态、脚本继续跑。
	uctx, ucancel := context.WithCancel(context.Background())
	t := m.tasks.Start("uninstall", kind, ucancel)
	go func() {
		defer ucancel()
		if err := m.engineOf(kind).Uninstall(uctx, t); err != nil {
			t.finish(err)
			_ = m.markEngineState(kind, EngineFailed, "")
			return
		}
		t.finish(nil)
	}()
	core.OK(c, gin.H{"task": t.Snapshot()})
}

// syncH POST /virt/sync：手动同步实例状态。
func (m *Module) syncH(c *gin.Context) {
	n, err := m.SyncAll()
	if err != nil {
		core.Err(c, 500, "同步失败: "+err.Error())
		return
	}
	core.OK(c, gin.H{"count": n})
}

// listInstancesH GET /virt/instances：实例列表（三个入口合并；可按入口筛选）。
func (m *Module) listInstancesH(c *gin.Context) {
	var rows []VirtInstance
	q := m.db.Order("engine, id")
	if e := c.Query("engine"); e != "" {
		q = q.Where("engine = ?", e)
	}
	if err := q.Find(&rows).Error; err != nil {
		core.Err(c, 500, "查询失败")
		return
	}
	items := make([]gin.H, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		items = append(items, gin.H{
			"id": r.ID, "engine": r.Engine, "engine_name": engineName(r.Engine),
			"type": r.Type, "name": r.Name, "uuid": r.UUID,
			"vcpu": r.VCPU, "memory_mb": r.MemoryMB, "disk_gb": r.DiskGB,
			"status": r.Status, "ips": r.ipsList(), "os": r.OS,
			"updated_at": r.UpdatedAt,
		})
	}
	core.OK(c, items)
}

// loadInstance 按 ID 加载实例。
func (m *Module) loadInstance(idStr string) (*VirtInstance, error) {
	id, err := strconv.ParseUint(idStr, 10, 64)
	if err != nil || id == 0 {
		return nil, fmt.Errorf("实例 ID 非法")
	}
	var row VirtInstance
	if err := m.db.First(&row, id).Error; err != nil {
		return nil, fmt.Errorf("实例不存在")
	}
	return &row, nil
}

// powerAction 电源操作处理器（start / stop / restart / force-stop）。
func (m *Module) powerAction(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		row, err := m.loadInstance(c.Param("id"))
		if err != nil {
			core.Err(c, 400, err.Error())
			return
		}
		if !m.engineInstalled(row.Engine) {
			core.Err(c, 400, "该实例所属入口未安装")
			return
		}
		// 启动虚拟机时：运行中虚拟机内存之和不超过可分配（§6.10）。
		// RUN-12：「总量检查→启动→状态写入」在同一互斥内完成——先读总量后启动无预占，
		// 双请求可同时通过检查造成内存超卖。
		warn := ""
		if action == "start" && row.Type == TypeVM {
			vmStartMu.Lock()
			host := m.cachedHost()
			alloc := AllocableMem(host.MemTotalGB, m.GetInstalledKinds(), m.cfg)
			if ok, short := VMStartCheck(m.runningVMMem(), float64(row.MemoryMB)/1024, alloc); !ok {
				vmStartMu.Unlock()
				core.Err(c, 400, fmt.Sprintf("内存预留不足：运行中虚拟机内存已超可分配上限，还差 %.1fG（总内存 %.0fG − 预留 %.1fG）",
					short, host.MemTotalGB, alloc))
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			if err := m.engineOf(row.Engine).Power(ctx, row.Name, action); err != nil {
				vmStartMu.Unlock()
				cancel()
				core.Err(c, 500, "操作失败: "+err.Error())
				return
			}
			m.db.Model(row).Update("status", InstRunning)
			vmStartMu.Unlock()
			cancel()
			go func() { _, _ = m.SyncInstances(row.Engine) }() // 异步刷新（IP 等信息）
			core.OK(c, gin.H{"status": InstRunning})
			return
		}
		// 容器的内存只是上限、不预占：超额只提示不拦截（§6.10）
		if action == "start" && row.Type == TypeContainer {
			host := m.cachedHost()
			alloc := AllocableMem(host.MemTotalGB, m.GetInstalledKinds(), m.cfg)
			if m.runningVMMem()+float64(row.MemoryMB)/1024 > alloc {
				warn = fmt.Sprintf("提示：全部实例内存上限之和（%.1fG）已超过可分配内存（%.1fG），容器内存为上限、不预占，请自行关注实际占用",
					m.runningVMMem()+float64(row.MemoryMB)/1024, alloc)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		if err := m.engineOf(row.Engine).Power(ctx, row.Name, action); err != nil {
			core.Err(c, 500, "操作失败: "+err.Error())
			return
		}
		status := map[string]string{"start": InstRunning, "stop": InstStopped, "restart": InstRunning, "force-stop": InstStopped}[action]
		m.db.Model(row).Update("status", status)
		go func() { _, _ = m.SyncInstances(row.Engine) }() // 异步刷新（IP 等信息）
		out := gin.H{"status": status}
		if warn != "" {
			out["warn"] = warn
		}
		core.OK(c, out)
	}
}

// vmStartMu RUN-12：VM 启动准入互斥——「总量检查→启动→状态写入」原子化，
// 防止双请求同时通过内存检查造成超卖。
var vmStartMu sync.Mutex

// createReq 创建实例请求（§6.6 创建流程）。
type createReq struct {
	Engine   string `json:"engine"` // lxc | kvm | incus
	Type     string `json:"type"`   // container | vm
	Name     string `json:"name"`
	VCPU     int    `json:"vcpu"`
	MemoryMB int    `json:"memory_mb"`
	DiskGB   int    `json:"disk_gb"`
	Dist     string `json:"dist"`
	Release  string `json:"release"`
	Image    string `json:"image"` // cloud 镜像名或 ISO 名（KVM）；镜像别名（Incus）
	Mode     string `json:"mode"`  // cloud | iso（KVM）
	// GuestOS 访客系统：空 = Linux；Windows 为 win10/win11/win2k19/win2k22/win2k25（仅 KVM+ISO）
	GuestOS  string `json:"guest_os"`
	User     string `json:"user"`
	Password string `json:"password"`
	// SSHPubKeys 多行 SSH 公钥（可选，一行一个）：KVM 云镜像/Incus 经 cloud-init 注入
	SSHPubKeys string `json:"ssh_pub_keys"`
	Bridge     string `json:"bridge"`
	Macvtap    string `json:"macvtap"`
}

// createH POST /virt/instances：创建实例（服务端校验单台上限，§6.4）。
func (m *Module) createH(c *gin.Context) {
	var req createReq
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if !kindValid(req.Engine) {
		core.Err(c, 400, "未知入口类型")
		return
	}
	if !m.engineInstalled(req.Engine) {
		core.Err(c, 400, "该入口未安装")
		return
	}
	// 降配后的门槛复查（§9 R10）：不自动卸载，但禁止新建
	if !gatePassed(engineGate(m.cachedHost(), thresholdsOfCfg(m.cfg)[req.Engine])) {
		core.Err(c, 400, "宿主机当前配置未达到该入口门槛（可能已降配），不允许新建实例")
		return
	}
	if !nameValid(req.Name) {
		core.Err(c, 400, "实例名需为 2-64 位小写字母/数字，可含 -_.，以字母或数字开头")
		return
	}
	var cnt int64
	m.db.Model(&VirtInstance{}).Where("engine = ? AND name = ?", req.Engine, req.Name).Count(&cnt)
	if cnt > 0 {
		core.Err(c, 400, "同名实例已存在")
		return
	}
	if req.VCPU <= 0 || req.MemoryMB <= 0 {
		core.Err(c, 400, "请填写 CPU 核数与内存（MB）")
		return
	}
	// 单台上限（§3.1 规则 4：本机配置的一半，不可调整；§8.3 不变量）
	max := MaxInstance(m.cachedHost())
	if over := SpecCheck(Spec{VCPU: req.VCPU, MemoryMB: req.MemoryMB, DiskGB: req.DiskGB}, max); over != "" {
		core.Err(c, 400, over)
		return
	}
	// Incus 虚拟机：按 KVM 门槛逐项检查并要求 /dev/kvm（§12 第 3 条）
	if req.Engine == engineIncus && req.Type == TypeVM {
		host := m.cachedHost()
		if !gatePassed(engineGate(host, thresholdsOfCfg(m.cfg)[engineKVM])) || !host.KvmDev {
			core.Err(c, 400, "创建 Incus 虚拟机需要达到 KVM 门槛（CPU/内存/磁盘剩余空间）且 /dev/kvm 可用")
			return
		}
	}
	// Windows 安装单独路径：仅 KVM + ISO；版本白名单；无 cloud-init 注入（安装器里手动配置）
	if req.GuestOS != "" {
		if req.Engine != engineKVM {
			core.Err(c, 400, "guest_os 仅 KVM 入口支持")
			return
		}
		if _, err := winVariantOf(req.GuestOS); err != nil {
			core.Err(c, 400, err.Error())
			return
		}
		if req.Mode != "iso" {
			core.Err(c, 400, "Windows 仅支持 ISO 安装")
			return
		}
		if req.User != "" || req.Password != "" || strings.TrimSpace(req.SSHPubKeys) != "" {
			core.Err(c, 400, "Windows 安装不支持 cloud-init 注入（账号 / 密码 / SSH 公钥请在安装器中配置）")
			return
		}
	}
	// SSH 公钥逐行白名单校验（会原样写进 cloud-config YAML，非法内容拒绝创建）
	if strings.TrimSpace(req.SSHPubKeys) != "" {
		if _, err := normalizeSSHKeys(req.SSHPubKeys); err != nil {
			core.Err(c, 400, err.Error())
			return
		}
	}
	spec := Spec{
		Name: req.Name, Type: req.Type, VCPU: req.VCPU, MemoryMB: req.MemoryMB, DiskGB: req.DiskGB,
		Dist: req.Dist, Release: req.Release, Image: req.Image, Mode: req.Mode, GuestOS: req.GuestOS,
		User: req.User, Password: req.Password, SSHPubKeys: req.SSHPubKeys,
		Bridge: req.Bridge, Macvtap: req.Macvtap,
	}
	if spec.Type == "" {
		spec.Type = TypeContainer
	}
	// 创建是长任务（模板/镜像下载），不绑定请求 context
	ctx, cancel := context.WithCancel(context.Background())
	t := m.tasks.Start("create", req.Engine+"/"+req.Name, cancel)
	go func() {
		created, err := m.engineOf(req.Engine).Create(ctx, spec, t)
		if err != nil {
			t.finish(err)
			return
		}
		t.finish(nil)
		m.upsertInstance(created)
	}()
	core.OK(c, gin.H{"task": t.Snapshot()})
}

// resizeH POST /virt/instances/:id/resize：调整规格（config 级，部分需重启生效）。
func (m *Module) resizeH(c *gin.Context) {
	row, err := m.loadInstance(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	var req struct {
		VCPU     int `json:"vcpu"`
		MemoryMB int `json:"memory_mb"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	// 单台上限
	max := MaxInstance(m.cachedHost())
	if over := SpecCheck(Spec{VCPU: req.VCPU, MemoryMB: req.MemoryMB, DiskGB: row.DiskGB}, max); over != "" {
		core.Err(c, 400, over)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := m.engineOf(row.Engine).Resize(ctx, row.Name, Spec{VCPU: req.VCPU, MemoryMB: req.MemoryMB}); err != nil {
		core.Err(c, 500, "调整失败: "+err.Error())
		return
	}
	updates := map[string]any{}
	if req.VCPU > 0 {
		updates["vcpu"] = req.VCPU
	}
	if req.MemoryMB > 0 {
		updates["memory_mb"] = req.MemoryMB
	}
	if len(updates) > 0 {
		m.db.Model(row).Updates(updates)
	}
	core.OK(c, gin.H{"ok": true, "hint": "CPU/内存上限已更新，重启实例后完全生效"})
}

// ejectISOH POST /virt/instances/:id/eject-iso：弹出 KVM 虚拟机光驱里的 ISO。
// Windows 安装完成后弹出安装盘，重启不再进安装器（光驱常驻时每次重启都会引导 ISO）。
func (m *Module) ejectISOH(c *gin.Context) {
	row, err := m.loadInstance(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if row.Engine != engineKVM {
		core.Err(c, 400, "仅 KVM 虚拟机支持弹出 ISO")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := m.kvmEjectISO(ctx, row.Name); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"ok": true})
}

// deleteH DELETE /virt/instances/:id?disks=1：删除实例（仅 admin；「是否删磁盘」默认不删；
// 两段确认由前端完成）。
// RUN-01：保盘删除的引擎能力矩阵——KVM 磁盘是独立文件可保留；LXC 根盘随容器销毁、
// Incus DELETE 连带根盘，均无独立「保磁盘」语义。请求保盘时如实拒绝（若继续删除
// 并同步清掉 DB 记录，用户会以为数据还在而实际已丢失），界面确认按引擎准确说明影响。
func (m *Module) deleteH(c *gin.Context) {
	row, err := m.loadInstance(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	eng := m.engineOf(row.Engine)
	disks := c.Query("disks") == "1"
	if !disks && eng.Kind() != "kvm" {
		core.Err(c, 400, fmt.Sprintf("%s 引擎删除实例必然连带根盘，无法保留磁盘；如需保留数据请先备份/导出后再选择彻底删除", row.Engine))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	if err := eng.Remove(ctx, row.Name, disks); err != nil {
		core.Err(c, 500, "删除失败: "+err.Error())
		return
	}
	m.db.Delete(row)
	core.OK(c, gin.H{"ok": true})
}

// metricsH GET /virt/instances/:id/metrics：基本指标。
func (m *Module) metricsH(c *gin.Context) {
	row, err := m.loadInstance(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	data, err := m.engineOf(row.Engine).Metrics(ctx, row.Name)
	if err != nil {
		core.Err(c, 500, "指标获取失败: "+err.Error())
		return
	}
	core.OK(c, data)
}

// listForwardsH GET /virt/instances/:id/forwards：端口转发列表（仅 Incus 入口）。
func (m *Module) listForwardsH(c *gin.Context) {
	row, err := m.loadInstance(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if row.Engine != engineIncus {
		core.Err(c, 400, "端口转发当前仅 Incus 入口支持（LXC/KVM 需写 DNAT 规则，在后续版本提供）")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	list, err := m.engineOf(row.Engine).(*incusEngine).ListForwards(ctx, row.Name)
	if err != nil {
		core.Err(c, 500, "读取失败: "+err.Error())
		return
	}
	core.OK(c, list)
}

// addForwardH POST /virt/instances/:id/forwards：添加端口转发。
func (m *Module) addForwardH(c *gin.Context) {
	row, err := m.loadInstance(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if row.Engine != engineIncus {
		core.Err(c, 400, "端口转发当前仅 Incus 入口支持（LXC/KVM 需写 DNAT 规则，在后续版本提供）")
		return
	}
	var req ForwardSpec
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if req.Protocol == "" {
		req.Protocol = "tcp"
	}
	if req.Protocol != "tcp" && req.Protocol != "udp" {
		core.Err(c, 400, "协议仅支持 tcp/udp")
		return
	}
	if req.ListenPort < 1024 || req.ListenPort > 65535 || req.TargetPort < 1 || req.TargetPort > 65535 {
		core.Err(c, 400, "端口需在 1024-65535（宿主机监听）/ 1-65535（实例目标）之间")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := m.engineOf(row.Engine).SetForward(ctx, row.Name, req, false); err != nil {
		core.Err(c, 500, "添加失败: "+err.Error())
		return
	}
	m.db.Create(&VirtForward{
		InstanceID: row.ID, InstanceName: row.Name,
		ListenPort: req.ListenPort, TargetPort: req.TargetPort, Protocol: req.Protocol,
	})
	core.OK(c, gin.H{"ok": true})
}

// delForwardH DELETE /virt/instances/:id/forwards/:port：按监听端口删除转发。
func (m *Module) delForwardH(c *gin.Context) {
	row, err := m.loadInstance(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if row.Engine != engineIncus {
		core.Err(c, 400, "端口转发当前仅 Incus 入口支持")
		return
	}
	port, _ := strconv.Atoi(c.Param("port"))
	proto := c.DefaultQuery("protocol", "tcp")
	if port <= 0 {
		core.Err(c, 400, "端口非法")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := m.engineOf(row.Engine).SetForward(ctx, row.Name, ForwardSpec{ListenPort: port, Protocol: proto}, true); err != nil {
		core.Err(c, 500, "删除失败: "+err.Error())
		return
	}
	m.db.Where("instance_id = ? AND listen_port = ?", row.ID, port).Delete(&VirtForward{})
	core.OK(c, gin.H{"ok": true})
}

// listTasksH GET /virt/tasks：任务列表。
func (m *Module) listTasksH(c *gin.Context) {
	core.OK(c, m.tasks.List())
}

// cancelTaskH POST /virt/tasks/:id/cancel：取消任务（ISO 下载等）。
func (m *Module) cancelTaskH(c *gin.Context) {
	if !m.tasks.CancelTask(c.Param("id")) {
		core.Err(c, 404, "任务不存在")
		return
	}
	core.OK(c, gin.H{"ok": true})
}

// getConfigH GET /virt/config：读取配置。
func (m *Module) getConfigH(c *gin.Context) {
	core.OK(c, m.cfg)
}

// putConfigH PUT /virt/config：保存自定义门槛（仅 admin；不低于下限，§6.12）。
// 调低之后：已超出的部分只提示，不拦截；调高之后：已装入口与已有实例不受影响。
func (m *Module) putConfigH(c *gin.Context) {
	var req Config
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if msg := ValidateConfig(&req); msg != "" {
		core.Err(c, 400, msg)
		return
	}
	raw, err := json.Marshal(&req)
	if err != nil {
		core.Err(c, 500, "序列化失败")
		return
	}
	if err := core.SetSetting(m.db, core.KVirtCfg, string(raw)); err != nil {
		core.Err(c, 500, "保存失败: "+err.Error())
		return
	}
	m.cfg = LoadConfig(settingReader{m.db})
	core.OK(c, m.cfg)
}
