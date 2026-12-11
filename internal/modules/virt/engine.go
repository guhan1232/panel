// engine.go —— 引擎接口定义（docs/Virtualization-Plan.md §6.1）。
// 三个引擎各自实现，页面和 API 只面对这个接口。
package virt

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// 引擎状态（VirtEngine.state）。
const (
	EngineNotInstalled = "not_installed"
	EngineInstalling   = "installing"
	EngineInstalled    = "installed"
	EngineFailed       = "failed"
)

// 实例类型与状态。
const (
	TypeContainer = "container"
	TypeVM        = "vm"

	InstRunning = "running"
	InstStopped = "stopped"
	InstPaused  = "paused"
	InstOther   = "other" // 挂起、崩溃退出等
	InstUnknown = "unknown"
)

// Caps 引擎能力（Capabilities）。
type Caps struct {
	Container     bool     `json:"container"`      // 能否开容器
	VM            bool     `json:"vm"`             // 能否开虚拟机
	GraphConsole  bool     `json:"graph_console"`  // 有无浏览器图形控制台
	SerialConsole bool     `json:"serial_console"` // 串口/文本控制台
	PortForward   bool     `json:"port_forward"`   // 能否端口转发
	OSList        []string `json:"os_list"`        // 能用的系统（展示用）
}

// Target 控制台目标（ConsoleTarget）：文本控制台命令，或 VNC 端口。
type Target struct {
	Kind string   `json:"kind"` // pty | vnc
	Cmd  []string `json:"cmd,omitempty"`
	Port int      `json:"port,omitempty"` // VNC 本机端口（127.0.0.1 监听）
}

// Spec 创建实例的规格（参数校验：实例名、路径、磁盘大小都过白名单，命令一律固定 argv）。
type Spec struct {
	Name     string `json:"name"`
	Type     string `json:"type"` // container | vm
	VCPU     int    `json:"vcpu"`
	MemoryMB int    `json:"memory_mb"`
	DiskGB   int    `json:"disk_gb"`
	// 镜像来源：LXC 用 dist/release；Incus 用 image alias；KVM 云镜像用 image 路径或 ISO
	Dist    string `json:"dist,omitempty"`    // debian | ubuntu
	Release string `json:"release,omitempty"` // 12 | 24.04
	Image   string `json:"image,omitempty"`   // cloud 镜像文件名或 ISO 镜像名（VirtImage.name）
	Mode    string `json:"mode,omitempty"`    // cloud（云镜像导入）| iso（ISO 安装）
	// GuestOS 访客系统：空 = Linux（默认 virtio 设备）；Windows 为 win10/win11/win2k19/
	// win2k22/win2k25（仅 KVM + ISO 安装，设备自动换安装器自带驱动的 sata/e1000）。
	GuestOS  string `json:"guest_os,omitempty"`
	User     string `json:"user,omitempty"`     // 云镜像注入账号
	Password string `json:"password,omitempty"` // 云镜像注入密码（cloud-init）
	// SSHPubKeys SSH 公钥（多行，一行一个，可选）：KVM 云镜像与 Incus 经 cloud-init
	// ssh_authorized_keys 注入，创建后可直接免密 SSH；LXC 用文本控制台直连不注入。
	SSHPubKeys string `json:"ssh_pub_keys,omitempty"`
	Bridge     string `json:"bridge,omitempty"`  // 已有网桥名（空 = 默认 NAT）
	Macvtap    string `json:"macvtap,omitempty"` // KVM 可选：直接挂物理网卡
}

// sshKeyLineRe SSH 公钥行白名单（OpenSSH 标准格式）：公钥行会原样写进 cloud-config YAML，
// 白名单同时挡住 YAML 注入（不允许引号/花括号/#/空格以外的任意符号）。
var sshKeyLineRe = regexp.MustCompile(
	`^(ssh-(rsa|dss|ed25519)|ecdsa-sha2-nistp(256|384|521)|sk-ssh-ed25519@openssh\.com|sk-ecdsa-sha2-nistp256@openssh\.com) [A-Za-z0-9+/=]+(?: [A-Za-z0-9@._-]+)?$`)

// normalizeSSHKeys 解析多行 SSH 公钥（空行跳过），逐行白名单校验，非法行显式报错。
func normalizeSSHKeys(raw string) ([]string, error) {
	keys := []string{}
	for i, ln := range strings.Split(raw, "\n") {
		k := strings.TrimSpace(ln)
		if k == "" {
			continue
		}
		if !sshKeyLineRe.MatchString(k) {
			return nil, fmt.Errorf("第 %d 行不是合法的 OpenSSH 公钥（支持 ssh-rsa / ssh-ed25519 / ecdsa 等，格式：类型 base64 [备注]）", i+1)
		}
		keys = append(keys, k)
	}
	return keys, nil
}

