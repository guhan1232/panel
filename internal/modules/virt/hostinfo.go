// hostinfo.go —— 宿主机信息采集（docs/Virtualization-Plan.md §6.3 检测输入）。
// 逻辑 CPU 数、总内存、存储目录所在分区的总容量与剩余空间、发行版 ID 与版本号、
// KVM 能力（/dev/kvm 可读写打开）、LXC 能力（用户命名空间 / cgroup / subuid）。
// 每次打开页面时重算并短缓存：云主机可以升配后重启，不能只在面板启动时算一次。
package virt

import (
	"os"
	"strconv"
	"strings"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
)

// HostInfo 宿主机检测输入。
type HostInfo struct {
	CPU           int     `json:"cpu"`            // 逻辑 CPU 数
	MemTotalGB    float64 `json:"mem_total_gb"`   // 总内存 GB
	DiskTotalGB   float64 `json:"disk_total_gb"`  // 存储目录所在分区总容量 GB
	DiskFreeGB    float64 `json:"disk_free_gb"`   // 存储目录所在分区剩余空间 GB
	OsID          string  `json:"os_id"`          // debian | ubuntu | rocky ...
	OsVer         string  `json:"os_ver"`         // 13 | 24.04 | 9.4 ...
	OsMajor       int     `json:"os_major"`       // 大版本号
	OsPretty      string  `json:"os_pretty"`      //PRETTY_NAME 展示用
	KvmDev        bool    `json:"kvm_dev"`        // /dev/kvm 可读写打开
	UserNS        bool    `json:"user_ns"`        // 用户命名空间可用
	CgroupMounted bool    `json:"cgroup_mounted"` // cgroup 已挂载
	Subuid        bool    `json:"subuid"`         // /etc/subuid 与 /etc/subgid 存在
}

// Collect 采集宿主机信息（只读；storageDir 决定磁盘口径）。
func Collect(storageDir string) HostInfo {
	var h HostInfo
	if n, err := cpu.Counts(true); err == nil && n > 0 {
		h.CPU = n
	}
	if vm, err := mem.VirtualMemory(); err == nil {
		h.MemTotalGB = float64(vm.Total) / (1 << 30)
	}
	if storageDir == "" {
		storageDir = "/var/lib"
	}
	if du, err := disk.Usage(storageDir); err == nil {
		h.DiskTotalGB = float64(du.Total) / (1 << 30)
		h.DiskFreeGB = float64(du.Free) / (1 << 30)
	}
	h.OsID, h.OsVer, h.OsPretty = readOsRelease()
	h.OsMajor = parseMajor(h.OsVer)
	h.KvmDev = kvmDeviceOK()
	h.UserNS = userNamespaceOK()
	h.CgroupMounted = cgroupMounted()
	h.Subuid = subuidPresent()
	return h
}

// readOsRelease 读取发行版标识（与 appstore.systemsource.osInfo 同源逻辑，此处独立实现避免跨模块依赖）。
func readOsRelease() (id, ver, pretty string) {
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return "", "", ""
	}
	for _, ln := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(ln, "ID=") {
			id = strings.Trim(strings.TrimPrefix(ln, "ID="), `"`)
		}
		if strings.HasPrefix(ln, "VERSION_ID=") {
			ver = strings.Trim(strings.TrimPrefix(ln, "VERSION_ID="), `"`)
		}
		if strings.HasPrefix(ln, "PRETTY_NAME=") {
			pretty = strings.Trim(strings.TrimPrefix(ln, "PRETTY_NAME="), `"`)
		}
	}
	return strings.ToLower(strings.TrimSpace(id)), strings.TrimSpace(ver), pretty
}

// parseMajor 大版本号：13 / 24.04 → 13 / 24。
func parseMajor(ver string) int {
	if i := strings.IndexByte(ver, '.'); i > 0 {
		ver = ver[:i]
	}
	n, _ := strconv.Atoi(ver)
	return n
}

// kvmDeviceOK KVM 能力：以读写方式打开 /dev/kvm（§附录自查命令：以设备能否打开为准）。
func kvmDeviceOK() bool {
	f, err := os.OpenFile("/dev/kvm", os.O_RDWR, 0)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// userNamespaceOK LXC 能力：用户命名空间可用（max_user_namespaces > 0）。
func userNamespaceOK() bool {
	data, err := os.ReadFile("/proc/sys/user/max_user_namespaces")
	if err != nil {
		return true // 内核太老没有此文件：按可用处理，由真机验证兜底
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	return err == nil && n > 0
}

// cgroupMounted LXC 能力：cgroup 已挂载（v2 统一层级或 v1 目录）。
func cgroupMounted() bool {
	st, err := os.Stat("/sys/fs/cgroup")
	return err == nil && st.IsDir()
}

// subuidPresent LXC 能力：/etc/subuid 与 /etc/subgid 存在（uid 映射）。
func subuidPresent() bool {
	_, e1 := os.Stat("/etc/subuid")
	_, e2 := os.Stat("/etc/subgid")
	return e1 == nil && e2 == nil
}