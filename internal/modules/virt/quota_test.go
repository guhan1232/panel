// quota_test.go —— 预留与总和的表驱动单测（docs/Virtualization-Plan.md §8.1）。
// 基础预留取整、固定开销累加、装第二个入口被拒、启动虚拟机被拒、容器只提示。
package virt

import (
	"testing"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// TestBaseReserve 基础预留：max(固定部分, 总内存 10%)，向上取整到整 GB（§12 第 7 条）。
func TestBaseReserve(t *testing.T) {
	cases := []struct {
		memGB    float64
		fixed    float64
		want     float64
	}{
		{16, 4, 4},   // 10% = 1.6 → max(4, 2) = 4
		{32, 4, 4},   // 10% = 3.2 → ceil 4 → max(4,4)=4
		{48, 4, 5},   // 10% = 4.8 → ceil 5
		{128, 4, 13}, // 10% = 12.8 → ceil 13
		{8, 4, 4},    // 10% = 0.8 → max(4, 1) = 4
		{16, 6, 6},   // 固定部分调大生效
		{16, 1, 2},   // 固定部分低于下限按 2G 处理（保存时有校验兜底）
	}
	for _, tc := range cases {
		if got := BaseReserve(tc.memGB, tc.fixed); got != tc.want {
			t.Errorf("BaseReserve(%.0f, %.0f) = %.1f, want %.1f", tc.memGB, tc.fixed, got, tc.want)
		}
	}
}

// TestAllocableMem 可分配内存（§6.10 例：16G 宿主机只装 KVM → 11.5G）。
func TestAllocableMem(t *testing.T) {
	cfg := DefaultConfig()
	// 16G 只装 KVM：基础预留 4G + libvirt 0.5G → 11.5G
	if got := AllocableMem(16, []string{engineKVM}, cfg); got != 11.5 {
		t.Errorf("AllocableMem(16G, kvm) = %.1f, want 11.5", got)
	}
	// 空入口：16 - 4 = 12
	if got := AllocableMem(16, nil, cfg); got != 12 {
		t.Errorf("AllocableMem(16G, []) = %.1f, want 12", got)
	}
	// 三入口同装：16 - 4 - (0.5+0.25+1) = 10.25
	if got := AllocableMem(16, []string{engineKVM, engineLXC, engineIncus}, cfg); got != 10.25 {
		t.Errorf("AllocableMem(16G, all) = %.2f, want 10.25", got)
	}
}

// TestInstallOverheadCheck 从第二个入口起的预留检查（§6.10 / §12 第 7 条）。
func TestInstallOverheadCheck(t *testing.T) {
	cfg := DefaultConfig()
	// 第一个入口不做检查
	if ok, _ := InstallOverheadCheck(4, nil, engineLXC, cfg); !ok {
		t.Error("第一个入口不应做预留检查")
	}
	// 16G 已装 LXC，再装 Incus：16 - 4 - 0.25 - 1 = 10.75 >= 2 → 通过
	if ok, _ := InstallOverheadCheck(16, []string{engineLXC}, engineIncus, cfg); !ok {
		t.Error("16G 装第二个入口应通过")
	}
	// 小内存机器：4G 已装 LXC，再装 Incus：4 - 4 - 0.25 - 1 < 0 → 拒绝并报差多少
	ok, short := InstallOverheadCheck(4, []string{engineLXC}, engineIncus, cfg)
	if ok {
		t.Error("4G 装第二个入口应拒绝")
	}
	if short < 1 {
		t.Errorf("差额应明确（got %.2f）", short)
	}
}

// TestVMStartCheck 启动虚拟机时的内存检查（§6.10）。
func TestVMStartCheck(t *testing.T) {
	// 例：可分配 11.5G，已运行一台 4G，再启动 8G → 12 > 11.5 拒绝，差 0.5
	if ok, short := VMStartCheck(4, 8, 11.5); ok {
		t.Error("超出可分配的启动应拒绝")
	} else if short != 0.5 {
		t.Errorf("差额 = %.1f, want 0.5", short)
	}
	// 恰好等额通过（含等于）
	if ok, _ := VMStartCheck(3.5, 8, 11.5); !ok {
		t.Error("等额启动应通过")
	}
}

// TestValidateConfig 自定义配置校验（§6.12：不低于下限；下限是默认值的一半）。
func TestValidateConfig(t *testing.T) {
	// 默认配置合法
	if msg := ValidateConfig(DefaultConfig()); msg != "" {
		t.Errorf("默认配置应合法: %s", msg)
	}
	// KVM 降到下限（4核8G100G）合法
	low := DefaultConfig()
	low.KVM = GateCfg{CPU: 4, MemGB: 8, DiskGB: 100}
	if msg := ValidateConfig(low); msg != "" {
		t.Errorf("下限值应合法: %s", msg)
	}
	// 低于下限拒绝
	bad := DefaultConfig()
	bad.KVM = GateCfg{CPU: 3, MemGB: 8, DiskGB: 100}
	if msg := ValidateConfig(bad); msg == "" {
		t.Error("KVM 核数低于下限应拒绝")
	}
	bad = DefaultConfig()
	bad.LXC = GateCfg{CPU: 4, MemGB: 2, DiskGB: 50}
	if msg := ValidateConfig(bad); msg == "" {
		t.Error("LXC 内存低于下限应拒绝")
	}
	// 分档占用低于 4核/8G 拒绝
	bad = DefaultConfig()
	bad.TierCPU = 2
	if msg := ValidateConfig(bad); msg == "" {
		t.Error("分档占用低于下限应拒绝")
	}
	// 基础预留低于 2G 拒绝
	bad = DefaultConfig()
	bad.BaseReserveGB = 1
	if msg := ValidateConfig(bad); msg == "" {
		t.Error("基础预留低于下限应拒绝")
	}
	// 固定开销为负拒绝
	bad = DefaultConfig()
	bad.Overhead = map[string]float64{engineKVM: -0.1}
	if msg := ValidateConfig(bad); msg == "" {
		t.Error("固定开销为负应拒绝")
	}
}

// TestLoadConfigRoundTrip 配置持久化回读（默认值兜底零值字段）。
func TestLoadConfigRoundTrip(t *testing.T) {
	cfg := DefaultConfig()
	cfg.KVM = GateCfg{CPU: 12, MemGB: 24, DiskGB: 300}
	raw := mustJSON(t, cfg)
	rd := fakeReader{core.KVirtCfg: raw}
	loaded := LoadConfig(rd)
	if loaded.KVM.CPU != 12 || loaded.KVM.MemGB != 24 || loaded.KVM.DiskGB != 300 {
		t.Errorf("回读配置丢失: %+v", loaded.KVM)
	}
	if loaded.TierCPU != DefTierCPU {
		t.Errorf("未提供的字段应回退默认: %+v", loaded)
	}
	// 无配置 → 全默认
	loaded = LoadConfig(fakeReader{})
	if loaded.KVM.CPU != 8 || loaded.LXC.MemGB != 6 {
		t.Errorf("无配置应回退默认: %+v", loaded)
	}
}