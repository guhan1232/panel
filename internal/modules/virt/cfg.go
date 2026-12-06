// cfg.go —— 自定义配置（docs/Virtualization-Plan.md §6.12）。
// 「自定义配置」指定的是门槛可在设置里调整；实例规格自选是创建向导本来就有的。
// 存放：设置项 virt_cfg_json（仅 admin 可改），带「恢复默认」。
// 下限规则：门槛类是默认值的一半；不可调整项（单台上限「一半」、Incus 白名单）不在此处。
package virt

import (
	"encoding/json"
	"fmt"
	"strings"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// 入口类型常量。
const (
	engineLXC   = "lxc"
	engineKVM   = "kvm"
	engineIncus = "incus"
)

// 引擎顺序（环境检测报告固定输出顺序）。
var engineKinds = []string{engineLXC, engineKVM, engineIncus}

// 默认值（§6.12 表）。
const (
	DefTierCPU       = 8   // 每个入口占用（同装分档）
	DefTierMemGB     = 16
	DefBaseReserveGB = 4.0 // 基础预留的固定部分
	DefBaseReserveMin = 2.0 // 基础预留固定部分的下限
	MinAllocAfterInstall = 2.0 // 从第二个入口起，装后至少剩 2G 可分配
)

// DefOverhead 入口固定开销默认值（估算，高级设置可改，下限 0）。
var DefOverhead = map[string]float64{
	engineKVM:   0.5,
	engineLXC:   0.25,
	engineIncus: 1.0,
}

// DefThresholds 各入口门槛默认值与下限（默认值的一半）。
var DefThresholds = map[string]Threshold{
	engineKVM: {CPU: 8, MemGB: 16, DiskGB: 200},
	engineLXC: {CPU: 8, MemGB: 6, DiskGB: 100},
}

var MinThresholds = map[string]Threshold{
	engineKVM: {CPU: 4, MemGB: 8, DiskGB: 100},
	engineLXC: {CPU: 4, MemGB: 3, DiskGB: 50},
}

// GateCfg 单入口门槛（JSON 形态）。
type GateCfg struct {
	CPU    int `json:"cpu"`
	MemGB  int `json:"mem_gb"`
	DiskGB int `json:"disk_gb"`
}

// Config 虚拟化全局配置（virt_cfg_json）。
type Config struct {
	KVM           GateCfg            `json:"kvm"`
	LXC           GateCfg            `json:"lxc"`
	TierCPU       int                `json:"tier_cpu"`        // 同装分档：每入口核数
	TierMemGB     int                `json:"tier_mem_gb"`     // 同装分档：每入口内存 G
	BaseReserveGB float64            `json:"base_reserve_gb"` // 基础预留固定部分
	Overhead      map[string]float64 `json:"overhead"`        // 入口固定开销（高级设置）
	StorageDir    string             `json:"storage_dir"`     // 存储目录（空 = 面板数据目录下 virt/storage）
	ImageRemote   string             `json:"image_remote"`    // Incus 镜像源（simplestreams 服务器）
}

// DefaultConfig 默认配置（含 §6.12 默认值与入口固定开销）。
func DefaultConfig() *Config {
	return &Config{
		KVM:           GateCfg{CPU: DefThresholds[engineKVM].CPU, MemGB: DefThresholds[engineKVM].MemGB, DiskGB: DefThresholds[engineKVM].DiskGB},
		LXC:           GateCfg{CPU: DefThresholds[engineLXC].CPU, MemGB: DefThresholds[engineLXC].MemGB, DiskGB: DefThresholds[engineLXC].DiskGB},
		TierCPU:       DefTierCPU,
		TierMemGB:     DefTierMemGB,
		BaseReserveGB: DefBaseReserveGB,
		Overhead: map[string]float64{
			engineKVM: DefOverhead[engineKVM], engineLXC: DefOverhead[engineLXC], engineIncus: DefOverhead[engineIncus],
		},
		StorageDir:  "",
		ImageRemote: "https://images.linuxcontainers.org",
	}
}

// LoadConfig 读取配置（无配置 / 解析失败回退默认值）。
func LoadConfig(db interface {
	GetSetting(key string) string
}) *Config {
	cfg := DefaultConfig()
	if raw := db.GetSetting(core.KVirtCfg); raw != "" {
		var loaded Config
		if err := json.Unmarshal([]byte(raw), &loaded); err == nil {
			// 逐字段覆盖，零值字段回退默认（部分字段是后续版本新增时兼容旧 JSON）
			if loaded.KVM.CPU > 0 {
				cfg.KVM = loaded.KVM
			}
			if loaded.LXC.CPU > 0 {
				cfg.LXC = loaded.LXC
			}
			if loaded.TierCPU > 0 {
				cfg.TierCPU = loaded.TierCPU
			}
			if loaded.TierMemGB > 0 {
				cfg.TierMemGB = loaded.TierMemGB
			}
			if loaded.BaseReserveGB > 0 {
				cfg.BaseReserveGB = loaded.BaseReserveGB
			}
			if loaded.Overhead != nil {
				cfg.Overhead = loaded.Overhead
			}
			cfg.StorageDir = strings.TrimSpace(loaded.StorageDir)
			cfg.ImageRemote = strings.TrimSpace(loaded.ImageRemote)
		}
	}
	return cfg
}

// ValidateConfig 保存时校验（§6.12）：不低于下限、数值合法。返回错误说明；空串即通过。
func ValidateConfig(cfg *Config) string {
	kvmMin := MinThresholds[engineKVM]
	lxcMin := MinThresholds[engineLXC]
	if cfg.KVM.CPU < kvmMin.CPU || cfg.KVM.MemGB < kvmMin.MemGB || cfg.KVM.DiskGB < kvmMin.DiskGB {
		return fmt.Sprintf("KVM 门槛不可低于下限（%d 核 / %dG / %dG）", kvmMin.CPU, kvmMin.MemGB, kvmMin.DiskGB)
	}
	if cfg.LXC.CPU < lxcMin.CPU || cfg.LXC.MemGB < lxcMin.MemGB || cfg.LXC.DiskGB < lxcMin.DiskGB {
		return fmt.Sprintf("LXC 门槛不可低于下限（%d 核 / %dG / %dG）", lxcMin.CPU, lxcMin.MemGB, lxcMin.DiskGB)
	}
	if cfg.TierCPU < 4 || cfg.TierMemGB < 8 {
		return "同装分档的每入口占用不可低于 4 核 / 8G"
	}
	if cfg.BaseReserveGB < DefBaseReserveMin {
		return fmt.Sprintf("基础预留固定部分不可低于 %.0fG", DefBaseReserveMin)
	}
	for _, k := range engineKinds {
		if v, ok := cfg.Overhead[k]; ok && v < 0 {
			return "入口固定开销不可为负"
		}
	}
	return ""
}

// thresholdsOfCfg 把 JSON 配置转成检测用的门槛表。
func thresholdsOfCfg(cfg *Config) map[string]Threshold {
	return map[string]Threshold{
		engineKVM:   {CPU: cfg.KVM.CPU, MemGB: cfg.KVM.MemGB, DiskGB: cfg.KVM.DiskGB},
		engineLXC:   {CPU: cfg.LXC.CPU, MemGB: cfg.LXC.MemGB, DiskGB: cfg.LXC.DiskGB},
		engineIncus: {CPU: cfg.LXC.CPU, MemGB: cfg.LXC.MemGB, DiskGB: cfg.LXC.DiskGB}, // Incus 安装入口按 LXC 门槛（§12 第 3 条）
	}
}