// cloudConfig 生成 #cloud-config YAML（KVM cloud-init 种子盘与 Incus user.user-data 共用）。
// user+password 齐全时注入账号（KVM）；否则只注入公钥到镜像默认账号（Incus 的 debian/ubuntu）。
// 安全：hostname 已过 nameValid 白名单；密码用 YAML 双引号标量（strconv.Quote 与 YAML 双引号
// 转义兼容，防任意字符破坏结构）；公钥行经 normalizeSSHKeys 白名单。
func cloudConfig(hostname, user, password, sshKeys string) string {
	keys, _ := normalizeSSHKeys(sshKeys) // 调用方已校验；防御性忽略
	var b strings.Builder
	b.WriteString("#cloud-config\nhostname: " + hostname + "\n")
	if user != "" && password != "" {
		b.WriteString("users:\n" +
			"  - name: " + user + "\n" +
			"    plain_text_passwd: " + strconv.Quote(password) + "\n" +
			"    lock_passwd: false\n" +
			"    shell: /bin/bash\n" +
			"    sudo: ALL=(ALL) NOPASSWD:ALL\n" +
			"ssh_pwauth: true\n")
	}
	if len(keys) > 0 {
		b.WriteString("ssh_authorized_keys:\n")
		for _, k := range keys {
			b.WriteString("  - " + k + "\n")
		}
	}
	return b.String()
}

// winVariants 支持的 Windows 版本（osinfo short-id，KVM ISO 安装专用）。
// win11 / win2k25 微软硬性要求 UEFI + TPM 2.0，安装参数自动补齐。
var winVariants = map[string]bool{
	"win10": true, "win11": true, "win2k19": true, "win2k22": true, "win2k25": true,
}

// winUEFIVariants 需要 UEFI 固件 + TPM 2.0 的版本。
var winUEFIVariants = map[string]bool{"win11": true, "win2k25": true}

// isWindows 访客系统是否 Windows（guest_os 以 win 开头）。
func isWindows(guestOS string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(guestOS)), "win")
}

// winVariantOf 校验并返回规范化的 Windows 版本 short-id。
func winVariantOf(guestOS string) (string, error) {
	g := strings.ToLower(strings.TrimSpace(guestOS))
	if !winVariants[g] {
		return "", fmt.Errorf("不支持的 Windows 版本: %s（支持 win10 / win11 / win2k19 / win2k22 / win2k25）", guestOS)
	}
	return g, nil
}

// Instance 引擎里的实例（List 同步结果）。
type Instance struct {
	Engine   string   `json:"engine"`
	Type     string   `json:"type"`
	Name     string   `json:"name"`
	UUID     string   `json:"uuid"`
	VCPU     int      `json:"vcpu"`
	MemoryMB int      `json:"memory_mb"`
	DiskGB   int      `json:"disk_gb"`
	Status   string   `json:"status"`
	IPs      []string `json:"ips,omitempty"`
	OS       string   `json:"os,omitempty"`
}

// Engine 引擎接口（§6.1 草案）。
type Engine interface {
	Kind() string
	Capabilities() Caps
	Check() (EngineReport, error)               // 门槛与能力检测
	Install(ctx context.Context, t *Task) error // 安装依赖
	Uninstall(ctx context.Context, t *Task) error
	List(ctx context.Context) ([]Instance, error) // 从引擎同步实例
	Create(ctx context.Context, spec Spec, t *Task) (Instance, error)
	Power(ctx context.Context, name, action string) error // start | stop | restart | force-stop
	Remove(ctx context.Context, name string, disks bool) error
	ConsoleTarget(name string) (Target, error) // 文本控制台命令，或 VNC 端口
	// Metrics 基本指标（可选实现，返回 nil 表示不支持）。
	Metrics(ctx context.Context, name string) (map[string]any, error)
	// SetForward 端口转发（仅 Incus 入口在 P2 提供；其余返回不支持错误）。
	SetForward(ctx context.Context, name string, f ForwardSpec, remove bool) error
	// Resize 调整规格（config 级，部分需重启生效）。
	Resize(ctx context.Context, name string, spec Spec) error
}

// ForwardSpec 端口转发规则（VirtForward 请求形态，仅 Incus proxy 设备）。
type ForwardSpec struct {
	ListenPort int    `json:"listen_port"` // 宿主机监听端口
	TargetPort int    `json:"target_port"` // 实例内目标端口
	Protocol   string `json:"protocol"`    // tcp | udp
}

// EngineReport 检测报告（checkH 响应）。
type EngineReport struct {
	Kind           string     `json:"kind"`
	Name           string     `json:"name"`
	Display        bool       `json:"display"` // 是否展示（Incus 白名单）
	Usable         bool       `json:"usable"`  // 门槛 + 能力都过
	Installed      bool       `json:"installed"`
	State          string     `json:"state"`
	Version        string     `json:"version,omitempty"`
	Items          []GateItem `json:"items"`
	Reason         string     `json:"reason,omitempty"` // 不展示 / 不可用的补充说明
	Caps           Caps       `json:"caps"`
	InstalledCount int        `json:"installed_count"` // 该入口在引擎里的实例数（卸载前检查用）
}
