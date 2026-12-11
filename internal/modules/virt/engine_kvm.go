// engine_kvm.go —— KVM 引擎：包装 libvirt 命令行（virsh / virt-install / qemu-img）。
// 浏览器图形控制台成熟（VNC 配 noVNC）、能做 ISO 安装（含 Windows，§4.2）。
// 命令行拿不到事件，状态要轮询（§6.11）；调 virsh 显式带 -c qemu:///system（§10）；
// virt-install 加 --noautoconsole 立即返回，不让安装过程成为面板的常驻子进程。
package virt

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"cnb.cool/hanyuxin/panel/internal/execx"
)

// kvmEngine KVM 引擎实现。
type kvmEngine struct{ m *Module }

func (e *kvmEngine) Kind() string { return engineKVM }

func (e *kvmEngine) Capabilities() Caps {
	return Caps{
		Container: false, VM: true,
		GraphConsole: true, SerialConsole: true, PortForward: false,
		OSList: []string{"Debian", "Ubuntu", "RHEL 系", "Windows"},
	}
}

// kvmVersion 探测 virsh 版本。
func kvmVersion() string {
	out, _, err := execx.Run("virt:kvm", 10*time.Second, "virsh", "--version")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// kvmInstalled 二进制可用性。
func kvmInstalled() bool {
	_, _, err := execx.Run("virt:kvm", 10*time.Second, "virsh", "--version")
	return err == nil
}

// Check 组装检测报告。
func (e *kvmEngine) Check() (EngineReport, error) {
	return e.m.buildReport(e), nil
}

// virshRun 带 -c qemu:///system 的 virsh 调用（§10：不依赖环境变量）。
func virshRun(ctx context.Context, caller string, args ...string) (string, error) {
	full := append([]string{"-c", "qemu:///system"}, args...)
	out, _, err := execx.RunContext(ctx, caller, "virsh", full...)
	return out, err
}

// Install 安装 libvirt / qemu 工具链（各发行版自带包，走软件商店同款 apt/dnf 链路）。
func (e *kvmEngine) Install(ctx context.Context, t *Task) error {
	t.setStep("安装 KVM / libvirt 软件包", 10)
	osID, _, _ := readOsRelease()
	var pkgs string
	switch osID {
	case "debian", "ubuntu":
		pkgs = "qemu-kvm libvirt-daemon-system libvirt-clients virtinst genisoimage"
	default:
		// RHEL 系（centos/rocky/almalinux/fedora...）
		pkgs = "qemu-kvm libvirt virt-install genisoimage"
	}
	mgr := "apt-get"
	if osID != "debian" && osID != "ubuntu" {
		mgr = "dnf"
		if _, _, err := execx.Run("virt:kvm-install", 5*time.Second, "dnf", "--version"); err != nil {
			mgr = "yum"
		}
	}
	if mgr == "apt-get" {
		if _, _, err := execx.RunContext(ctx, "virt:kvm-install", "/bin/bash", "-c",
			"DEBIAN_FRONTEND=noninteractive apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq "+pkgs); err != nil {
			return fmt.Errorf("apt 安装 %s 失败: %w", pkgs, err)
		}
	} else {
		if _, _, err := execx.RunContext(ctx, "virt:kvm-install", "/bin/bash", "-c",
			mgr+" install -y "+pkgs); err != nil {
			return fmt.Errorf("%s 安装 %s 失败: %w", mgr, pkgs, err)
		}
	}
	t.logf("软件包安装完成")
	t.setStep("启动 libvirtd 服务", 55)
	if _, _, err := execx.RunContext(ctx, "virt:kvm-install", "systemctl", "enable", "--now", "libvirtd"); err != nil {
		return fmt.Errorf("启动 libvirtd 失败: %w", err)
	}
	// 启动默认 NAT 网络（192.168.122.0/24），已存在则忽略
	t.setStep("启动默认 NAT 网络", 70)
	if out, err := virshRun(ctx, "virt:kvm-install", "net-start", "default"); err == nil && strings.TrimSpace(out) != "" {
		t.logf("默认 NAT 网络: %s", strings.TrimSpace(out))
	} else if err != nil {
		t.logf("默认网络启动（已存在或失败，继续）: %v", err)
	}
	_, _, _ = execx.RunContext(ctx, "virt:kvm-install", "virsh", "-c", "qemu:///system", "net-autostart", "default")
	t.setStep("验证安装", 90)
	ver := kvmVersion()
	if ver == "" {
		return fmt.Errorf("libvirt 安装后版本探测失败")
	}
	t.logf("libvirt 版本: %s", ver)
	return e.m.markEngineState(engineKVM, EngineInstalled, ver)
}

// Uninstall 卸载（调用前 Module 已确认无实例）。
func (e *kvmEngine) Uninstall(ctx context.Context, t *Task) error {
	t.setStep("停止并卸载 libvirt", 20)
	osID, _, _ := readOsRelease()
	script := "systemctl stop libvirtd || true; "
	if osID == "debian" || osID == "ubuntu" {
		script += "DEBIAN_FRONTEND=noninteractive apt-get remove -y -qq qemu-kvm libvirt-daemon-system libvirt-clients virtinst genisoimage"
	} else {
		script += "dnf remove -y qemu-kvm libvirt virt-install genisoimage"
	}
	if _, _, err := execx.RunContext(ctx, "virt:kvm-uninstall", "/bin/bash", "-c", script); err != nil {
		return fmt.Errorf("卸载失败: %w", err)
	}
	return e.m.markEngineState(engineKVM, EngineNotInstalled, "")
}

// kvmDisks 实例磁盘目录。
func (e *kvmEngine) disksDir() string { return e.m.StorageDir() + "/kvm" }

// seedDir cloud-init 种子盘目录。
func (e *kvmEngine) seedDir() string { return e.m.StorageDir() + "/seed" }

// xmlSourceFileRe 从 dumpxml 提取磁盘文件路径。
var xmlSourceFileRe = regexp.MustCompile(`<source file='([^']+)'`)

// List 从引擎同步实例：virsh list --all --name + 逐个 dominfo。
func (e *kvmEngine) List(ctx context.Context) ([]Instance, error) {
	out, err := virshRun(ctx, "virt:kvm", "list", "--all", "--name")
	if err != nil {
		return nil, fmt.Errorf("virsh list 失败（libvirtd 未运行？）: %w", err)
	}
	names := []string{}
	for _, ln := range strings.Split(out, "\n") {
		if n := strings.TrimSpace(ln); n != "" {
			names = append(names, n)
		}
	}
	instances := make([]Instance, 0, len(names))
	for _, n := range names {
		if !nameValid(n) {
			continue
		}
		inst := Instance{Engine: engineKVM, Type: TypeVM, Name: n, Status: InstStopped}
		if info, err := virshRun(ctx, "virt:kvm", "dominfo", n); err == nil {
			for _, ln := range strings.Split(info, "\n") {
				k, v, ok := splitKv(ln)
				if !ok {
					continue
				}
				switch k {
				case "UUID":
					inst.UUID = v
				case "State":
					inst.Status = kvmStatusMap(v)
				case "CPU(s)":
					inst.VCPU, _ = strconv.Atoi(v)
				case "Max memory":
					if f := strings.Fields(v); len(f) == 2 && f[1] == "KiB" {
						if n, err := strconv.Atoi(f[0]); err == nil {
							inst.MemoryMB = n >> 10
						}
					}
				}
			}
		}
		// 磁盘大小：从 dumpxml 拿根盘文件，qemu-img info 拿虚拟大小
		if xml, err := virshRun(ctx, "virt:kvm", "dumpxml", n); err == nil {
			if m := xmlSourceFileRe.FindStringSubmatch(xml); m != nil {
				if data, _, err := execx.Run("virt:kvm", 10*time.Second, "qemu-img", "info", "--output=json", m[1]); err == nil {
					if vs := regexp.MustCompile(`"virtual-size":\s*(\d+)`).FindStringSubmatch(data); vs != nil {
						if n, err := strconv.ParseInt(vs[1], 10, 64); err == nil {
							inst.DiskGB = int(n >> 30)
						}
					}
				}
			}
		}
		instances = append(instances, inst)
	}
	return instances, nil
}

// kvmStatusMap 状态归一。
func kvmStatusMap(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "running":
		return InstRunning
	case "shut off":
		return InstStopped
	case "paused":
		return InstPaused
	default:
		return InstOther
	}
}

