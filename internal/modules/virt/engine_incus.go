// engine_incus.go —— Incus 引擎：REST 接口走本机 unix socket（docs/Virtualization-Plan.md §4.2）。
// 镜像仓库、配额、快照、事件流、按项目隔离、端口转发都是现成的；纯 Go 就能调。
// 入口边界（§4.2）：只做从镜像创建（容器与虚拟机），加文本控制台；ISO 安装与图形控制台走 KVM 入口。
// 控制台：Incus 官方控制台 WebSocket 的帧格式属 §11 待验证项，文本控制台改走
// `incus console` 命令行 + PTY 桥（与 lxc-console / virsh console 同一条链路）。
// 端口转发：用它自带的 proxy 设备，由 incusd 自己监听宿主机端口再转进实例，不写防火墙规则。
package virt

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"cnb.cool/hanyuxin/panel/internal/execx"
)

// incusSocket apt 安装的 incus 守护进程 socket 路径。
const incusSocket = "/var/lib/incus/unix.socket"

// incusEngine Incus 引擎实现。
type incusEngine struct {
	m      *Module
	mu     sync.Mutex
	evStop chan struct{} // 事件流订阅停止信号
}

func (e *incusEngine) Kind() string { return engineIncus }

func (e *incusEngine) Capabilities() Caps {
	return Caps{
		Container: true, VM: true,
		GraphConsole: false, // 官方文档：虚拟机图形控制台需要 SPICE 客户端，无浏览器方案（已核对）
		SerialConsole: true, PortForward: true,
		OSList: []string{"Debian 13+", "Ubuntu 24.04+"},
	}
}

// incusVersion 探测 incus 版本（守护进程未运行时退回客户端版本）。
func incusVersion() string {
	out, _, err := execx.Run("virt:incus", 10*time.Second, "incus", "version")
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(strings.SplitN(out, "\n", 2)[0])
	if strings.HasPrefix(line, "Client version:") {
		return strings.TrimSpace(strings.TrimPrefix(line, "Client version:"))
	}
	return line
}

// incusInstalled 二进制可用性。
func incusInstalled() bool {
	_, _, err := execx.Run("virt:incus", 10*time.Second, "incus", "version")
	return err == nil
}

// Check 组装检测报告。
func (e *incusEngine) Check() (EngineReport, error) {
	return e.m.buildReport(e), nil
}

// Install 安装 Incus（Debian 13 起、Ubuntu 24.04 起的官方稳定源，§4.3）。
// 安装时再确认官方源里确实有候选包（展示按代号判断，安装按事实复核）。
func (e *incusEngine) Install(ctx context.Context, t *Task) error {
	t.setStep("确认官方源里有 incus 候选包", 5)
	out, _, err := execx.RunContext(ctx, "virt:incus-install", "apt-cache", "policy", "incus")
	if err != nil || !strings.Contains(out, "Candidate:") || strings.Contains(out, "(none)") {
		return fmt.Errorf("官方源里没有 incus 候选包（该发行版版本不受官方维护）")
	}
	t.setStep("安装 incus 软件包", 15)
	if _, _, err := execx.RunContext(ctx, "virt:incus-install", "/bin/bash", "-c",
		"DEBIAN_FRONTEND=noninteractive apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq incus"); err != nil {
		return fmt.Errorf("apt 安装 incus 失败: %w", err)
	}
	t.logf("incus 软件包安装完成")
	t.setStep("启动 incus 守护进程", 55)
	if _, _, err := execx.RunContext(ctx, "virt:incus-install", "systemctl", "enable", "--now", "incus"); err != nil {
		return fmt.Errorf("启动 incus 服务失败: %w", err)
	}
	// 最小化 preseed 初始化（default 存储池 + incusbr0 NAT 网桥 + default profile）；
	// 已初始化过则跳过（incus ls 成功即视为已初始化）
	t.setStep("初始化存储池与默认网络", 70)
	if _, _, err := execx.Run("virt:incus-install", 15*time.Second, "incus", "ls"); err != nil {
		preseed := `config: {}
networks:
- config: {ipv4.address: auto}
  name: incusbr0
  type: bridge
storage_pools:
- name: default
  driver: dir
profiles:
- name: default
  devices:
    eth0: {name: eth0, network: incusbr0, type: nic}
    root: {path: /, pool: default, type: disk}
`
		tmp := filepath.Join(os.TempDir(), "hanyuxin-incus-preseed.yaml")
		if werr := os.WriteFile(tmp, []byte(preseed), 0o600); werr == nil {
			defer os.Remove(tmp)
			// --preseed 从 stdin 读取（不经 shell 无法重定向，包一层 bash）
			if _, _, err := execx.RunContext(ctx, "virt:incus-install", "/bin/bash", "-c",
				"incus admin init --preseed < "+tmp); err != nil {
				t.logf("preseed 初始化失败（可能已初始化过）: %v", err)
			}
		}
	}
	t.setStep("验证安装", 90)
	ver := incusVersion()
	if ver == "" {
		return fmt.Errorf("incus 安装后版本探测失败")
	}
	t.logf("incus 版本: %s", ver)
	if err := e.m.markEngineState(engineIncus, EngineInstalled, ver); err != nil {
		return err
	}
	e.startEventSync()
	return nil
}

