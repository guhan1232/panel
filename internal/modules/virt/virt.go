// virt.go —— 虚拟化模块主体（docs/Virtualization-Plan.md）：LXC、KVM、Incus 三入口。
// Module：New / Start / Register；数据模型 §6.2；状态同步 §6.11。
// 面板重启、停止、崩溃都不影响运行中的实例（§8.3 不变量）：KVM 由 libvirtd 托管、
// LXC 由 lxc 自己守护、Incus 实例由 incusd 托管，都不是面板的子进程。
package virt

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// VirtEngine 已安装的入口（§6.2）。
type VirtEngine struct {
	Kind        string     `gorm:"primaryKey;size:16" json:"kind"`
	State       string     `gorm:"size:16" json:"state"` // not_installed | installing | installed | failed
	Version     string     `gorm:"size:32" json:"version"`
	InstalledAt *time.Time `json:"installed_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// VirtInstance 实例（三个入口的实例合并成一张表、一个列表，§6.2）。
type VirtInstance struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Engine    string    `gorm:"size:16;uniqueIndex:idx_virt_engine_name" json:"engine"`
	Type      string    `gorm:"size:16" json:"type"` // container | vm
	Name      string    `gorm:"size:64;uniqueIndex:idx_virt_engine_name" json:"name"`
	UUID      string    `gorm:"size:64" json:"uuid"`
	VCPU      int       `json:"vcpu"`
	MemoryMB  int       `json:"memory_mb"`
	DiskGB    int       `json:"disk_gb"`
	Status    string    `gorm:"size:16" json:"status"`
	IPs       string    `gorm:"size:256" json:"ips"` // 逗号分隔
	OS        string    `gorm:"size:64" json:"os"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ipsList IP 列表输出。
func (v *VirtInstance) ipsList() []string {
	if v.IPs == "" {
		return []string{}
	}
	return strings.Split(v.IPs, ",")
}

// VirtForward 端口转发（§6.2：仅 Incus 入口实时生效；本表为 Incus proxy 设备的持久层，
// P4 的 LXC/KVM DNAT 规则也落此表）。
type VirtForward struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	InstanceID   uint      `gorm:"index" json:"instance_id"`
	ListenPort   int       `json:"listen_port"`
	TargetPort   int       `json:"target_port"`
	Protocol     string    `gorm:"size:8" json:"protocol"`
	InstanceName string    `gorm:"size:64" json:"instance_name"`
	CreatedAt    time.Time `json:"created_at"`
}

// VirtImage 镜像（ISO、云镜像、模板，§6.2）。
type VirtImage struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Kind      string    `gorm:"size:16;index" json:"kind"` // iso | cloud | template
	Name      string    `gorm:"size:128;uniqueIndex" json:"name"`
	Os        string    `gorm:"size:32" json:"os"`
	Arch      string    `gorm:"size:16" json:"arch"`
	Size      int64     `json:"size"`
	Path      string    `gorm:"size:256" json:"path"`
	SHA256    string    `gorm:"size:64" json:"sha256"`
	Source    string    `gorm:"size:256" json:"source"` // url | upload
	CreatedAt time.Time `json:"created_at"`
}

// Module 虚拟化模块。
type Module struct {
	db      *gorm.DB
	dataDir string

	cfg   *Config
	tasks *TaskManager
	engines map[string]Engine

	mu        sync.Mutex
	hostCache HostInfo
	hostAt    time.Time
	syncStop  chan struct{}
}

// New 创建模块。
func New(db *gorm.DB, dataDir string) *Module {
	m := &Module{
		db:       db,
		dataDir:  dataDir,
		tasks:    NewTaskManager(),
		syncStop: make(chan struct{}),
	}
	m.cfg = LoadConfig(settingReader{db})
	m.engines = map[string]Engine{
		engineLXC:   &lxcEngine{m: m},
		engineKVM:   &kvmEngine{m: m},
		engineIncus: &incusEngine{m: m},
	}
	return m
}

// settingReader core.GetSetting 的 db 绑定适配。
type settingReader struct{ db *gorm.DB }

func (r settingReader) GetSetting(key string) string { return core.GetSetting(r.db, key) }

// Config 暴露当前配置（handlers 用）。
func (m *Module) Config() *Config { return m.cfg }

// StorageDir 存储目录（ISO / 云镜像 / KVM 磁盘；可配置，云主机常见小系统盘+大数据盘）。
func (m *Module) StorageDir() string {
	if d := m.cfg.StorageDir; d != "" {
		return d
	}
	return m.dataDir + "/virt/storage"
}