// buildCloudInitSeed 生成 cloud-init 种子 ISO（user-data + meta-data → genisoimage）。
// 云镜像配合 cloud-init 注入账号与 SSH 公钥后直接可用，不用装系统（§2 术语）。
func buildCloudInitSeed(ctx context.Context, name, user, password, sshKeys, seedISO string) error {
	dir := filepath.Dir(seedISO)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if user == "" {
		user = "debian"
	}
	if password == "" {
		password = generatePseudoPassword(name)
	}
	userData := cloudConfig(name, user, password, sshKeys)
	metaData := fmt.Sprintf("instance-id: iid-%s\nlocal-hostname: %s\n", name, name)
	ud, md := filepath.Join(dir, name+"-user-data"), filepath.Join(dir, name+"-meta-data")
	if err := os.WriteFile(ud, []byte(userData), 0o600); err != nil {
		return err
	}
	defer os.Remove(ud)
	if err := os.WriteFile(md, []byte(metaData), 0o600); err != nil {
		return err
	}
	defer os.Remove(md)
	// genisoimage 优先，缺失时回退 xorriso（同为 mkisofs 兼容入口）
	tool := "genisoimage"
	if _, _, err := execx.Run("virt:kvm", 5*time.Second, tool, "--version"); err != nil {
		tool = "xorriso"
	}
	args := []string{"-output", seedISO, "-volid", "cidata", "-joliet", "-rock", ud, md}
	if tool == "xorriso" {
		args = append([]string{"-as", "mkisofs"}, args...)
	}
	_, _, err := execx.RunContext(ctx, "virt:kvm", tool, args...)
	return err
}