// Uninstall 卸载 incus（调用前 Module 已确认无实例）。
func (e *incusEngine) Uninstall(ctx context.Context, t *Task) error {
	e.stopEventSync()
	t.setStep("停止并卸载 incus", 20)
	if _, _, err := execx.RunContext(ctx, "virt:incus-uninstall", "/bin/bash", "-c",
		"systemctl stop incus || true; DEBIAN_FRONTEND=noninteractive apt-get remove -y -qq incus"); err != nil {
		return fmt.Errorf("apt 卸载 incus 失败: %w", err)
	}
	return e.m.markEngineState(engineIncus, EngineNotInstalled, "")
}

// ---- REST 客户端 ----

// incusResp Incus API 响应形态：{type: sync|async|error, status, metadata, operation}。
// metadata 在不同接口下是对象或数组，保留原始 JSON 由调用方解析。
type incusResp struct {
	Type      string          `json:"type"`
	Status    string          `json:"status"`
	Metadata  json.RawMessage `json:"metadata"`
	Operation string          `json:"operation"`
}

// incusDo 调用 Incus REST API（unix socket）。
func incusDo(ctx context.Context, method, path string, body any) (*incusResp, error) {
	tr := &http.Transport{
		DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
			return net.Dial("unix", incusSocket)
		},
	}
	client := &http.Client{Transport: tr, Timeout: 60 * time.Second}
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://unix"+path, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out incusResp
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("响应解析失败: %w", err)
	}
	if out.Type == "error" {
		var meta map[string]any
		_ = json.Unmarshal(out.Metadata, &meta)
		first, _ := meta["first_error"].(string)
		if first == "" {
			first = out.Status
		}
		return nil, fmt.Errorf("Incus 错误: %s", first)
	}
	return &out, nil
}

