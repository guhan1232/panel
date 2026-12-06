// quota.go —— 单台上限、预留与可分配内存（docs/Virtualization-Plan.md §6.10）。
// 「一半」只管住了单台，没管住总和：预留 = 基础预留 + 每个已装入口的固定开销。
// CPU 与磁盘允许超分（页面提示）；虚拟机内存是实占的，容器内存只是上限。
package virt

import (
	"fmt"
	"math"
)

// MaxSpec 单台实例的规格上限（§3.1 规则 4：本机配置的一半，CPU、内存、磁盘都是）。
// 磁盘按存储分区总容量的一半（§3.2：剩余空间会随别的实例占用而缩水，不作为上限口径）。
type MaxSpec struct {
	CPU    int     `json:"cpu"`
	MemGB  float64 `json:"mem_gb"`
	DiskGB float64 `json:"disk_gb"`
}

// MaxInstance 计算单台上限（不可调整，§6.12）。
func MaxInstance(in HostInfo) MaxSpec {
	return MaxSpec{
		CPU:    in.CPU / 2,
		MemGB:  math.Floor(in.MemTotalGB) / 2,
		DiskGB: math.Floor(in.DiskTotalGB) / 2,
	}
}

// BaseReserve 基础预留：max(固定部分, 总内存的 10%)，向上取整到整 GB（§12 第 7 条）。
// 覆盖系统、面板、面板托管的常规服务与 Docker 守护进程本身。
// 固定部分默认 4G（下限 2G，§6.12）。
func BaseReserve(memGB float64, fixedGB float64) float64 {
	if fixedGB < DefBaseReserveMin {
		fixedGB = DefBaseReserveMin
	}
	if memGB <= 0 {
		return fixedGB
	}
	pct := math.Ceil(memGB * 0.1)
	if pct < fixedGB {
		pct = fixedGB
	}
	return pct
}

// OverheadOf 入口固定开销（估算值，真机实测后可调，§9 R15）：libvirt 0.5G，lxc 0.25G，Incus 1G。
func OverheadOf(kind string, cfg *Config) float64 {
	if v, ok := cfg.Overhead[kind]; ok && v >= 0 {
		return v
	}
	return DefOverhead[kind]
}

// TotalOverhead 已装入口的固定开销之和。
func TotalOverhead(kinds []string, cfg *Config) float64 {
	sum := 0.0
	for _, k := range kinds {
		sum += OverheadOf(k, cfg)
	}
	return sum
}

// AllocableMem 可分配内存 = 总内存 − 基础预留 − 入口固定开销。
// 保留精确值（入口开销有 0.25G 粒度，不额外取整）。
func AllocableMem(memGB float64, installed []string, cfg *Config) float64 {
	r := memGB - BaseReserve(memGB, cfg.BaseReserveGB) - TotalOverhead(installed, cfg)
	return math.Max(0, r)
}

// InstallOverheadCheck 从第二个入口起（§6.10）：装上之后预留之外至少还要剩 2G 可分配，
// 否则拒绝安装。返回通过与否与所差 GB 数（用于提示「差多少」）。
// 第一个入口不做这条检查（门槛已经管住了）。
func InstallOverheadCheck(memGB float64, installed []string, newKind string, cfg *Config) (ok bool, shortGB float64) {
	if len(installed) == 0 {
		return true, 0
	}
	kinds := append(append([]string{}, installed...), newKind)
	alloc := AllocableMem(memGB, kinds, cfg)
	if alloc >= MinAllocAfterInstall {
		return true, 0
	}
	return false, MinAllocAfterInstall - alloc
}

// VMStartCheck 启动虚拟机时（§6.10）：KVM 和 Incus 虚拟机的内存是实占的，
// 运行中虚拟机的内存之和超过可分配部分就拒绝启动。
func VMStartCheck(runningVMMemGB, newMemGB, allocableGB float64) (ok bool, shortGB float64) {
	if runningVMMemGB+newMemGB <= allocableGB {
		return true, 0
	}
	return false, runningVMMemGB + newMemGB - allocableGB
}

// SpecCheck 实例规格是否超出单台上限（§8.3 不变量：任何实例的规格都不超过宿主机的一半）。
// 返回超出项说明；空串即通过。
func SpecCheck(spec Spec, max MaxSpec) string {
	over := ""
	if spec.VCPU > max.CPU {
		over = fmt.Sprintf("CPU %d 核超出单台上限 %d 核", spec.VCPU, max.CPU)
	} else if float64(spec.MemoryMB)/1024 > max.MemGB+1e-9 {
		over = fmt.Sprintf("内存 %.1fG 超出单台上限 %.1fG", float64(spec.MemoryMB)/1024, max.MemGB)
	} else if float64(spec.DiskGB) > max.DiskGB+1e-9 {
		over = fmt.Sprintf("磁盘 %dG 超出单台上限 %.1fG", spec.DiskGB, max.DiskGB)
	}
	return over
}