// generatePseudoPassword 未指定密码时按实例名生成一个可用的随机口令。
func generatePseudoPassword(name string) string {
	out, _, err := execx.Run("virt:kvm", 5*time.Second, "openssl", "rand", "-base64", "15")
	if err != nil || strings.TrimSpace(out) == "" {
		return "hx" + fmt.Sprintf("%d", time.Now().UnixNano()%100000000)
	}
	return strings.TrimSpace(out)
}

// virtInstallArgs 组装 virt-install 参数（§6.6）。纯参数函数（hasUefi 由调用方探测）便于测试。
// Windows：安装器不带 virtio 驱动（看不到磁盘），换安装器自带的 sata（AHCI）磁盘与
// e1000 网卡；win11 / win2k25 微软硬性要求 UEFI + TPM 2.0，宿主不支持时显式报错。
// Linux：维持 virtio + osinfo 自动检测。
func virtInstallArgs(spec Spec, disk, cdromISO, seedISO string, hasUefi bool) ([]string, error) {
	diskBus, nicModel, osVariant := "virtio", "virtio", "detect=on,name=generic"
	var extra []string
	if isWindows(spec.GuestOS) {
		v, err := winVariantOf(spec.GuestOS)
		if err != nil {
			return nil, err
		}
		diskBus, nicModel, osVariant = "sata", "e1000", v
		if winUEFIVariants[v] {
			if !hasUefi {
				return nil, fmt.Errorf("该 Windows 版本需要 UEFI 固件与 TPM 2.0：请先在宿主机安装 ovmf 和 osinfo-db 软件包再创建")
			}
			extra = append(extra, "--boot", "uefi", "--tpm", "emulator,version=2.0")
		}
	}
	args := []string{
		"--connect", "qemu:///system",
		"--name", spec.Name,
		"--memory", strconv.Itoa(spec.MemoryMB),
		"--vcpus", strconv.Itoa(spec.VCPU),
		// 系统盘只定义一次（旧版 ISO 分支把同一文件定义了两次，已修正）
		"--disk", "path=" + disk + ",format=qcow2,bus=" + diskBus,
		"--os-variant", osVariant,
		// RUN-14：VNC 显式仅回环监听（§6.7 不设密码的不变量）——不依赖宿主
		// libvirt 默认配置，避免不可用或非预期对外监听。
		"--graphics", "vnc,listen=127.0.0.1",
		"--noautoconsole",
	}
	args = append(args, extra...)
	// 网络：默认 NAT（libvirt default），可选宿主机已有网桥，或 macvtap
	switch {
	case spec.Bridge != "":
		if !bridgeNameValid(spec.Bridge) {
			return nil, fmt.Errorf("网桥名非法")
		}
		args = append(args, "--network", "bridge="+spec.Bridge+",model="+nicModel)
	case spec.Macvtap != "":
		if !bridgeNameValid(spec.Macvtap) {
			return nil, fmt.Errorf("网卡名非法")
		}
		args = append(args, "--network", "direct,"+spec.Macvtap+",macvtap")
	default:
		args = append(args, "--network", "network=default,model="+nicModel)
	}
	if cdromISO != "" {
		args = append(args, "--cdrom", cdromISO) // ISO 安装：virt-install 默认先引导光驱
	}
	if seedISO != "" {
		args = append(args, "--disk", seedISO+",device=cdrom", "--import") // 云镜像导入 + cloud-init 种子盘
	}
	return args, nil
}