// incusMetaMap metadata 解析为对象。
func incusMetaMap(r *incusResp) (map[string]any, error) {
	var m map[string]any
	if r == nil || len(r.Metadata) == 0 {
		return map[string]any{}, nil
	}
	if err := json.Unmarshal(r.Metadata, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// incusWait 等待异步操作完成（operation uuid；循环 wait，便于任务进度推进）。
// RUN-11 取消协议与对账：
//   - 任务请求取消时向 daemon 发送 DELETE 取消该 operation，并继续等待
//     终态（对账）——停止等待不等于 daemon 停止操作，观察到 cancelled
//     终态才算确认停止（返回 ErrTaskCanceled）；
//   - 通信失败指数退避重试（1s 起、上限 15s），总期限 10 分钟，超时/中断
//     如实报告「状态未知，操作可能仍在远端执行」；
//   - 取消对账通道不随任务 ctx 中断（用户取消恰恰需要它确认远端已停）。
func incusWait(ctx context.Context, t *Task, operation string, step string, base, span int) error {
	// operation 形如 "/1.0/operations/<uuid>"
	const total = 10 * time.Minute
	deadline := time.Now().Add(total)
	dctx, dcancel := context.WithDeadline(context.Background(), deadline)
	defer dcancel()
	backoff := time.Second
	sentCancel := false
	for {
		reqCtx := ctx
		if t != nil && t.cancelRequested() {
			reqCtx = dctx // 取消对账模式：不随任务 ctx 中断
		}
		resp, err := incusDo(reqCtx, http.MethodGet, operation+"/wait?timeout=15", nil)
		if err == nil {
			backoff = time.Second
			meta, _ := incusMetaMap(resp)
			status, _ := meta["status"].(string)
			switch strings.ToLower(status) {
			case "success":
				return nil
			case "failure":
				return fmt.Errorf("Incus 操作失败: %v", meta["err"])
			case "cancelled":
				return ErrTaskCanceled
			case "running":
				if t != nil && t.cancelRequested() && !sentCancel {
					if _, cerr := incusDo(dctx, http.MethodDelete, operation, nil); cerr != nil {
						t.logf("请求取消 Incus 操作失败（将随重试再次尝试）: %v", cerr)
					} else {
						sentCancel = true
						t.logf("已请求 Incus 取消操作，等待对账终态")
					}
				}
				if t != nil {
					t.setStep(step, base+span/2)
				}
				continue
			default:
				return fmt.Errorf("Incus 操作状态异常: %s", status)
			}
		}
		// 请求失败（断连/超时）：取消模式下重试取消请求；普通模式按退避重试。
		if t != nil && t.cancelRequested() {
			if !sentCancel {
				if _, cerr := incusDo(dctx, http.MethodDelete, operation, nil); cerr != nil {
					t.logf("请求取消 Incus 操作失败（将重试）: %v", cerr)
				} else {
					sentCancel = true
					t.logf("已请求 Incus 取消操作，等待对账终态")
				}
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("取消对账超时（Incus 操作状态未知，可能仍在远端执行: %s）", operation)
			}
			time.Sleep(backoff)
			if backoff < 15*time.Second {
				backoff *= 2
			}
			continue
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待 Incus 操作超时（状态未知，可能仍在远端执行: %s）", operation)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("等待被中断（Incus 操作状态未知，可能仍在远端执行）: %w", ctx.Err())
		case <-time.After(backoff):
			if backoff < 15*time.Second {
				backoff *= 2
			}
		}
	}
}

// List 实例列表（recursion=2 拿状态与设备）。
func (e *incusEngine) List(ctx context.Context) ([]Instance, error) {
	resp, err := incusDo(ctx, http.MethodGet, "/1.0/instances?recursion=2", nil)
	if err != nil {
		return nil, fmt.Errorf("Incus 实例列表失败（incus 服务未运行？）: %w", err)
	}
	list := []any{}
	if resp != nil && len(resp.Metadata) > 0 {
		_ = json.Unmarshal(resp.Metadata, &list)
	}
	out := make([]Instance, 0, len(list))
	for _, it := range list {
		obj, _ := it.(map[string]any)
		if obj == nil {
			continue
		}
		name, _ := obj["name"].(string)
		if name == "" {
			continue
		}
		inst := Instance{Engine: engineIncus, Name: name, Status: InstStopped}
		typ, _ := obj["type"].(string)
		if typ == "virtual-machine" {
			inst.Type = TypeVM
		} else {
			inst.Type = TypeContainer
		}
		if status, _ := obj["status"].(string); status != "" {
			inst.Status = incusStatusMap(status)
		}
		inst.UUID, _ = obj["description"].(string)
		if cfg, ok := obj["config"].(map[string]any); ok {
			inst.VCPU = atoiAny(cfg["limits.cpu"])
			inst.MemoryMB = parseSizeAny(cfg["limits.memory"])
		}
		if devices, ok := obj["devices"].(map[string]any); ok {
			if root, ok := devices["root"].(map[string]any); ok {
				inst.DiskGB = parseSizeAny(root["size"])
			}
		}
		// state 里的网络地址（recursion=2 时 state 不含，逐个取太慢——跑 sync 时按需补）
		out = append(out, inst)
	}
	return out, nil
}

// incusStatusMap 状态归一。
func incusStatusMap(s string) string {
	switch strings.ToLower(s) {
	case "running":
		return InstRunning
	case "stopped":
		return InstStopped
	case "frozen":
		return InstPaused
	default:
		return InstOther
	}
}

// atoiAny config 值（limits.cpu 可能是 "2"）。
func atoiAny(v any) int {
	s, _ := v.(string)
	n := 0
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return 0
		}
		n = n*10 + int(ch-'0')
	}
	return n
}

// parseSizeAny 解析 "2GiB"/"2048MiB"/"1073741824" 形态 → MB。
func parseSizeAny(v any) int {
	s, _ := v.(string)
	if s == "" {
		return 0
	}
	num := 0.0
	unit := ""
	i := 0
	for ; i < len(s); i++ {
		if (s[i] >= '0' && s[i] <= '9') || s[i] == '.' {
			continue
		}
		break
	}
	fmt.Sscanf(s[:i], "%f", &num)
	unit = strings.ToLower(strings.TrimSpace(s[i:]))
	switch {
	case strings.HasPrefix(unit, "gib"), strings.HasPrefix(unit, "gb"):
		return int(num * 1024)
	case strings.HasPrefix(unit, "mib"), strings.HasPrefix(unit, "mb"):
		return int(num)
	case strings.HasPrefix(unit, "kib"), strings.HasPrefix(unit, "kb"):
		return int(num / 1024)
	}
	// 纯数字 = 字节
	if n := atoiAny(s); n > 0 {
		return n >> 20
	}
	return 0
}