// engineOf 按类型取引擎。
func (m *Module) engineOf(kind string) Engine { return m.engines[kind] }

// Start 迁移表、修复中断的安装任务、启动状态同步。
func (m *Module) Start() error {
	if err := m.db.AutoMigrate(&VirtEngine{}, &VirtInstance{}, &VirtForward{}, &VirtImage{}); err != nil {
		return err
	}
	// 上次运行遗留的 installing 状态一律置为失败（安装进程随面板退出被终止）
	m.db.Model(&VirtEngine{}).Where("state = ?", EngineInstalling).
		Updates(map[string]any{"state": EngineFailed, "version": ""})
	go m.syncLoop()
	return nil
}

// Stop 停止后台同步。
func (m *Module) Stop() {
	select {
	case <-m.syncStop:
	default:
		close(m.syncStop)
	}
}

// syncLoop 状态同步定时器（§6.11：KVM 轮询 virsh、LXC 轮询 lxc-info；
// Incus 事件流见 engine_incus.go 的事件订阅。统一低频轮询 + 手动同步兜底）。
func (m *Module) syncLoop() {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.syncStop:
			return
		case <-ticker.C:
			if _, err := m.SyncAll(); err != nil {
				slog.Debug("虚拟化状态同步失败", "err", err)
			}
		}
	}
}

// SyncAll 同步所有已装引擎的实例状态。
func (m *Module) SyncAll() (int, error) {
	total := 0
	for _, kind := range engineKinds {
		if !m.engineInstalled(kind) {
			continue
		}
		n, err := m.SyncInstances(kind)
		if err != nil {
			slog.Debug("实例同步失败", "engine", kind, "err", err)
			continue
		}
		total += n
	}
	return total, nil
}

// engineInstalled 引擎是否已装。
func (m *Module) engineInstalled(kind string) bool {
	var row VirtEngine
	if err := m.db.Where("kind = ?", kind).First(&row).Error; err != nil {
		return false
	}
	return row.State == EngineInstalled
}

// SyncInstances 从引擎同步实例到 DB（upsert + 清理已消失的实例）。
func (m *Module) SyncInstances(kind string) (int, error) {
	e := m.engineOf(kind)
	if e == nil {
		return 0, errUnknownEngine
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	list, err := e.List(ctx)
	if err != nil {
		return 0, err
	}
	seen := map[string]bool{}
	for _, inst := range list {
		seen[inst.Name] = true
		m.upsertInstance(inst)
	}
	// 引擎里已不存在的实例从 DB 清除
	var rows []VirtInstance
	m.db.Where("engine = ?", kind).Find(&rows)
	for _, r := range rows {
		if !seen[r.Name] {
			m.db.Delete(&r)
		}
	}
	return len(list), nil
}

// upsertInstance 按 engine+name 更新或插入实例行。
// 引擎探测不到的字段（如 KVM 的磁盘大小）不覆盖 DB 已有值。
func (m *Module) upsertInstance(inst Instance) {
	var row VirtInstance
	err := m.db.Where("engine = ? AND name = ?", inst.Engine, inst.Name).First(&row).Error
	ips := strings.Join(inst.IPs, ",")
	if err != nil {
		m.db.Create(&VirtInstance{
			Engine: inst.Engine, Type: inst.Type, Name: inst.Name, UUID: inst.UUID,
			VCPU: inst.VCPU, MemoryMB: inst.MemoryMB, DiskGB: inst.DiskGB,
			Status: inst.Status, IPs: ips, OS: inst.OS,
		})
		return
	}
	updates := map[string]any{
		"uuid": inst.UUID, "vcpu": inst.VCPU, "memory_mb": inst.MemoryMB,
		"status": inst.Status, "type": inst.Type,
	}
	if inst.DiskGB > 0 {
		updates["disk_gb"] = inst.DiskGB
	}
	if ips != "" {
		updates["ips"] = ips
	}
	if inst.OS != "" {
		updates["os"] = inst.OS
	}
	m.db.Model(&row).Updates(updates)
}

// markEngineState 更新引擎状态（安装 / 卸载完成）。
func (m *Module) markEngineState(kind, state, version string) error {
	now := time.Now()
	var row VirtEngine
	if err := m.db.Where("kind = ?", kind).First(&row).Error; err != nil {
		rec := VirtEngine{Kind: kind, State: state, Version: version, UpdatedAt: now}
		if state == EngineInstalled {
			rec.InstalledAt = &now
		}
		return m.db.Create(&rec).Error
	}
	updates := map[string]any{"state": state, "version": version, "updated_at": now}
	if state == EngineInstalled {
		updates["installed_at"] = now
	}
	return m.db.Model(&row).Updates(updates).Error
}

// cachedHost 宿主机信息（短缓存 30s：云主机可升配后重启，不能只在启动时算一次）。
func (m *Module) cachedHost() HostInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	if time.Since(m.hostAt) < 30*time.Second {
		return m.hostCache
	}
	h := Collect(m.StorageDir())
	m.hostCache = h
	m.hostAt = time.Now()
	return h
}

