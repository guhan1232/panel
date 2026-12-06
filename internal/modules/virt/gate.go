// gate.go —— 环境检测：门槛、能力、同装分档。
// 核心为纯函数（docs/Virtualization-Plan.md §6.3），不触外设，便于表驱动单测。
// 口径（§3.2）：「核」按逻辑 CPU 数；内存按总内存；硬盘按存储目录所在分区的
// 总容量与剩余空间；边界一律「大于等于」（含等于）；单台上限统一「一半」。
package virt

import (
	"fmt"
	"math"
)

// GateItem 门槛/能力单项检测结果（前端逐项展示，写明差在哪）。
type GateItem struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Required string `json:"required"`
	Actual   string `json:"actual"`
	Passed   bool   `json:"passed"`
}

// engineGate 门槛逐项比对（含等于）。diskFreeGB 对应「门槛按存储目录所在分区的剩余空间」。
func engineGate(in HostInfo, thr Threshold) []GateItem {
	return []GateItem{
		{
			Key: "cpu", Label: "CPU（逻辑核）",
			Required: fmt.Sprintf("≥ %d 核", thr.CPU),
			Actual:   fmt.Sprintf("%d 核", in.CPU),
			Passed:   in.CPU >= thr.CPU,
		},
		{
			Key: "mem", Label: "内存（总内存）",
			Required: fmt.Sprintf("≥ %dG", thr.MemGB),
			Actual:   fmt.Sprintf("%.1fG", in.MemTotalGB),
			Passed:   int(math.Floor(in.MemTotalGB)) >= thr.MemGB,
		},
		{
			Key: "disk", Label: "存储分区剩余空间",
			Required: fmt.Sprintf("≥ %dG", thr.DiskGB),
			Actual:   fmt.Sprintf("%.1fG", in.DiskFreeGB),
			Passed:   int(math.Floor(in.DiskFreeGB)) >= thr.DiskGB,
		},
	}
	// thr/cfg 中 cfg 仅用于校验下限的取值合法性，检测本身只依赖 thr
}

// Threshold 入口门槛（可调；默认与下限见 §6.12）。
type Threshold struct {
	CPU    int `json:"cpu"`
	MemGB  int `json:"mem_gb"`
	DiskGB int `json:"disk_gb"`
}

// thresholdOf 按入口类型取门槛（Incus 安装入口按 LXC 门槛，§12 第 3 条）。
func thresholdOf(kind string, cfg *Config) Threshold {
	if kind == engineKVM {
		return Threshold{CPU: cfg.KVM.CPU, MemGB: cfg.KVM.MemGB, DiskGB: cfg.KVM.DiskGB}
	}
	return Threshold{CPU: cfg.LXC.CPU, MemGB: cfg.LXC.MemGB, DiskGB: cfg.LXC.DiskGB}
}

// gatePassed 门槛是否全部通过。
func gatePassed(items []GateItem) bool {
	for _, it := range items {
		if !it.Passed {
			return false
		}
	}
	return true
}

// incusDistroAllowed Incus 展示条件（§4.3）：发行版官方稳定源自带才算「官方有维护」——
// Debian 13 起、Ubuntu 24.04 起，按「大于等于」比较，新版本自动通过。
// RHEL 系与更老系统不显示；白名单不可调整（它取决于事实而不是偏好）。
func incusDistroAllowed(osID string, osMajor int) bool {
	switch osID {
	case "debian":
		return osMajor >= 13
	case "ubuntu":
		return osMajor >= 24
	}
	return false
}

// capKVM KVM 能力检测：以读写方式打开 /dev/kvm（CPU 标志存在但设备不可用是云主机常态，以设备为准）。
func capKVM(in HostInfo) GateItem {
	return GateItem{
		Key: "kvm_dev", Label: "/dev/kvm 设备",
		Required: "可读写打开",
		Actual:   map[bool]string{true: "可用", false: "不可用"}[in.KvmDev],
		Passed:   in.KvmDev,
	}
}

// capLXC LXC 能力检测：用户命名空间可用、cgroup 已挂载、/etc/subuid 与 /etc/subgid 存在。
func capLXC(in HostInfo) []GateItem {
	return []GateItem{
		{
			Key: "user_ns", Label: "用户命名空间",
			Required: "可用",
			Actual:   map[bool]string{true: "可用", false: "不可用"}[in.UserNS],
			Passed:   in.UserNS,
		},
		{
			Key: "cgroup", Label: "cgroup 挂载",
			Required: "已挂载",
			Actual:   map[bool]string{true: "已挂载", false: "未挂载"}[in.CgroupMounted],
			Passed:   in.CgroupMounted,
		},
		{
			Key: "subuid", Label: "/etc/subuid 与 /etc/subgid",
			Required: "存在",
			Actual:   map[bool]string{true: "存在", false: "缺失"}[in.Subuid],
			Passed:   in.Subuid,
		},
	}
}

// TierCount 同装分档（§6.3）：min(3, 核数÷每入口核 向下取整, 内存G÷每入口G 向下取整)。
// 结果为 0 但达到 LXC 门槛时记为 1（§3.3：8 核 8G 的云主机至少能装一个 LXC）。
// 式中的 8/16 取自设置（§6.12），可调（下限 4/8）。
func TierCount(in HostInfo, thr Threshold, cfg *Config) int {
	perCPU := cfg.TierCPU
	perMem := cfg.TierMemGB
	if perCPU <= 0 {
		perCPU = DefTierCPU
	}
	if perMem <= 0 {
		perMem = DefTierMemGB
	}
	n := int(math.Min(
		float64(in.CPU)/float64(perCPU),
		math.Floor(in.MemTotalGB/float64(perMem)),
	))
	// 只装满 min 前先钳到 3（入口数量上限固定为 3，§12 第 9 条）
	if n > 3 {
		n = 3
	}
	if n < 1 && gatePassed(engineGate(in, thr)) {
		n = 1
	}
	return n
}