// Create 从镜像创建实例（§6.6）：POST /1.0/instances，类型选容器或虚拟机，
// 规格写在 limits.cpu、limits.memory 和根盘的 size（接口自带配额）。
func (e *incusEngine) Create(ctx context.Context, spec Spec, t *Task) (Instance, error) {
	if !nameValid(spec.Name) {
		return Instance{}, fmt.Errorf("实例名需为 2-64 位小写字母/数字，可含 -_.，以字母或数字开头")
	}
	alias := spec.Image
	if alias == "" {
		if spec.Dist == "" {
			spec.Dist = "debian"
		}
		if spec.Release == "" {
			spec.Release = "12"
		}
		alias = spec.Dist + "/" + spec.Release + "/cloud"
	}
	typ := TypeContainer
	if spec.Type == TypeVM {
		typ = "virtual-machine"
	}
	source := map[string]any{
		"type": "image", "protocol": "simplestreams",
		"server": e.m.cfg.ImageRemote, "alias": alias,
	}
	remote := strings.TrimSpace(e.m.cfg.ImageRemote)
	if remote == "" {
		source["server"] = "https://images.linuxcontainers.org"
	}
	body := map[string]any{
		"name": spec.Name, "type": typ, "source": source,
		"config": map[string]any{},
		"devices": map[string]any{
			"root": map[string]any{"path": "/", "pool": "default", "type": "disk"},
		},
	}
	if spec.VCPU > 0 {
		body["config"].(map[string]any)["limits.cpu"] = fmt.Sprintf("%d", spec.VCPU)
	}
	if spec.MemoryMB > 0 {
		body["config"].(map[string]any)["limits.memory"] = fmt.Sprintf("%dMiB", spec.MemoryMB)
	}
	// SSH 公钥经 cloud-init 注入镜像默认账号（debian/ubuntu 的 cloud 镜像自带 cloud-init），
	// 创建启动后可直接免密 SSH；公钥行已在 createH 白名单校验。
	if strings.TrimSpace(spec.SSHPubKeys) != "" {
		body["config"].(map[string]any)["user.user-data"] = cloudConfig(spec.Name, "", "", spec.SSHPubKeys)
	}
	if spec.DiskGB > 0 {
		body["devices"].(map[string]any)["root"].(map[string]any)["size"] = fmt.Sprintf("%dGiB", spec.DiskGB)
	}
	t.setStep("从镜像创建实例（首次会拉取镜像，需数分钟）", 20)
	t.logf("incus create: %s (%s)，镜像 %s", spec.Name, typ, alias)
	resp, err := incusDo(ctx, http.MethodPost, "/1.0/instances", body)
	if err != nil {
		return Instance{}, err
	}
	if resp.Operation != "" {
		if err := incusWait(ctx, t, resp.Operation, "创建实例", 20, 60); err != nil {
			return Instance{}, err
		}
	}
	t.setStep("完成", 95)
	return Instance{
		Engine: engineIncus, Type: spec.Type, Name: spec.Name,
		VCPU: spec.VCPU, MemoryMB: spec.MemoryMB, DiskGB: spec.DiskGB,
		Status: InstStopped, OS: alias,
	}, nil
}

// Power 电源操作：PUT /1.0/instances/<name>/state。
func (e *incusEngine) Power(ctx context.Context, name, action string) error {
	if !nameValid(name) {
		return fmt.Errorf("实例名非法")
	}
	body := map[string]any{"timeout": 30}
	switch action {
	case "start":
		body["action"] = "start"
	case "stop":
		body["action"] = "stop"
	case "force-stop":
		body["action"] = "stop"
		body["force"] = true
	case "restart":
		body["action"] = "restart"
	default:
		return fmt.Errorf("不支持的操作: %s", action)
	}
	resp, err := incusDo(ctx, http.MethodPut, "/1.0/instances/"+name+"/state", body)
	if err != nil {
		return err
	}
	if resp.Operation != "" {
		t := &Task{}
		return incusWait(ctx, t, resp.Operation, "电源操作", 0, 0)
	}
	return nil
}

