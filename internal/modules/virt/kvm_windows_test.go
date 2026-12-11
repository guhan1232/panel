// kvm_windows_test.go —— Windows 单独安装路径：
// ① 安装器不带 virtio 驱动（看不到磁盘），设备必须换 sata/e1000；② win11/win2k25
// 微软硬性要求 UEFI+TPM；③ guest_os 白名单挡注入；④ ISO 分支旧版把系统盘定义了两次
// （virt-install 会生成两个盘设备），重构后必须单次定义；⑤ 弹光驱的 domblklist 解析。
package virt

import (
	"strings"
	"testing"
)

func specFor(name, guestOS, mode string) Spec {
	return Spec{Name: name, Type: TypeVM, VCPU: 2, MemoryMB: 2048, DiskGB: 40, Mode: mode, GuestOS: guestOS}
}

func indexOf(args []string, flag string) int {
	for i, a := range args {
		if a == flag {
			return i
		}
	}
	return -1
}

func TestVirtInstallArgsLinuxRegression(t *testing.T) {
	args, err := virtInstallArgs(specFor("web1", "", "cloud"), "/d/web1.qcow2", "", "/d/seed.iso", true)
	if err != nil {
		t.Fatalf("Linux 默认不应报错: %v", err)
	}
	i := indexOf(args, "--disk")
	if i < 0 || !strings.Contains(args[i+1], "bus=virtio") {
		t.Fatalf("Linux 磁盘应为 virtio: %v", args)
	}
	if i := indexOf(args, "--os-variant"); i < 0 || args[i+1] != "detect=on,name=generic" {
		t.Fatalf("Linux 应保留 osinfo 自动检测: %v", args)
	}

	// cloud 模式：系统盘 + 种子盘两次 --disk，且带 --import
	n := strings.Count(strings.Join(args, "\n"), "--disk")
	if n != 2 {
		t.Fatalf("cloud 模式应有 2 次 --disk（系统盘+种子盘），实际 %d: %v", n, args)
	}
	if indexOf(args, "--import") < 0 {
		t.Fatalf("cloud 模式缺 --import: %v", args)
	}
}

func TestVirtInstallArgsWin10(t *testing.T) {
	args, err := virtInstallArgs(specFor("win10vm", "win10", "iso"), "/d/win.qcow2", "/i/win10.iso", "", false)
	if err != nil {
		t.Fatalf("win10 不应报错: %v", err)
	}
	i := indexOf(args, "--disk")
	if i < 0 || !strings.Contains(args[i+1], "bus=sata") {
		t.Fatalf("Windows 磁盘应为 sata（安装器无 virtio 驱动）: %v", args)
	}
	if n := indexOf(args, "--network"); n < 0 || !strings.Contains(args[n+1], "model=e1000") {
		t.Fatalf("Windows 网卡应为 e1000: %v", args)
	}
	if o := indexOf(args, "--os-variant"); o < 0 || args[o+1] != "win10" {
		t.Fatalf("os-variant 应为 win10: %v", args)
	}
	// ISO 模式：系统盘只定义一次 + --cdrom（旧版重复定义同一文件）
	if c := strings.Count(strings.Join(args, "\n"), "--disk"); c != 1 {
		t.Fatalf("ISO 模式系统盘只能定义一次，实际 %d: %v", c, args)
	}
	if c := indexOf(args, "--cdrom"); c < 0 || args[c+1] != "/i/win10.iso" {
		t.Fatalf("缺 --cdrom: %v", args)
	}
	// win10 走 BIOS：无 --boot uefi / --tpm
	if indexOf(args, "--boot") >= 0 || indexOf(args, "--tpm") >= 0 {
		t.Fatalf("win10 不应带 UEFI/TPM: %v", args)
	}
}

func TestVirtInstallArgsWin11UEFI(t *testing.T) {
	args, err := virtInstallArgs(specFor("win11vm", "win11", "iso"), "/d/win.qcow2", "/i/win11.iso", "", true)
	if err != nil {
		t.Fatalf("win11 有 UEFI 支持时不应报错: %v", err)
	}
	if b := indexOf(args, "--boot"); b < 0 || args[b+1] != "uefi" {
		t.Fatalf("win11 必须带 --boot uefi: %v", args)
	}
	if p := indexOf(args, "--tpm"); p < 0 || args[p+1] != "emulator,version=2.0" {
		t.Fatalf("win11 必须带 TPM 2.0: %v", args)
	}
	// 宿主无 OVMF/osinfo 时显式报错（而不是装到一半失败）
	if _, err := virtInstallArgs(specFor("win11vm", "win11", "iso"), "/d/win.qcow2", "/i/win11.iso", "", false); err == nil {
		t.Fatal("win11 无 UEFI 支持应显式报错")
	}
}

func TestVirtInstallArgsWinInvalid(t *testing.T) {
	if _, err := virtInstallArgs(specFor("x", "win8", "iso"), "/d/x.qcow2", "/i/x.iso", "", false); err == nil {
		t.Fatal("白名单外版本应报错")
	}
	if _, err := virtInstallArgs(specFor("x", "winvista", "iso"), "/d/x.qcow2", "/i/x.iso", "", false); err == nil {
		t.Fatal("win 前缀但非白名单应报错")
	}
}

func TestWinVariantOf(t *testing.T) {
	for _, v := range []string{"win10", "win11", "win2k19", "win2k22", "win2k25", " Win11 "} {
		g, err := winVariantOf(v)
		if err != nil || !winVariants[g] {
			t.Fatalf("%s 应合法: %s %v", v, g, err)
		}
	}
	if _, err := winVariantOf("win7"); err == nil {
		t.Fatal("win7 应被拒绝")
	}
}

func TestParseDomblklistCdrom(t *testing.T) {
	out := " Type       Device     Target    Source\n" +
		"------------------------------------------------\n" +
		" file       cdrom      sda       /data/win11.iso\n" +
		" disk       disk       sdb       -\n" +
		" file       disk       vda       -\n"
	got := parseDomblklistCdrom(out)
	if len(got) != 1 || got[0] != "sda" {
		t.Fatalf("应只识别 cdrom 设备 sda: %v", got)
	}
	if got := parseDomblklistCdrom(" Type Device Target Source\n----\n disk disk vda -\n"); len(got) != 0 {
		t.Fatalf("无光驱应返回空: %v", got)
	}
}
