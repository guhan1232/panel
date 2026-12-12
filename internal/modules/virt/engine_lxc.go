// engine_lxc.go —— LXC 引擎：包装 lxc 官方工具链（lxc-create / lxc-start 等）。
// 面板现在接 Docker 就是直接调命令行，做法一致（§4.2）。
// 根盘用镜像文件（loop: 后端，稀疏文件不预占空间）落地单台磁盘上限——
// 具体写法与版本差异属 P1 开工第一天需在真机验证的条目（§11 第 3、4、5 条），已按官方文档口径实现。
package virt

import (
	"context"
	"fmt"
	"os"

	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"cnb.cool/hanyuxin/panel/internal/execx"
)

// lxcEngine LXC 引擎实现。
type lxcEngine struct{ m *Module }

func (e *lxcEngine) Kind() string { return engineLXC }

func (e *lxcEngine) Capabilities() Caps {
	return Caps{
		Container: true, VM: false,
		GraphConsole: false, SerialConsole: true, PortForward: false,
		OSList: []string{"Debian", "Ubuntu"},
	}
}

// lxcRoot LXC 实例配置目录（Debian/Ubuntu 默认）。
const lxcRoot = "/var/lib/lxc"

var lxcNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-_.]{1,63}$`)

// nameValid 实例名白名单（跨引擎统一：小写字母/数字开头，2-64 位）。
func nameValid(name string) bool { return lxcNameRe.MatchString(name) }

// lxcVersion 探测 lxc 工具链版本。
func lxcVersion() string {
	out, _, err := execx.Run("virt:lxc", 10*time.Second, "lxc-start", "--version")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// lxcInstalled 判断 lxc 二进制是否可用。
func lxcInstalled() bool {
	_, _, err := execx.Run("virt:lxc", 10*time.Second, "lxc-start", "--version")
	return err == nil
}

// Check 组装检测报告（门槛与能力检测由 Module 统一做，此处补版本与实例数）。
func (e *lxcEngine) Check() (EngineReport, error) {
	r := e.m.buildReport(e)
	return r, nil
}

// Install 安装 LXC 工具链（apt 链路，RHEL 系入口不展示——R13）。
// Debian 的 lxc 包默认不开 lxc-net（USE_LXC_BRIDGE=false），安装后显式打开并重启 lxc-net。
func (e *lxcEngine) Install(ctx context.Context, t *Task) error {
	t.setStep("安装 lxc 软件包", 10)
	if _, _, err := execx.RunContext(ctx, "virt:lxc-install", "/bin/bash", "-c",
		"DEBIAN_FRONTEND=noninteractive apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq lxc"); err != nil {
		return fmt.Errorf("apt 安装 lxc 失败: %w", err)
	}
	t.logf("lxc 软件包安装完成")
	t.setStep("启用 lxc-net 默认网桥", 60)
	// 只在开关为 false 时改写（Ubuntu 默认已开）
	if data, err := os.ReadFile("/etc/default/lxc"); err == nil &&
		strings.Contains(string(data), `USE_LXC_BRIDGE="false"`) {
		fixed := strings.ReplaceAll(string(data), `USE_LXC_BRIDGE="false"`, `USE_LXC_BRIDGE="true"`)
		if werr := os.WriteFile("/etc/default/lxc", []byte(fixed), 0o644); werr == nil {
			if _, _, rerr := execx.RunContext(ctx, "virt:lxc-install", "systemctl", "restart", "lxc-net"); rerr != nil {
				t.logf("重启 lxc-net 失败（容器仍可用默认 NAT 前需手动处理）: %v", rerr)
			} else {
				t.logf("lxc-net 已启用（默认 NAT：10.0.3.0/24）")
			}
		}
	}
	t.setStep("验证安装", 90)
	ver := lxcVersion()
	if ver == "" {
		return fmt.Errorf("lxc 安装后版本探测失败")
	}
	t.logf("lxc 版本: %s", ver)
	if err := e.m.markEngineState(engineLXC, EngineInstalled, ver); err != nil {
		return err
	}
	return nil
}

// Uninstall 卸载 lxc 包（调用前 Module 已确认引擎内无实例）。数据目录保留，重装可恢复。
func (e *lxcEngine) Uninstall(ctx context.Context, t *Task) error {
	t.setStep("卸载 lxc 软件包", 20)
	if _, _, err := execx.RunContext(ctx, "virt:lxc-uninstall", "/bin/bash", "-c",
		"DEBIAN_FRONTEND=noninteractive apt-get remove -y -qq lxc"); err != nil {
		return fmt.Errorf("apt 卸载 lxc 失败: %w", err)
	}
	return e.m.markEngineState(engineLXC, EngineNotInstalled, "")
}

// lxcListState lxc-info 的解析结果。
type lxcListState struct {
	State  string
	PID    string
	IP     string
	MemUse string
}

// lxcInfo 单实例信息（lxc-info -n NAME）。
func lxcInfo(name string) (lxcListState, error) {
	out, _, err := execx.Run("virt:lxc", 15*time.Second, "lxc-info", "-n", name)
	if err != nil {
		return lxcListState{}, err
	}
	var s lxcListState
	for _, ln := range strings.Split(out, "\n") {
		k, v, ok := splitKv(ln)
		if !ok {
			continue
		}
		switch k {
		case "State":
			s.State = v
		case "PID":
			s.PID = v
		case "IP":
			s.IP = v
		case "Memory use":
			s.MemUse = v
		}
	}
	return s, nil
}

// splitKv 解析 "Key: value" 行（lxc-info / virsh dominfo 共用）。
func splitKv(ln string) (string, string, bool) {
	idx := strings.IndexByte(ln, ':')
	if idx < 0 {
		return "", "", false
	}
	return strings.TrimSpace(ln[:idx]), strings.TrimSpace(ln[idx+1:]), true
}

// lxcStatusMap 状态归一。
func lxcStatusMap(s string) string {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "RUNNING":
		return InstRunning
	case "STOPPED":
		return InstStopped
	case "FROZEN":
		return InstPaused
	default:
		return InstOther
	}
}

// parseMemUse 解析 lxc-info 的 Memory use（45.67MiB / 1.2GiB / 512KB）→ MB。
func parseMemUse(s string) int {
	s = strings.TrimSpace(s)
	re := regexp.MustCompile(`^([\d.]+)\s*(KiB|MiB|GiB|KB|MB|GB)`)
	m := re.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	v, _ := strconv.ParseFloat(m[1], 64)
	switch m[2] {
	case "GiB", "GB":
		return int(v * 1024)
	case "KiB", "KB":
		return int(v / 1024)
	default:
		return int(v)
	}
}

// List 从引擎同步实例：lxc-ls -1 拿名字，逐个 lxc-info 拿状态，config 文件拿规格。
func (e *lxcEngine) List(ctx context.Context) ([]Instance, error) {
	out, _, err := execx.RunContext(ctx, "virt:lxc", "lxc-ls", "-1")
	if err != nil {
		return nil, fmt.Errorf("lxc-ls 失败: %w", err)
	}
	names := []string{}
	for _, ln := range strings.Split(out, "\n") {
		if n := strings.TrimSpace(ln); n != "" {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	instances := make([]Instance, 0, len(names))
	for _, n := range names {
		if !lxcNameRe.MatchString(n) {
			continue
		}
		inst := Instance{Engine: engineLXC, Type: TypeContainer, Name: n, Status: InstStopped}
		if info, err := lxcInfo(n); err == nil {
			inst.Status = lxcStatusMap(info.State)
			inst.UUID = info.PID
			if info.IP != "" {
				inst.IPs = []string{info.IP}
			}
		}
		cfg := readLxcConfig(n)
		inst.VCPU = cfg.vcpu
		inst.MemoryMB = cfg.memMB
		inst.DiskGB = cfg.diskGB
		inst.OS = cfg.os
		instances = append(instances, inst)
	}
	return instances, nil
}

// lxcCfg 从 /var/lib/lxc/<name>/config 提取的规格。
type lxcCfg struct {
	vcpu   int
	memMB  int
	diskGB int
	os     string
}

// readLxcConfig 读容器配置（内存上限 / cpu 配额 / loop 根盘大小 / 发行版）。
func readLxcConfig(name string) lxcCfg {
	var c lxcCfg
	data, err := os.ReadFile(filepath.Join(lxcRoot, name, "config"))
	if err != nil {
		return c
	}
	for _, ln := range strings.Split(string(data), "\n") {
		k, v, ok := splitKv(strings.TrimSpace(ln))
		if !ok {
			continue
		}
		switch {
		case strings.HasSuffix(k, "memory.max"):
			if v != "max" && v != "" {
				if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
					c.memMB = int(n >> 20)
				}
			}
		case strings.HasSuffix(k, "cpu.max"):
			// 形如 "200000 100000"（quota period）
			f := strings.Fields(v)
			if len(f) == 2 {
				if q, err := strconv.Atoi(f[0]); err == nil && q > 0 {
					if p, err2 := strconv.Atoi(f[1]); err2 == nil && p > 0 {
						c.vcpu = int(int64(q) / int64(p))
						if c.vcpu < 1 {
							c.vcpu = 1
						}
					}
				}
			}
		case k == "lxc.rootfs.path" && strings.HasPrefix(v, "loop:"):
			if f, err := os.Stat(strings.TrimPrefix(v, "loop:")); err == nil {
				c.diskGB = int(f.Size() >> 30)
			}
		case strings.HasPrefix(k, "lxc.uts.name") || k == "lxc.utsname":
			c.os = v
		}
	}
	return c
}

// appendLxcConfig 追加容器配置行（创建后写 cgroup 上限与网桥）。
func appendLxcConfig(name string, lines ...string) error {
	f, err := os.OpenFile(filepath.Join(lxcRoot, name, "config"), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString("\n# clupanel panel managed\n" + strings.Join(lines, "\n") + "\n")
	return err
}

// setLxcConfigValue 更新（或追加）配置项（Resize 用）。
func setLxcConfigValue(name, key, value string) error {
	path := filepath.Join(lxcRoot, name, "config")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(string(data), "\n")
	found := false
	for i, ln := range lines {
		if strings.TrimSpace(ln) != "" && strings.SplitN(strings.TrimSpace(ln), " ", 2)[0] == key {
			lines[i] = key + " = " + value
			found = true
		}
	}
	if !found {
		lines = append(lines, key+" = "+value)
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644)
}

// goarchToLxc Go 架构 → lxc download 模板架构名。
func goarchToLxc() string {
	switch runtime.GOARCH {
	case "amd64":
		return "amd64"
	case "arm64":
		return "arm64"
	case "arm":
		return "armhf"
	case "386":
		return "i386"
	default:
		return runtime.GOARCH
	}
}

// Create 创建 LXC 容器（§6.6）：
// lxc-create -t download 拉发行版模板，根盘用镜像文件（-B loop --fsize）落地磁盘上限，
// 写入 cgroup 上限，挂到 lxc-net 的网桥或用户指定的已有网桥。
// 不用装系统，分钟级。
func (e *lxcEngine) Create(ctx context.Context, spec Spec, t *Task) (Instance, error) {
	if !nameValid(spec.Name) {
		return Instance{}, fmt.Errorf("实例名需为 2-64 位小写字母/数字，可含 -_.，以字母或数字开头")
	}
	if spec.Dist == "" {
		spec.Dist = "debian"
	}
	if spec.Release == "" {
		spec.Release = "12"
	}
	arch := goarchToLxc()
	t.setStep("创建容器（下载发行版模板）", 20)
	t.logf("lxc-create: %s/%s (%s)，根盘 %dG（loop 镜像文件）", spec.Dist, spec.Release, arch, spec.DiskGB)
	fsize := fmt.Sprintf("%dG", spec.DiskGB)
	if spec.DiskGB <= 0 {
		fsize = "10G"
	}
	// download 模板参数：-d 发行版 -r 版本 -a 架构；-B loop --fsize 落地磁盘上限
	// （loop 后端的版本差异属 §11 第 3 条，真机验证后如有出入调整这里）
	_, _, err := execx.RunContext(ctx, "virt:lxc-create", "lxc-create",
		"-n", spec.Name, "-t", "download", "--",
		"-d", spec.Dist, "-r", spec.Release, "-a", arch, "-B", "loop", "--fsize", fsize)
	if err != nil {
		return Instance{}, fmt.Errorf("lxc-create 失败: %w", err)
	}
	t.setStep("写入资源上限与网络配置", 70)
	// cgroup v2 上限（cgroup v1 内核自动回落到 cgroup2.* 无效——Debian 11+/Ubuntu 20.04+ 均 v2）
	lines := []string{}
	if spec.MemoryMB > 0 {
		lines = append(lines, fmt.Sprintf("lxc.cgroup2.memory.max = %d", int64(spec.MemoryMB)<<20))
	}
	if spec.VCPU > 0 {
		lines = append(lines, fmt.Sprintf("lxc.cgroup2.cpu.max = %d 100000", spec.VCPU*100000))
	}
	bridge := strings.TrimSpace(spec.Bridge)
	if bridge != "" && !bridgeNameValid(bridge) {
		return Instance{}, fmt.Errorf("网桥名非法")
	}
	if bridge != "" {
		// 用户指定的已有网桥（面板不替用户改物理网卡，§6.9）
		lines = append(lines, "lxc.net.0.link = "+bridge)
	}
	if len(lines) > 0 {
		if err := appendLxcConfig(spec.Name, lines...); err != nil {
			t.logf("写入容器配置失败: %v", err)
		}
	}
	t.setStep("完成", 95)
	return Instance{
		Engine: engineLXC, Type: TypeContainer, Name: spec.Name,
		VCPU: spec.VCPU, MemoryMB: spec.MemoryMB, DiskGB: spec.DiskGB,
		Status: InstStopped, OS: spec.Dist + " " + spec.Release,
	}, nil
}

// bridgeNameValid 网桥名白名单（只允许选宿主机已有网桥，防注入）。
func bridgeNameValid(b string) bool {
	return regexp.MustCompile(`^[a-zA-Z0-9._-]{1,15}$`).MatchString(b)
}

// Power 电源操作：start | stop | restart | force-stop（restart = stop + start）。
func (e *lxcEngine) Power(ctx context.Context, name, action string) error {
	if !lxcNameRe.MatchString(name) {
		return fmt.Errorf("实例名非法")
	}
	switch action {
	case "start":
		_, _, err := execx.RunContext(ctx, "virt:lxc", "lxc-start", "-n", name)
		return err
	case "stop":
		_, _, err := execx.RunContext(ctx, "virt:lxc", "lxc-stop", "-n", name, "-t", "30")
		return err
	case "force-stop":
		_, _, err := execx.RunContext(ctx, "virt:lxc", "lxc-stop", "-n", name, "-k")
		return err
	case "restart":
		_, _, err := execx.RunContext(ctx, "virt:lxc", "lxc-stop", "-n", name, "-t", "30")
		if err != nil {
			return err
		}
		_, _, err = execx.RunContext(ctx, "virt:lxc", "lxc-start", "-n", name)
		return err
	default:
		return fmt.Errorf("不支持的操作: %s", action)
	}
}

// Remove 删除容器（lxc-destroy；目录型 / loop 根盘随容器一起删除）。
func (e *lxcEngine) Remove(ctx context.Context, name string, disks bool) error {
	if !lxcNameRe.MatchString(name) {
		return fmt.Errorf("实例名非法")
	}
	// 容器运行中先强停
	_, _, _ = execx.RunContext(ctx, "virt:lxc", "lxc-stop", "-n", name, "-k")
	_, _, err := execx.RunContext(ctx, "virt:lxc", "lxc-destroy", "-n", name)
	if err != nil && !disks {
		return err
	}
	return err
}

// ConsoleTarget 文本控制台：lxc-console（PTY 桥）。
func (e *lxcEngine) ConsoleTarget(name string) (Target, error) {
	if !lxcNameRe.MatchString(name) {
		return Target{}, fmt.Errorf("实例名非法")
	}
	return Target{Kind: "pty", Cmd: []string{"lxc-console", "-n", name}}, nil
}

// Metrics 基本指标（lxc-info 解析；停止时为零值）。
func (e *lxcEngine) Metrics(ctx context.Context, name string) (map[string]any, error) {
	info, err := lxcInfo(name)
	if err != nil {
		return nil, err
	}
	cfg := readLxcConfig(name)
	out := map[string]any{
		"status":     lxcStatusMap(info.State),
		"memory_mb":  parseMemUse(info.MemUse),
		"mem_max_mb": cfg.memMB,
		"vcpu":       cfg.vcpu,
	}
	if info.IP != "" {
		out["ip"] = info.IP
	}
	return out, nil
}

// SetForward LXC 端口转发放 P4（要写 DNAT 规则、会动防火墙，§12 第 8 条）。
func (e *lxcEngine) SetForward(ctx context.Context, name string, f ForwardSpec, remove bool) error {
	return fmt.Errorf("LXC 入口的端口转发在后续版本提供（当前仅 Incus 入口支持）")
}

// Resize 调整 cgroup 上限（重启容器后生效）。
func (e *lxcEngine) Resize(ctx context.Context, name string, spec Spec) error {
	if spec.MemoryMB > 0 {
		if err := setLxcConfigValue(name, "lxc.cgroup2.memory.max", strconv.FormatInt(int64(spec.MemoryMB)<<20, 10)); err != nil {
			return err
		}
	}
	if spec.VCPU > 0 {
		if err := setLxcConfigValue(name, "lxc.cgroup2.cpu.max", fmt.Sprintf("%d 100000", spec.VCPU*100000)); err != nil {
			return err
		}
	}
	return nil
}

// lxcPtyCmd 供控制台桥使用的命令（导出给 console.go）。
func (e *lxcEngine) ptyCmd(name string) []string { return []string{"lxc-console", "-n", name} }