// Remove 删除实例（运行中先强停；DELETE 会连带删除根盘——incus 无独立「保磁盘」语义，
// 数据盘若有单独挂载设备也不随实例删）。
func (e *incusEngine) Remove(ctx context.Context, name string, disks bool) error {
	if !nameValid(name) {
		return fmt.Errorf("实例名非法")
	}
	_ = e.Power(ctx, name, "force-stop")
	resp, err := incusDo(ctx, http.MethodDelete, "/1.0/instances/"+name, nil)
	if err != nil {
		return err
	}
	if resp.Operation != "" {
		return incusWait(ctx, &Task{}, resp.Operation, "删除实例", 0, 0)
	}
	return nil
}

// ConsoleTarget 文本控制台：incus console（容器与虚拟机都支持；PTY 桥）。
func (e *incusEngine) ConsoleTarget(name string) (Target, error) {
	if !nameValid(name) {
		return Target{}, fmt.Errorf("实例名非法")
	}
	return Target{Kind: "pty", Cmd: []string{"incus", "console", name}}, nil
}

// Metrics 基本指标：GET /1.0/instances/<name>/state。
func (e *incusEngine) Metrics(ctx context.Context, name string) (map[string]any, error) {
	if !nameValid(name) {
		return nil, fmt.Errorf("实例名非法")
	}
	resp, err := incusDo(ctx, http.MethodGet, "/1.0/instances/"+name+"/state", nil)
	if err != nil {
		return nil, err
	}
	meta, err := incusMetaMap(resp)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"status": incusStatusMap(strAny(meta["status"]))}
	if st, ok := meta["cpu"].(map[string]any); ok {
		out["cpu_usage_s"] = floatAny(st["usage"])
	}
	if mem, ok := meta["memory"].(map[string]any); ok {
		out["memory_mb"] = int(floatAny(mem["usage"]) / (1 << 20))
	}
	if disk, ok := meta["disk"].(map[string]any); ok {
		if root, ok := disk["root_"].(map[string]any); ok {
			out["disk_usage_gb"] = floatAny(root["usage"]) / (1 << 30)
		}
	}
	ips := []string{}
	if net, ok := meta["network"].(map[string]any); ok {
		for _, v := range net {
			ifc, _ := v.(map[string]any)
			addrs, _ := ifc["addresses"].([]any)
			for _, a := range addrs {
				am, _ := a.(map[string]any)
				if fam, _ := am["family"].(string); fam == "inet" {
					if addr, _ := am["address"].(string); addr != "" {
						ips = append(ips, addr)
					}
				}
			}
		}
	}
	out["ips"] = ips
	return out, nil
}

func strAny(v any) string {
	s, _ := v.(string)
	return s
}

func floatAny(v any) float64 {
	f, _ := v.(float64)
	return f
}

// SetForward 端口转发（仅 Incus 入口提供，§12 第 8 条）：incus 自带 proxy 设备，
// incusd 自己监听宿主机端口再转进实例，不写防火墙规则。
func (e *incusEngine) SetForward(ctx context.Context, name string, f ForwardSpec, remove bool) error {
	if !nameValid(name) {
		return fmt.Errorf("实例名非法")
	}
	// 先取当前 devices（PATCH 是部分更新，devices 键整体替换语义，需合并）
	resp, err := incusDo(ctx, http.MethodGet, "/1.0/instances/"+name, nil)
	if err != nil {
		return err
	}
	inst, err := incusMetaMap(resp)
	if err != nil {
		return err
	}
	devices, _ := inst["devices"].(map[string]any)
	if devices == nil {
		devices = map[string]any{}
	}
	deviceName := fmt.Sprintf("hxforward%d", f.ListenPort)
	if remove {
		devices[deviceName] = nil
	} else {
		devices[deviceName] = map[string]any{
			"type":    "proxy",
			"listen":  fmt.Sprintf("%s:0.0.0.0:%d", f.Protocol, f.ListenPort),
			"connect": fmt.Sprintf("tcp:127.0.0.1:%d", f.TargetPort),
		}
	}
	body := map[string]any{"devices": devices}
	if _, err := incusDo(ctx, http.MethodPatch, "/1.0/instances/"+name, body); err != nil {
		return err
	}
	return nil
}

// ForwardInfo 端口转发视图。
type ForwardInfo struct {
	ListenPort int    `json:"listen_port"`
	TargetPort int    `json:"target_port"`
	Protocol   string `json:"protocol"`
}