// uefiSupported 宿主 UEFI 引导支持探测：osinfo-db（--boot uefi 固件自动选择依赖）
// 与 OVMF 固件文件缺一不可。
func uefiSupported() bool {
	dbOK := false
	for _, db := range []string{"/usr/share/osinfo/db", "/usr/share/libosinfo/db"} {
		if st, err := os.Stat(db); err == nil && st.IsDir() {
			dbOK = true
			break
		}
	}
	if !dbOK {
		return false
	}
	for _, fw := range []string{
		"/usr/share/OVMF/OVMF_CODE_4M.secboot.fd", "/usr/share/OVMF/OVMF_CODE.secboot.fd",
		"/usr/share/OVMF/OVMF_CODE_4M.fd", "/usr/share/OVMF/OVMF_CODE.fd",
		"/usr/share/edk2/ovmf/OVMF_CODE.secboot.fd", "/usr/share/edk2/ovmf/OVMF_CODE.fd",
		"/usr/share/edk2-ovmf/x64/OVMF_CODE.fd", "/usr/share/qemu/OVMF_CODE.fd",
	} {
		if _, err := os.Stat(fw); err == nil {
			return true
		}
	}
	return false
}

// Create 创建虚拟机（§6.6）：
//   - 云镜像：qemu-img 建磁盘；生成 cloud-init 种子盘注入账号；virt-install --import（不需要 ISO 和 VNC）
//   - ISO：virt-install --cdrom，从 VNC 控制台装系统（Windows 走这条路，见 virtInstallArgs）
func (e *kvmEngine) Create(ctx context.Context, spec Spec, t *Task) (Instance, error) {
	if !nameValid(spec.Name) {
		return Instance{}, fmt.Errorf("实例名需为 2-64 位小写字母/数字，可含 -_.，以字母或数字开头")
	}
	if err := os.MkdirAll(e.disksDir(), 0o755); err != nil {
		return Instance{}, err
	}
	disk := filepath.Join(e.disksDir(), spec.Name+".qcow2")
	// RUN-02：磁盘预占（O_EXCL 原子防并发同名创建），已存在即拒绝——保盘删除后
	// 同名重建、双并发创建都不会覆盖已有 qcow2（数据丢失）；预占文件为空壳，
	// qemu-img create 随后正常覆盖写。现有磁盘只能显式接管：确认可废弃后手动
	// 删除该文件再重建，发布绝不覆盖未知文件。
	if lock, lerr := os.OpenFile(disk, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); os.IsExist(lerr) {
		return Instance{}, fmt.Errorf("磁盘文件已存在: %s——同名实例可能正在创建或保盘删除后重建；面板不会覆盖它，请更换实例名，或先确认旧磁盘可废弃后手动删除该文件再重建", disk)
	} else if lerr != nil {
		return Instance{}, lerr
	} else {
		_ = lock.Close()
	}
	diskGB := spec.DiskGB
	if diskGB <= 0 {
		diskGB = 20
	}
	t.setStep("创建磁盘（qcow2，薄分配）", 10)
	if _, _, err := execx.RunContext(ctx, "virt:kvm", "qemu-img", "create", "-f", "qcow2", disk, fmt.Sprintf("%dG", diskGB)); err != nil {
		return Instance{}, fmt.Errorf("创建磁盘失败: %w", err)
	}
	t.setStep("组装 virt-install 参数", 30)
	var cdromISO, seedISO string
	switch spec.Mode {
	case "iso":
		isoPath := filepath.Join(e.m.imagesDir(), safeImageName(spec.Image))
		if st, err := os.Stat(isoPath); err != nil || st.IsDir() {
			return Instance{}, fmt.Errorf("ISO 镜像不存在: %s", spec.Image)
		}
		t.logf("ISO 安装: %s（从 VNC 控制台继续安装系统）", spec.Image)
		cdromISO = isoPath
	default: // cloud
		cloudPath := filepath.Join(e.m.imagesDir(), safeImageName(spec.Image))
		if st, err := os.Stat(cloudPath); err != nil || st.IsDir() {
			return Instance{}, fmt.Errorf("云镜像不存在: %s（请先在镜像页下载或上传）", spec.Image)
		}
		t.setStep("生成 cloud-init 种子盘", 40)
		if err := os.MkdirAll(e.seedDir(), 0o755); err != nil {
			return Instance{}, err
		}
		seed := filepath.Join(e.seedDir(), spec.Name+"-seed.iso")
		if err := buildCloudInitSeed(ctx, spec.Name, spec.User, spec.Password, spec.SSHPubKeys, seed); err != nil {
			return Instance{}, fmt.Errorf("生成 cloud-init 种子盘失败: %w", err)
		}
		t.setStep("导入云镜像", 55)
		// 云镜像复制为实例磁盘（避免 overlay 依赖镜像文件的路径问题），再 --import
		if _, _, err := execx.RunContext(ctx, "virt:kvm", "qemu-img", "convert", "-O", "qcow2", cloudPath, disk); err != nil {
			return Instance{}, fmt.Errorf("云镜像转换失败: %w", err)
		}
		seedISO = seed
	}
	args, aerr := virtInstallArgs(spec, disk, cdromISO, seedISO, uefiSupported())
	if aerr != nil {
		return Instance{}, aerr
	}
	t.setStep("启动安装（virt-install）", 70)
	if _, _, err := execx.RunContext(ctx, "virt:kvm", "virt-install", args...); err != nil {
		// os-variant generic 在老版本 osinfo-db 上可能不支持：去掉该参数重试一次
		retry := make([]string, 0, len(args))
		for i := 0; i < len(args); i++ {
			if args[i] == "--os-variant" {
				i++ // 跳过值
				continue
			}
			retry = append(retry, args[i])
		}
		if _, _, err2 := execx.RunContext(ctx, "virt:kvm", "virt-install", retry...); err2 != nil {
			return Instance{}, fmt.Errorf("virt-install 失败: %w", err)
		}
	}
	t.setStep("完成", 95)
	return Instance{
		Engine: engineKVM, Type: TypeVM, Name: spec.Name, UUID: "",
		VCPU: spec.VCPU, MemoryMB: spec.MemoryMB, DiskGB: diskGB,
		Status: InstRunning, OS: spec.Image,
	}, nil
}