// buildReport 组装单个引擎的检测报告（门槛、能力、展示条件、实例数）。
func (m *Module) buildReport(e Engine) EngineReport {
	kind := e.Kind()
	host := m.cachedHost()
	thr := thresholdsOfCfg(m.cfg)[kind]
	items := engineGate(host, thr)
	r := EngineReport{
		Kind: kind, Name: engineName(kind),
		State: EngineNotInstalled, Caps: e.Capabilities(),
	}
	// 展示条件（§4.3）：Incus 按发行版白名单；LXC/KVM 限 Debian/Ubuntu/RHEL 系（R13）
	r.Display = kindDisplay(kind, host)
	if !r.Display {
		r.Reason = "当前发行版不在支持范围（LXC/Incus：Debian、Ubuntu；KVM 另含 RHEL 系）"
	}
	// 能力检测
	switch kind {
	case engineKVM:
		it := capKVM(host)
		items = append(items, it)
		if !it.Passed {
			r.Reason = "宿主机没有可用的 /dev/kvm 设备（云主机普通实例普遍没有，需要物理机/裸金属或开放嵌套虚拟化）"
		}
	case engineLXC:
		items = append(items, capLXC(host)...)
	case engineIncus:
		// Incus 安装入口按 LXC 门槛（§12 第 3 条）；入口内创建虚拟机时再按 KVM 门槛逐项检查
		if !incusDistroAllowed(host.OsID, host.OsMajor) {
			r.Reason = "Incus 仅在 Debian 13 起、Ubuntu 24.04 起的官方稳定源提供；Ubuntu 的 Incus 位于 universe 组件，安全更新由上游维护（6.0 LTS 支持约 5 年）"
		}
	}
	r.Items = items
	r.Usable = gatePassed(items) && r.Display
	// 已装状态
	var row VirtEngine
	if err := m.db.Where("kind = ?", kind).First(&row).Error; err == nil {
		r.State = row.State
		r.Version = row.Version
		r.Installed = row.State == EngineInstalled
	}
	var instCount int64
	m.db.Model(&VirtInstance{}).Where("engine = ?", kind).Count(&instCount)
	r.InstalledCount = int(instCount)
	return r
}

// engineName 入口显示名。
func engineName(kind string) string {
	switch kind {
	case engineLXC:
		return "LXC 容器"
	case engineKVM:
		return "KVM 虚拟机"
	case engineIncus:
		return "Incus"
	}
	return kind
}

// kindDisplay 入口是否展示（发行版白名单，§4.1 分工表）。
func kindDisplay(kind string, host HostInfo) bool {
	switch host.OsID {
	case "debian", "ubuntu":
		return true
	case "centos", "rocky", "almalinux", "rhel", "fedora", "ol", "opencloudos", "anolis", "tencentos":
		return kind == engineKVM // RHEL 系只有 KVM（R13：LXC 与 Incus 在 RHEL 系没有官方包）
	}
	return false
}

// GetInstalledKinds 已装入口列表。
func (m *Module) GetInstalledKinds() []string {
	var rows []VirtEngine
	m.db.Where("state = ?", EngineInstalled).Find(&rows)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Kind)
	}
	return out
}

// errUnknownEngine 未知入口。
var errUnknownEngine = fmt.Errorf("未知入口类型")

// runningVMMem 汇总运行中虚拟机的内存之和（KVM + Incus 虚拟机；容器内存只是上限不预占）。
func (m *Module) runningVMMem() float64 {
	var rows []VirtInstance
	m.db.Where("type = ? AND status = ?", TypeVM, InstRunning).Find(&rows)
	sum := 0.0
	for _, r := range rows {
		sum += float64(r.MemoryMB) / 1024
	}
	return sum
}