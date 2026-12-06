// gate_test.go —— 门槛、能力、同装分档的表驱动单测（docs/Virtualization-Plan.md §8.1）。
// 覆盖 §3.3 的四种机器 + 边界值（7 核/8 核、15G/16G、16 核 32G、24 核 48G）。
package virt

import (
	"testing"
)

// hostOf 构造检测输入。
func hostOf(cpu int, memGB, diskTotal, diskFree float64, osID string, osMajor int) HostInfo {
	return HostInfo{
		CPU: cpu, MemTotalGB: memGB,
		DiskTotalGB: diskTotal, DiskFreeGB: diskFree,
		OsID: osID, OsMajor: osMajor,
		KvmDev: true, UserNS: true, CgroupMounted: true, Subuid: true,
	}
}

// TestGatePassed 门槛逐项判定（含等于，§3.2）。
func TestGatePassed(t *testing.T) {
	cfg := DefaultConfig()
	thr := thresholdsOfCfg(cfg)
	cases := []struct {
		name   string
		host   HostInfo
		kind   string
		passed bool
	}{
		// 边界值：含等于
		{"KVM 8核16G200G 恰好达标", hostOf(8, 16, 500, 200, "debian", 12), engineKVM, true},
		{"KVM 7核16G200G 核数不足", hostOf(7, 16, 500, 200, "debian", 12), engineKVM, false},
		{"KVM 8核15.5G 内存不足", hostOf(8, 15.5, 500, 200, "debian", 12), engineKVM, false},
		{"KVM 8核16G199.9G 剩余空间不足", hostOf(8, 16, 500, 199.9, "debian", 12), engineKVM, false},
		{"LXC 8核6G100G 恰好达标", hostOf(8, 6, 200, 100, "debian", 12), engineLXC, true},
		{"LXC 7核6G100G 核数不足", hostOf(7, 6, 200, 100, "debian", 12), engineLXC, false},
		{"LXC 8核5.9G 内存不足", hostOf(8, 5.9, 200, 100, "debian", 12), engineLXC, false},
		{"LXC 100G 用了 150G 不该通过（按剩余空间，§3.2）", hostOf(8, 6, 200, 99, "debian", 12), engineLXC, false},
		// Incus 安装入口按 LXC 门槛（§12 第 3 条）
		{"Incus 8核6G100G 按 LXC 门槛达标", hostOf(8, 6, 200, 100, "debian", 13), engineIncus, true},
		{"Incus 8核5G 按 LXC 门槛不达标", hostOf(8, 5, 200, 100, "debian", 13), engineIncus, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := gatePassed(engineGate(tc.host, thr[tc.kind])); got != tc.passed {
				t.Errorf("gatePassed(%s, %s) = %v, want %v", tc.kind, tc.host.OsID, got, tc.passed)
			}
		})
	}
}

// TestTierCount 同装分档（§6.3 公式与 §3.3 算例）。
func TestTierCount(t *testing.T) {
	cfg := DefaultConfig()
	thr := thresholdsOfCfg(cfg)
	cases := []struct {
		name string
		host HostInfo
		want int
	}{
		// §3.3 四种机器（磁盘口径为剩余空间达标）
		{"8核8G 云主机 → 1（结果为 0 但达 LXC 门槛记 1）", hostOf(8, 8, 200, 100, "debian", 12), 1},
		{"8核16G → 1", hostOf(8, 16, 500, 300, "debian", 12), 1},
		{"16核32G 裸金属 → 2（含等于）", hostOf(16, 32, 500, 400, "debian", 12), 2},
		{"24核48G 裸金属 → 3（含等于）", hostOf(24, 48, 1024, 900, "debian", 12), 3},
		// 边界与钳制
		{"16核31.9G 内存档不足 → 1", hostOf(16, 31.9, 500, 400, "debian", 12), 1},
		{"23核48G 核数档不足 → 2", hostOf(23, 48, 1024, 900, "debian", 12), 2},
		{"32核96G 超出钳到 3", hostOf(32, 96, 2048, 1800, "debian", 12), 3},
		{"4核4G 未达任何门槛 → 0", hostOf(4, 4, 100, 60, "debian", 12), 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TierCount(tc.host, thr[engineLXC], cfg); got != tc.want {
				t.Errorf("TierCount(cpu=%d, mem=%.1f) = %d, want %d", tc.host.CPU, tc.host.MemTotalGB, got, tc.want)
			}
		})
	}
}

// TestIncusDistroAllowed Incus 展示白名单（§4.3：Debian 13 起、Ubuntu 24.04 起，大于等于）。
func TestIncusDistroAllowed(t *testing.T) {
	cases := []struct {
		osID   string
		major  int
		want   bool
	}{
		{"debian", 12, false},
		{"debian", 13, true},
		{"debian", 14, true},
		{"ubuntu", 22, false},
		{"ubuntu", 24, true},
		{"ubuntu", 26, true},
		{"rocky", 9, false},
		{"centos", 9, false},
		{"", 0, false},
	}
	for _, tc := range cases {
		if got := incusDistroAllowed(tc.osID, tc.major); got != tc.want {
			t.Errorf("incusDistroAllowed(%s %d) = %v, want %v", tc.osID, tc.major, got, tc.want)
		}
	}
}

// TestMaxInstance 单台上限（§3.1 规则 4：配置的一半；奇数核与非整数 GB 向下取整）。
func TestMaxInstance(t *testing.T) {
	cases := []struct {
		name string
		host HostInfo
		cpu  int
		mem  float64
		disk float64
	}{
		{"8核8G100G", hostOf(8, 8, 100, 60, "debian", 12), 4, 4, 50},
		{"8核16G200G", hostOf(8, 16, 200, 100, "debian", 12), 4, 8, 100},
		{"16核32G500G", hostOf(16, 32, 500, 400, "debian", 12), 8, 16, 250},
		{"24核48G1024G", hostOf(24, 48, 1024, 900, "debian", 12), 12, 24, 512},
		{"奇数核 9核（非整数 GB 保留 0.5 粒度）", hostOf(9, 17, 333, 100, "debian", 12), 4, 8.5, 166.5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			max := MaxInstance(tc.host)
			if max.CPU != tc.cpu || max.MemGB != tc.mem || max.DiskGB != tc.disk {
				t.Errorf("MaxInstance = %+v, want cpu=%d mem=%.1f disk=%.1f", max, tc.cpu, tc.mem, tc.disk)
			}
		})
	}
}

// TestSpecCheck 规格超出单台上限的拒绝说明。
func TestSpecCheck(t *testing.T) {
	max := MaxInstance(hostOf(8, 16, 200, 100, "debian", 12)) // 4核 8G 100G
	if over := SpecCheck(Spec{VCPU: 4, MemoryMB: 8192, DiskGB: 100}, max); over != "" {
		t.Errorf("恰好一半应通过，得到: %s", over)
	}
	if over := SpecCheck(Spec{VCPU: 5, MemoryMB: 8192, DiskGB: 100}, max); over == "" {
		t.Error("CPU 超半应拒绝")
	}
	if over := SpecCheck(Spec{VCPU: 4, MemoryMB: 8193, DiskGB: 100}, max); over == "" {
		t.Error("内存超半应拒绝")
	}
	if over := SpecCheck(Spec{VCPU: 4, MemoryMB: 8192, DiskGB: 101}, max); over == "" {
		t.Error("磁盘超半应拒绝")
	}
}