// Power 电源操作：start | stop（shutdown，优雅） | restart | force-stop（destroy）。
func (e *kvmEngine) Power(ctx context.Context, name, action string) error {
	if !nameValid(name) {
		return fmt.Errorf("实例名非法")
	}
	switch action {
	case "start":
		_, err := virshRun(ctx, "virt:kvm", "start", name)
		return err
	case "stop":
		_, err := virshRun(ctx, "virt:kvm", "shutdown", name)
		return err
	case "force-stop":
		_, err := virshRun(ctx, "virt:kvm", "destroy", name)
		return err
	case "restart":
		_, err := virshRun(ctx, "virt:kvm", "reboot", name)
		return err
	default:
		return fmt.Errorf("不支持的操作: %s", action)
	}
}

// Remove 删除虚拟机：运行中先 destroy，undefine（含 NVRAM），可选删除磁盘文件。
func (e *kvmEngine) Remove(ctx context.Context, name string, disks bool) error {
	if !nameValid(name) {
		return fmt.Errorf("实例名非法")
	}
	_, _ = virshRun(ctx, "virt:kvm", "destroy", name)
	// 找出磁盘文件（undefine 前查 dumpxml）
	paths := []string{}
	if xml, err := virshRun(ctx, "virt:kvm", "dumpxml", name); err == nil {
		for _, m := range xmlSourceFileRe.FindAllStringSubmatch(xml, -1) {
			if strings.HasPrefix(m[1], e.disksDir()) {
				paths = append(paths, m[1])
			}
		}
	}
	if _, err := virshRun(ctx, "virt:kvm", "undefine", name, "--nvram"); err != nil {
		// 老版本 libvirt 不支持 --nvram：重试一次
		if _, err2 := virshRun(ctx, "virt:kvm", "undefine", name); err2 != nil {
			return fmt.Errorf("undefine 失败: %w", err)
		}
	}

	seed := filepath.Join(e.seedDir(), name+"-seed.iso")
	_ = os.Remove(seed)
	if disks {
		for _, p := range paths {
			_ = os.Remove(p)
		}
		_ = os.Remove(filepath.Join(e.disksDir(), name+".qcow2"))
	}
	return nil
}