// ListForwards 从实例 devices 提取 proxy 设备（面板添加的设备名前缀 hxforward）。
func (e *incusEngine) ListForwards(ctx context.Context, name string) ([]ForwardInfo, error) {
	if !nameValid(name) {
		return nil, fmt.Errorf("实例名非法")
	}
	resp, err := incusDo(ctx, http.MethodGet, "/1.0/instances/"+name, nil)
	if err != nil {
		return nil, err
	}
	inst, err := incusMetaMap(resp)
	if err != nil {
		return nil, err
	}
	out := []ForwardInfo{}
	devices, _ := inst["devices"].(map[string]any)
	for dn, dv := range devices {
		if !strings.HasPrefix(dn, "hxforward") {
			continue
		}
		dev, _ := dv.(map[string]any)
		if dev == nil {
			continue
		}
		listen, _ := dev["listen"].(string)
		connect, _ := dev["connect"].(string)
		proto := "tcp"
		if strings.HasPrefix(listen, "udp:") {
			proto = "udp"
		}
		out = append(out, ForwardInfo{
			ListenPort: lastPortOf(listen), TargetPort: lastPortOf(connect), Protocol: proto,
		})
	}
	return out, nil
}

// lastPortOf "tcp:0.0.0.0:8080" → 8080。
func lastPortOf(s string) int {
	idx := strings.LastIndexByte(s, ':')
	if idx < 0 {
		return 0
	}
	n := 0
	for _, ch := range s[idx+1:] {
		if ch < '0' || ch > '9' {
			return 0
		}
		n = n*10 + int(ch-'0')
	}
	return n
}

// Resize 更新 limits.*（PATCH config；容器可热更，虚拟机部分需重启）。
func (e *incusEngine) Resize(ctx context.Context, name string, spec Spec) error {
	if !nameValid(name) {
		return fmt.Errorf("实例名非法")
	}
	config := map[string]any{}
	if spec.VCPU > 0 {
		config["limits.cpu"] = fmt.Sprintf("%d", spec.VCPU)
	}
	if spec.MemoryMB > 0 {
		config["limits.memory"] = fmt.Sprintf("%dMiB", spec.MemoryMB)
	}
	if len(config) == 0 {
		return nil
	}
	_, err := incusDo(ctx, http.MethodPatch, "/1.0/instances/"+name, map[string]any{"config": config})
	return err
}

// ---- 事件流（§6.11：Incus 订阅事件流，状态实时） ----

// startEventSync 订阅 /1.0/events?type=lifecycle：实例生命周期事件到达即触发一次同步。
// 事件帧格式公开稳定（{"type":"lifecycle","metadata":{"action":"instance-…"}}）。
func (e *incusEngine) startEventSync() {
	e.mu.Lock()
	if e.evStop != nil {
		e.mu.Unlock()
		return
	}
	stop := make(chan struct{})
	e.evStop = stop
	e.mu.Unlock()
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			e.watchOnce(stop)
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Second): // 断线重连
			}
		}
	}()
}

// stopEventSync 停止事件订阅。
func (e *incusEngine) stopEventSync() {
	e.mu.Lock()
	if e.evStop != nil {
		close(e.evStop)
		e.evStop = nil
	}
	e.mu.Unlock()
}

// watchOnce 一次事件流会话。
func (e *incusEngine) watchOnce(stop chan struct{}) {
	d := websocket.Dialer{
		NetDial: func(_, _ string) (net.Conn, error) { return net.Dial("unix", incusSocket) },
	}
	ws, _, err := d.Dial("ws://unix/1.0/events?type=lifecycle", nil)
	if err != nil {
		return // incus 未运行：静默，由轮询同步兜底
	}
	defer ws.Close()
	type evFrame struct {
		Type     string `json:"type"`
		Metadata struct {
			Action string `json:"action"`
			Source string `json:"source"`
		} `json:"metadata"`
	}
	lastSync := time.Now()
	for {
		select {
		case <-stop:
			return
		default:
		}
		_, data, err := ws.ReadMessage()
		if err != nil {
			return
		}
		var f evFrame
		if json.Unmarshal(data, &f) != nil || !strings.HasPrefix(f.Metadata.Action, "instance-") {
			continue
		}
		// 事件风暴限频：2 秒内合并成一次同步
		if time.Since(lastSync) > 2*time.Second {
			lastSync = time.Now()
			go func() {

				if _, err := e.m.SyncInstances(engineIncus); err != nil {
					slog.Debug("Incus 事件同步失败", "err", err)
				}
			}()
		}
	}
}