// ConsoleTarget 串口文本控制台：virsh console（云镜像的 cloud-init 默认带 ttyS0）。
func (e *kvmEngine) ConsoleTarget(name string) (Target, error) {
	if !nameValid(name) {
		return Target{}, fmt.Errorf("实例名非法")
	}
	return Target{Kind: "pty", Cmd: []string{"virsh", "-c", "qemu:///system", "console", name}}, nil
}

// Metrics 基本指标（dominfo；命令行拿不到事件，指标是快照）。
func (e *kvmEngine) Metrics(ctx context.Context, name string) (map[string]any, error) {
	if !nameValid(name) {
		return nil, fmt.Errorf("实例名非法")
	}
	info, err := virshRun(ctx, "virt:kvm", "dominfo", name)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, ln := range strings.Split(info, "\n") {
		k, v, ok := splitKv(ln)
		if !ok {
			continue
		}
		switch k {
		case "State":
			out["status"] = kvmStatusMap(v)
		case "CPU(s)":
			out["vcpu"], _ = strconv.Atoi(v)
		case "Used memory":
			if f := strings.Fields(v); len(f) == 2 && f[1] == "KiB" {
				if n, err := strconv.Atoi(f[0]); err == nil {
					out["memory_mb"] = n >> 10
				}
			}
		}
	}
	return out, nil
}

// SetForward KVM 端口转发放 P4（要写 DNAT 规则、会动防火墙，§12 第 8 条）。
func (e *kvmEngine) SetForward(ctx context.Context, name string, f ForwardSpec, remove bool) error {
	return fmt.Errorf("KVM 入口的端口转发在后续版本提供（当前仅 Incus 入口支持）")
}

// Resize 调整规格：virsh setmaxmem / setvcpus --config（重启虚拟机后生效）。
// RUN-13：setmaxmem/setmem 默认单位是 KiB——裸数字传 MB 值会把 2GiB 设成 2MiB，
// 必须显式换算 MB→KiB；CPU 命令为 setvcpus（setvcpu 不是有效 virsh 命令）。
func (e *kvmEngine) Resize(ctx context.Context, name string, spec Spec) error {
	if !nameValid(name) {
		return fmt.Errorf("实例名非法")
	}
	if spec.MemoryMB > 0 {
		kib := strconv.Itoa(spec.MemoryMB * 1024)
		if _, err := virshRun(ctx, "virt:kvm", "setmaxmem", name, kib, "--config"); err != nil {
			return err
		}
		if _, err := virshRun(ctx, "virt:kvm", "setmem", name, kib, "--config"); err != nil {
			return err
		}
	}
	if spec.VCPU > 0 {
		if _, err := virshRun(ctx, "virt:kvm", "setvcpus", name, strconv.Itoa(spec.VCPU), "--config"); err != nil {
			return err
		}
	}
	return nil
}

// parseDomblklistCdrom 从 virsh domblklist --details 输出找 cdrom 设备的 target 列。
// 列结构固定：Type Device Target Source；Device 列为 cdrom 的行取 Target。
func parseDomblklistCdrom(out string) []string {
	targets := []string{}
	for i, ln := range strings.Split(out, "\n") {
		if i < 2 { // 前两行：表头 + 分隔线
			continue
		}
		f := strings.Fields(ln)
		if len(f) >= 3 && f[1] == "cdrom" {
			targets = append(targets, f[2])
		}
	}
	return targets
}

// kvmEjectISO 弹出 KVM 虚拟机光驱里的 ISO（Windows 安装完成后弹出安装盘，
// 重启不再进安装器）。运行中与停止状态均可执行。
func (m *Module) kvmEjectISO(ctx context.Context, name string) error {
	if !nameValid(name) {
		return fmt.Errorf("实例名非法")
	}
	out, err := virshRun(ctx, "virt:kvm", "domblklist", name, "--details")
	if err != nil {
		return fmt.Errorf("查询块设备失败: %w", err)
	}
	targets := parseDomblklistCdrom(out)
	if len(targets) == 0 {
		return fmt.Errorf("该虚拟机没有挂载的 ISO（光驱为空）")
	}
	for _, tg := range targets {
		if _, err := virshRun(ctx, "virt:kvm", "change-media", name, tg, "--eject"); err != nil {
			return fmt.Errorf("弹出 %s 失败: %w", tg, err)
		}
	}
	return nil
}
