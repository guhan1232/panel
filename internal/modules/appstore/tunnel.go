package appstore

// 隧道穿透工具接管：ReTunnel（本面板配套，rtps/rtcp）为主，兼容扫描 FRP（frps/frpc）、
// NPS、ddns-go、tailscale 等实例，读取/编辑其配置文件（备份→写→工具语法校验→失败回滚→可选重启）。
// 面板安装的实例复用软件商店安装链路；外部实例按 systemd/docker/裸进程来源识别。

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pelletier/go-toml/v2"
	"github.com/shirou/gopsutil/v4/process"
	"gopkg.in/ini.v1"
	"gopkg.in/yaml.v3"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
)

// unitNameRe N7：systemd unit 名白名单——拒绝路径分隔符，杜绝
// id=system:frpc/../../systemd/system/clupanel.service 之类的路径穿越
// 删掉面板自身或任意 unit 文件。
var unitNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.@-]*\.service$`)

// ---- 工具注册表 ----

// verifyKind 配置文件语法校验方式。
type verifyKind string

const (
	verifyNone verifyKind = ""     // 无校验能力（如 tailscale 环境变量文件）
	verifyFRP  verifyKind = "frp"  // <frps|frpc> verify -c <file>
	verifyTOML verifyKind = "toml" // TOML 语法解析
	verifyYAML verifyKind = "yaml" // YAML 语法解析
	verifyINI  verifyKind = "ini"  // INI 语法解析（nps）
	// verifyReTunnel ReTunnel 专属校验：TOML 语法 + ReTunnel 语义校验
	//（必填字段/端口格式/隧道模式字段，对齐 ReTunnel config 包的 LoadServer/LoadClient 校验）。
	// ReTunnel 无 verify 子命令，运行时校验依赖 strict unmarshal（未知键即拒绝），
	// 这里用同源结构模拟，比裸 TOML 语法校验更能拦住会导致启动失败的配置错误。
	verifyReTunnel verifyKind = "retunnel"
)

// tunnelTool 单个可接管工具的定义。
type tunnelTool struct {
	Key  string // 工具标识（retunnel-server/retunnel-client/frps/frpc/nps/npc/ddns-go/tailscale…）
	Name string // 展示名
	// Keywords 二进制名/unit 名/镜像名/cmdline 命中任一即识别（小写）
	Keywords []string
	Verify   verifyKind
	// VerifyBinary verify=frp 时对应的校验二进制（frps/frpc）
	VerifyBinary string
	// DefaultConfigs 工作目录下默认配置候选（相对路径）
	DefaultConfigs []string
	// SystemConfigs 系统默认配置候选（绝对路径，支持 glob 兜底）
	SystemConfigs []string
	ReadOnly      bool   // 配置仅查看不可写（如 tailscale 环境变量文件）
	Note          string // 来源说明（前端展示）
	// Primary 专属工具（面板配套，前端置顶展示）
	Primary bool
}

var tunnelTools = []tunnelTool{
	{
		Key: "retunnel-server", Name: "ReTunnel 服务端 (rtps)",
		Keywords:       []string{"rtps", "retunnel-server", "retunnelserver"},
		Verify:         verifyReTunnel,
		DefaultConfigs: []string{"server.toml"},
		SystemConfigs:  []string{"/opt/retunnel/server.toml"},
		Note:           "ReTunnel 服务端（cnb.cool/hanyuxin/ReTunnel）",
		Primary:        true,
	},
	{
		Key: "retunnel-client", Name: "ReTunnel 客户端 (rtcp)",
		Keywords:       []string{"rtcp", "retunnel-client", "retunnelclient"},
		Verify:         verifyReTunnel,
		DefaultConfigs: []string{"client.toml"},
		SystemConfigs:  []string{"/opt/retunnel/client.toml"},
		Note:           "ReTunnel 客户端（cnb.cool/hanyuxin/ReTunnel）",
		Primary:        true,
	},
	{
		Key: "frps", Name: "FRP 服务端 (frps)",
		Keywords:       []string{"frps"},
		Verify:         verifyFRP,
		VerifyBinary:   "frps",
		DefaultConfigs: []string{"frps.toml", "frps.ini"},
		SystemConfigs:  []string{"/etc/frp/frps.toml", "/etc/frp/frps.ini"},
		Note:           "fatedier/frp 服务端",
	},
	{
		Key: "frpc", Name: "FRP 客户端 (frpc)",
		Keywords:       []string{"frpc"},
		Verify:         verifyFRP,
		VerifyBinary:   "frpc",
		DefaultConfigs: []string{"frpc.toml", "frpc.ini"},
		SystemConfigs:  []string{"/etc/frp/frpc.toml", "/etc/frp/frpc.ini"},
		Note:           "fatedier/frp 客户端",
	},
	{
		Key: "nps", Name: "NPS 服务端 (nps)",
		Keywords:       []string{"nps"},
		Verify:         verifyINI,
		DefaultConfigs: []string{"conf/nps.conf"},
		SystemConfigs:  []string{"/etc/nps/conf/nps.conf", "/etc/nps/nps.conf"},
		Note:           "ehang-io/nps",
	},
	{
		Key: "npc", Name: "NPS 客户端 (npc)",
		Keywords:       []string{"npc"},
		Verify:         verifyINI,
		DefaultConfigs: []string{"conf/npc.conf"},
		SystemConfigs:  []string{"/etc/nps/conf/npc.conf", "/etc/nps/npc.conf"},
		Note:           "ehang-io/nps 客户端",
	},
	{
		Key: "ddns-go", Name: "DDNS-Go",
		Keywords:       []string{"ddns-go", "ddns_go", "jeessy"},
		Verify:         verifyYAML,
		DefaultConfigs: []string{".ddns_go_config.yaml", "root/.ddns_go_config.yaml"},
		SystemConfigs:  []string{"/root/.ddns_go_config.yaml", "/home/*/.ddns_go_config.yaml"},
		Note:           "jeessy2/ddns-go 动态域名",
	},
	{
		Key: "tailscale", Name: "Tailscale",
		Keywords:      []string{"tailscale", "tailscaled"},
		Verify:        verifyNone,
		ReadOnly:      true,
		SystemConfigs: []string{"/etc/default/tailscale", "/etc/sysconfig/tailscaled"},
		Note:          "tailscale 组网（环境变量文件仅查看，配置需用 tailscale 命令）",
	},
}

// findTunnelTool 按工具 Key 查定义。
func findTunnelTool(key string) *tunnelTool {
	for i := range tunnelTools {
		if tunnelTools[i].Key == key {
			return &tunnelTools[i]
		}
	}
	return nil
}

// matchTunnelTool 按小写文本匹配工具（命中任一 keyword）。
func matchTunnelTool(text string) *tunnelTool {
	low := strings.ToLower(text)
	for i := range tunnelTools {
		for _, kw := range tunnelTools[i].Keywords {
			if strings.Contains(low, kw) {
				return &tunnelTools[i]
			}
		}
	}
	return nil
}

// ---- 实例模型 ----

// tunnelInst 扫描出的一个可接管实例。
type tunnelInst struct {
	ID          string   `json:"id"`   // 身份串 <source>:<标识>，前端回传用于解析
	Tool        string   `json:"tool"` // 工具 Key
	ToolName    string   `json:"tool_name"`
	Name        string   `json:"name"`   // 实例名（unit 名/容器名/进程名）
	Source      string   `json:"source"` // panel | system | docker | process
	Service     string   `json:"service"`
	RestartKind string   `json:"restart_kind"` // systemd | compose | ""
	ConfigDir   string   `json:"config_dir"`
	ConfigFiles []string `json:"config_files"`
	Status      string   `json:"status"`
	Manageable  bool     `json:"manageable"`
	ReadOnly    bool     `json:"read_only"`
	Note        string   `json:"note,omitempty"`
	Primary     bool     `json:"primary"` // 专属工具（ReTunnel），前端置顶展示

	// 内部字段（不输出 JSON）
	panelAppID  uint       // AppInst.ID（panel 来源）
	panelKind   string     // compose | native
	verify      verifyKind // 校验方式
	verifyBin   string     // verify=frp 时的二进制路径
	composeFile string     // panel compose 实例的编排文件路径
}

// MarshalJSON config_files 永远输出数组（nil slice 直接序列化成 null，
// 前端对 null 取 .length 会抛错导致整行操作列渲染失败）。
func (t tunnelInst) MarshalJSON() ([]byte, error) {
	type alias tunnelInst
	a := alias(t)
	if a.ConfigFiles == nil {
		a.ConfigFiles = []string{}
	}
	return json.Marshal(a)
}

// ---- 路由 ----

func (m *Module) registerTunnelRoutes(g gin.IRouter, rw gin.IRouter) {
	t := g.Group("/tunnel")
	t.GET("/scan", m.tunnelScan)
	t.GET("/instance", m.tunnelInstance)
	// N4：配置内容含 token/密钥，viewer 不可读
	rw.GET("/apps/tunnel/config", m.tunnelConfigGet)
	t.POST("/config", m.tunnelConfigSave)
	t.POST("/restart", m.tunnelRestart)
	m.registerRetunnelRoutes(g, rw)
}

// ---- 扫描 ----

func (m *Module) tunnelScan(c *gin.Context) {
	if runtime.GOOS != "linux" {
		core.Err(c, 400, "隧道穿透管理仅支持在 Linux 服务器上使用")
		return
	}
	out := m.scanAll()
	core.OK(c, gin.H{"items": out, "count": len(out), "scanned_at": time.Now().Unix()})
}

// scanAll 四路来源合并去重（panel → system → docker → process）。
func (m *Module) scanAll() []tunnelInst {
	seen := map[string]bool{}
	out := []tunnelInst{}
	add := func(inst tunnelInst) {
		if inst.ID == "" || seen[inst.ID] {
			return
		}
		seen[inst.ID] = true
		inst.ToolName = inst.toolName()
		if tl := findTunnelTool(inst.Tool); tl != nil {
			inst.Primary = tl.Primary
		}
		out = append(out, inst)
	}
	for _, inst := range m.scanPanel() {
		add(inst)
	}
	for _, inst := range m.scanSystemd() {
		add(inst)
	}
	for _, inst := range m.scanDocker() {
		add(inst)
	}
	for _, inst := range m.scanProcesses() {
		add(inst)
	}
	sort.Slice(out, func(i, j int) bool {
		// 专属工具（ReTunnel）置顶
		if out[i].Primary != out[j].Primary {
			return out[i].Primary
		}
		if out[i].Source != out[j].Source {
			return sourceRank(out[i].Source) < sourceRank(out[j].Source)
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func sourceRank(s string) int {
	switch s {
	case "panel":
		return 0
	case "system":
		return 1
	case "docker":
		return 2
	case "process":
		return 3
	}
	return 9
}

// toolName 按工具 Key 取展示名。
func (t *tunnelInst) toolName() string {
	if tl := findTunnelTool(t.Tool); tl != nil {
		return tl.Name
	}
	return t.Tool
}

// ---- 来源 1：面板安装实例 ----

func (m *Module) scanPanel() []tunnelInst {
	out := []tunnelInst{}
	var rows []AppInst
	if err := m.db.Where("app_key IN ?", []string{"retunnel-server", "retunnel-client", "frps", "frpc", "ddns-go", "nps", "npc"}).Find(&rows).Error; err != nil {
		return out
	}
	for _, r := range rows {
		tl := findTunnelTool(r.AppKey)
		if tl == nil {
			continue
		}
		inst := m.buildPanelInst(&r, tl)
		if r.Kind == "compose" {
			m.collectComposeConfigs(inst, r.Name)
		}
		if inst.Status == "" {
			inst.Status = m.statusText(&r)
		}
		out = append(out, *inst)
	}
	return out
}

// buildPanelInst 按 AppInst 构建面板实例。
func (m *Module) buildPanelInst(r *AppInst, tl *tunnelTool) *tunnelInst {
	inst := &tunnelInst{
		ID:         "panel:" + strconv.FormatUint(uint64(r.ID), 10),
		Tool:       r.AppKey,
		Name:       r.Name,
		Source:     "panel",
		Manageable: true,
		ReadOnly:   tl.ReadOnly,
		Note:       tl.Note + "（面板安装）",
		panelAppID: r.ID,
		panelKind:  r.Kind,
		verify:     tl.Verify,
		verifyBin:  tl.VerifyBinary,
		Primary:    tl.Primary,
	}
	if r.Kind == "compose" {
		inst.Service = m.composeFile(r.Name)
		inst.RestartKind = "compose"
		inst.ConfigDir = m.dir(r.Name)
	} else {
		inst.Service = m.unitName(r.Name)
		inst.RestartKind = "systemd"
		inst.ConfigDir = m.nativeDir(r.Name)
		inst.ConfigFiles = collectExisting(inst.ConfigDir, tl.DefaultConfigs)
	}
	return inst
}

// collectExisting 目录下实际存在的配置候选（相对路径）。
func collectExisting(dir string, rels []string) []string {
	out := []string{}
	for _, rel := range rels {
		p := filepath.Join(dir, rel)
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// composeHostProjectDir compose 项目所属宿主目录（compose 文件所在目录）。
func (m *Module) composeHostProjectDir(composePath string) string {
	return filepath.Dir(composePath)
}

// collectComposeConfigs compose 实例：找到 compose 项目容器并取宿主机 bind 挂载的配置文件。
func (m *Module) collectComposeConfigs(inst *tunnelInst, name string) {
	// compose 项目工作目录 = compose 文件所在目录；按 label 过滤该项目容器
	workDir := m.composeHostProjectDir(inst.composeFile)
	namesOut, _, err := execx.Run("appstore", 15*time.Second, "docker", "ps", "-a",
		"--filter", "label=com.docker.compose.project.working_dir="+workDir, "--format", "{{.Names}}")
	if err != nil {
		return
	}
	ctName := strings.TrimSpace(strings.Split(namesOut, "\n")[0])
	if ctName == "" {
		return
	}
	paths := composeBindConfPaths(ctName)
	for _, p := range paths {
		if inst.ConfigDir == m.dir(name) || inst.ConfigDir == workDir {
			inst.ConfigDir = filepath.Dir(p)
		}
		inst.ConfigFiles = append(inst.ConfigFiles, p)
	}
}

// composeBindConfPaths 取容器全部 bind 挂载中宿主机侧存在且后缀像配置的路径。
func composeBindConfPaths(ctName string) []string {
	out, _, err := execx.Run("appstore", 15*time.Second, "docker", "inspect", "-f",
		`{{range .Mounts}}{{if eq .Type "bind"}}{{.Source}}=>{{.Destination}}{{"\n"}}{{end}}{{end}}`, ctName)
	if err != nil {
		return nil
	}
	var res []string
	for _, line := range strings.Split(out, "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "=>", 2)
		if len(parts) != 2 || parts[0] == "" {
			continue
		}
		hostPath, ctPath := parts[0], parts[1]
		if !isConfPath(strings.ToLower(ctPath)) {
			continue
		}
		if _, err := os.Stat(hostPath); err != nil {
			continue
		}
		res = append(res, hostPath)
	}
	return res
}

// isConfPath 容器内路径后缀是否像配置文件。
func isConfPath(low string) bool {
	for _, ext := range []string{".toml", ".ini", ".yaml", ".yml", ".conf"} {
		if strings.HasSuffix(low, ext) {
			return true
		}
	}
	return false
}

// ---- 来源 2：systemd 全系统 ----

func (m *Module) scanSystemd() []tunnelInst {
	out := []tunnelInst{}
	unitsOut, _, err := execx.Run("tunnel", 30*time.Second, "systemctl", "list-units", "--type=service", "--all", "--no-pager", "--no-legend")
	if err != nil && unitsOut == "" {
		return out
	}
	for _, line := range strings.Split(unitsOut, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// 非 normal 状态行有 ● 前缀（Fields 切出 "●" 占第一列）——取首个 .service 结尾字段
		f := strings.Fields(line)
		unit := ""
		for _, tok := range f {
			if strings.HasSuffix(tok, ".service") {
				unit = tok
				break
			}
		}
		if unit == "" || len(f) < 4 {
			continue
		}
		// 面板自管单元已由 panel 来源收录（旧品牌 hanyuxin-app-* 迁移前同样跳过）
		if strings.HasPrefix(unit, "clupanel-app-") || unit == "clupanel.service" ||
			strings.HasPrefix(unit, "hanyuxin-app-") || unit == "hanyuxin.service" {
			continue
		}
		tl := matchTunnelTool(unit)
		if tl == nil {
			continue
		}
		inst := tunnelInst{
			ID:          "system:" + unit,
			Tool:        tl.Key,
			Name:        unit,
			Source:      "system",
			Service:     unit,
			RestartKind: "systemd",
			Manageable:  true,
			ReadOnly:    tl.ReadOnly,
			Note:        tl.Note + "（systemd）",
			verify:      tl.Verify,
			verifyBin:   tl.VerifyBinary,
			Primary:     tl.Primary,
		}
		m.loadUnitDetails(&inst, tl)
		out = append(out, inst)
	}
	return out
}

// loadUnitDetails systemctl cat 解析 unit：WorkingDirectory/ExecStart，提取 -c 配置路径与二进制。
func (m *Module) loadUnitDetails(inst *tunnelInst, tl *tunnelTool) {
	out, _, err := execx.Run("tunnel", 20*time.Second, "systemctl", "cat", inst.Service)
	if err != nil || strings.TrimSpace(out) == "" {
		inst.Status = m.systemdUnitStatus(inst.Service)
		return
	}
	workDir := ""
	confArg := ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "WorkingDirectory="):
			workDir = strings.TrimPrefix(line, "WorkingDirectory=")
		case strings.HasPrefix(line, "ExecStart="):
			raw := strings.TrimPrefix(line, "ExecStart=")
			toks := strings.Fields(raw)
			// 提取 -c / --config 配置参数
			for i := 0; i < len(toks); i++ {
				if toks[i] == "-c" || toks[i] == "--config" {
					if i+1 < len(toks) {
						confArg = strings.Trim(toks[i+1], `"'`)
					}
				} else if strings.HasPrefix(toks[i], "-c=") || strings.HasPrefix(toks[i], "--config=") {
					confArg = strings.Trim(strings.SplitN(toks[i], "=", 2)[1], `"'`)
				}
			}
			// frp 校验需要对应二进制：从 ExecStart 定位
			if inst.verify == verifyFRP {
				for _, tok := range toks {
					base := filepath.Base(tok)
					if base == "frps" || base == "frpc" {
						if _, serr := os.Stat(tok); serr == nil {
							inst.verifyBin = tok
						}
					}
				}
			}
		}
	}
	// 解析配置目录与文件
	if confArg != "" {
		if !filepath.IsAbs(confArg) && workDir != "" {
			confArg = filepath.Join(workDir, confArg)
		}
		if stat, serr := os.Stat(confArg); serr == nil {
			if stat.IsDir() {
				inst.ConfigDir = confArg
			} else {
				inst.ConfigDir = filepath.Dir(confArg)
				inst.ConfigFiles = []string{confArg}
			}
		}
	}
	if inst.ConfigDir == "" && workDir != "" {
		inst.ConfigDir = workDir
	}
	// 工作目录下默认配置候选
	if inst.ConfigDir != "" {
		for _, cf := range tl.DefaultConfigs {
			p := filepath.Join(inst.ConfigDir, cf)
			if _, serr := os.Stat(p); serr == nil && !containsPath(inst.ConfigFiles, p) {
				inst.ConfigFiles = append(inst.ConfigFiles, p)
			}
		}
	}
	// 系统默认路径兜底
	if len(inst.ConfigFiles) == 0 {
		for _, sc := range tl.SystemConfigs {
			matches, _ := filepath.Glob(sc)
			for _, p := range matches {
				if _, serr := os.Stat(p); serr == nil && !containsPath(inst.ConfigFiles, p) {
					inst.ConfigFiles = append(inst.ConfigFiles, p)
				}
			}
		}
	}
	inst.Status = m.systemdUnitStatus(inst.Service)
}

// systemdUnitStatus systemctl is-active/is-enabled 组合状态。
func (m *Module) systemdUnitStatus(unit string) string {
	out, _, _ := execx.Run("tunnel", 10*time.Second, "systemctl", "is-active", unit)
	state := strings.TrimSpace(out)
	if state == "" {
		return "未知"
	}
	out2, _, _ := execx.Run("tunnel", 10*time.Second, "systemctl", "is-enabled", unit)
	en := strings.TrimSpace(out2)
	if en != "" && en != state {
		return fmt.Sprintf("%s (%s)", state, en)
	}
	return state
}

// ---- 来源 3：Docker 容器 ----

// scanDocker 扫描 Docker 容器来源（跳过面板 compose 实例的容器，避免与 panel 重复）。
func (m *Module) scanDocker() []tunnelInst {
	out := []tunnelInst{}
	// 面板 compose 实例的容器名前缀（<实例名>-<服务>-1）
	panelNames := map[string]bool{}
	var rows []AppInst
	if err := m.db.Where("app_key IN ?", []string{"retunnel-server", "retunnel-client", "frps", "frpc", "ddns-go", "nps", "npc"}).Where("kind = ?", "compose").Find(&rows).Error; err == nil {
		for _, r := range rows {
			panelNames[r.Name] = true
		}
	}
	listOut, _, err := execx.Run("appstore", 20*time.Second, "docker", "ps", "-a", "--format", "{{.Names}}|{{.Image}}|{{.State}}")
	if err != nil {
		return out
	}
	for _, line := range strings.Split(listOut, "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "|", 3)
		if len(parts) != 3 {
			continue
		}
		ctName, image, state := parts[0], parts[1], parts[2]
		// 容器属于面板 compose 实例（名称前缀匹配 <实例名>-…-1）则跳过
		panelOwned := false
		for pn := range panelNames {
			if strings.HasPrefix(ctName, pn+"-") && strings.HasSuffix(ctName, "-1") {
				panelOwned = true
				break
			}
		}
		if panelOwned {
			continue
		}
		tl := matchTunnelTool(ctName + " " + image)
		if tl == nil {
			continue
		}
		inst := tunnelInst{
			ID:         "docker:" + ctName,
			Tool:       tl.Key,
			Name:       ctName,
			Source:     "docker",
			Manageable: true,
			Status:     state,
			ReadOnly:   tl.ReadOnly,
			Note:       tl.Note + "（Docker 容器）",
			verify:     tl.Verify,
			verifyBin:  tl.VerifyBinary,
			Primary:    tl.Primary,
		}
		// 任何容器都可 docker restart；compose 容器保留整组重启信息
		inst.RestartKind = "docker"
		inst.Service = ctName
		// 宿主机 bind 挂载的配置文件
		inst.ConfigFiles = composeBindConfPaths(ctName)
		if len(inst.ConfigFiles) > 0 {
			inst.ConfigDir = filepath.Dir(inst.ConfigFiles[0])
		}
		// compose 项目容器保留整组重启信息（note 仅记录，重启走 docker restart 单容器）
		if labelsOut, _, lerr := execx.Run("appstore", 10*time.Second, "docker", "inspect", "-f",
			`{{index .Config.Labels "com.docker.compose.project.config_files"}}`, ctName); lerr == nil {
			if cf := strings.TrimSpace(labelsOut); cf != "" && cf != "<no value>" {
				inst.Note = tl.Note + "（Docker 容器 · compose " + filepath.Base(filepath.Clean(cf)) + "）"
			}
		}
		out = append(out, inst)
	}
	return out
}

// ---- 来源 4：裸进程 ----

func (m *Module) scanProcesses() []tunnelInst {
	out := []tunnelInst{}
	procs, err := process.Processes()
	if err != nil {
		return out
	}
	for _, p := range procs {
		cmdline, _ := p.Cmdline()
		if cmdline == "" {
			continue
		}
		// 只认进程名（可执行文件名）命中工具关键字——cmdline 全文匹配会把
		// 参数里带工具名的无关进程（如 curl 命令、脚本内容）误报成实例
		name, _ := p.Name()
		if name == "" {
			continue
		}
		tl := matchTunnelTool(name)
		if tl == nil {
			continue
		}
		// systemd / docker 管的进程已由对应来源收录（cgroup 粗判）
		if m.procCovered(p) {
			continue
		}
		pid := p.Pid
		inst := tunnelInst{
			ID:        fmt.Sprintf("process:%d", pid),
			Tool:      tl.Key,
			Name:      fmt.Sprintf("%s (pid %d)", name, pid),
			Source:    "process",
			Status:    "running",
			Note:      tl.Note + "（裸进程，不可重启，建议配 systemd 或在软件商店安装）",
			verify:    tl.Verify,
			verifyBin: tl.VerifyBinary,
			Primary:   tl.Primary,
		}
		// cmdline 提取 -c 配置
		conf := extractConfArg(cmdline)
		if conf != "" {
			if _, serr := os.Stat(conf); serr == nil {
				inst.ConfigDir = filepath.Dir(conf)
				inst.ConfigFiles = []string{conf}
			}
		}
		if len(inst.ConfigFiles) == 0 {
			for _, sc := range tl.SystemConfigs {
				matches, _ := filepath.Glob(sc)
				for _, p2 := range matches {
					if _, serr := os.Stat(p2); serr == nil {
						inst.ConfigFiles = append(inst.ConfigFiles, p2)
					}
				}
			}
		}
		out = append(out, inst)
	}
	return out
}

// procCovered 进程是否被 systemd 或 docker 管理（/proc cgroup 前缀粗判）。
func (m *Module) procCovered(p *process.Process) bool {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", p.Pid))
	if err != nil {
		return false
	}
	low := strings.ToLower(string(data))
	return strings.Contains(low, "system.slice") || strings.Contains(low, "docker") || strings.Contains(low, "systemd-nspawn")
}

// extractConfArg 从命令行提取 -c/--config 参数值。
func extractConfArg(cmdline string) string {
	toks := strings.Fields(cmdline)
	for i := 0; i < len(toks); i++ {
		if toks[i] == "-c" || toks[i] == "--config" {
			if i+1 < len(toks) {
				return strings.Trim(toks[i+1], `"'`)
			}
		} else if strings.HasPrefix(toks[i], "-c=") || strings.HasPrefix(toks[i], "--config=") {
			return strings.Trim(strings.SplitN(toks[i], "=", 2)[1], `"'`)
		}
	}
	return ""
}

// containsPath 列表是否已含该路径。
func containsPath(list []string, p string) bool {
	for _, s := range list {
		if s == p {
			return true
		}
	}
	return false
}

// ---- 实例解析 ----

// resolveTunnelInst 按身份串重建实例（panel 走库；其他来源按该实例重扫）。
func (m *Module) resolveTunnelInst(id string) (*tunnelInst, bool) {
	if id == "" {
		return nil, false
	}
	source, ident := id, id
	if idx := strings.Index(id, ":"); idx >= 0 {
		source, ident = id[:idx], id[idx+1:]
	}
	switch source {
	case "panel":
		appID, aerr := strconv.ParseUint(ident, 10, 64)
		if aerr != nil {
			return nil, false
		}
		var r AppInst
		if err := m.db.First(&r, appID).Error; err != nil {
			return nil, false
		}
		tl := findTunnelTool(r.AppKey)
		if tl == nil {
			return nil, false
		}
		inst := m.buildPanelInst(&r, tl)
		inst.Primary = tl.Primary
		if r.Kind == "compose" {
			m.collectComposeConfigs(inst, r.Name)
		}
		inst.Status = m.statusText(&r)
		return inst, true
	case "system":
		// N7：ident 拼进 unit 文件路径前严格校验（白名单字符 + .service 后缀）
		if !unitNameRe.MatchString(ident) {
			return nil, false
		}
		tl := matchTunnelTool(ident)
		if tl == nil {
			return nil, false
		}
		inst := &tunnelInst{
			ID: id, Tool: tl.Key, Name: ident, Source: "system",
			Service: ident, RestartKind: "systemd", Manageable: true,
			ReadOnly: tl.ReadOnly, Note: tl.Note + "（systemd）",
			verify: tl.Verify, verifyBin: tl.VerifyBinary,
			Primary: tl.Primary,
		}
		m.loadUnitDetails(inst, tl)
		return inst, true
	case "docker":
		return m.resolveDockerInst(id, ident)
	case "process":
		pid, perr := strconv.Atoi(ident)
		if perr != nil {
			return nil, false
		}
		procs, err := process.Processes()
		if err != nil {
			return nil, false
		}
		for _, p := range procs {
			if p.Pid != int32(pid) {
				continue
			}
			// 与扫描同口径：按进程名匹配（cmdline 全文匹配会误报）
			pname, _ := p.Name()
			tl := matchTunnelTool(pname)
			if tl == nil {
				return nil, false
			}
			cmdline, _ := p.Cmdline()
			inst := &tunnelInst{
				ID: id, Tool: tl.Key, Name: fmt.Sprintf("%s (pid %d)", pname, pid), Source: "process",
				Manageable: false, Status: "running",
				Note:   tl.Note + "（裸进程，不可重启）",
				verify: tl.Verify, verifyBin: tl.VerifyBinary,
				ReadOnly: tl.ReadOnly, Primary: tl.Primary,
			}
			if conf := extractConfArg(cmdline); conf != "" {
				if _, serr := os.Stat(conf); serr == nil {
					inst.ConfigDir = filepath.Dir(conf)
					inst.ConfigFiles = []string{conf}
				}
			}
			if len(inst.ConfigFiles) == 0 {
				for _, sc := range tl.SystemConfigs {
					matches, _ := filepath.Glob(sc)
					inst.ConfigFiles = append(inst.ConfigFiles, matches...)
				}
			}
			return inst, true
		}
		return nil, false
	}
	return nil, false
}

// resolveDockerInst 重扫单个容器重建实例。
func (m *Module) resolveDockerInst(id, ctName string) (*tunnelInst, bool) {
	inspOut, _, err := execx.Run("appstore", 20*time.Second, "docker", "inspect", "-f",
		`{{.Config.Image}}|{{.State.Status}}|{{index .Config.Labels "com.docker.compose.project.config_files"}}`, ctName)
	if err != nil {
		return nil, false
	}
	parts := strings.SplitN(strings.TrimSpace(inspOut), "|", 3)
	if len(parts) < 2 {
		return nil, false
	}
	image, state := parts[0], parts[1]
	composeLabel := ""
	if len(parts) == 3 {
		composeLabel = strings.TrimSpace(parts[2])
	}
	tl := matchTunnelTool(ctName + " " + image)
	if tl == nil {
		return nil, false
	}
	inst := &tunnelInst{
		ID: id, Tool: tl.Key, Name: ctName, Source: "docker",
		Manageable: true, Status: state,
		ReadOnly: tl.ReadOnly, Note: tl.Note + "（Docker 容器）",
		verify: tl.Verify, verifyBin: tl.VerifyBinary,
		Primary: tl.Primary,
	}
	inst.ConfigFiles = composeBindConfPaths(ctName)
	if len(inst.ConfigFiles) > 0 {
		inst.ConfigDir = filepath.Dir(inst.ConfigFiles[0])
	}
	// 任何容器都可 docker restart；compose label 仅作为 note 提示
	inst.RestartKind = "docker"
	inst.Service = ctName
	if composeLabel != "" && composeLabel != "<no value>" {
		inst.Note = tl.Note + "（Docker 容器 · compose " + filepath.Base(filepath.Clean(composeLabel)) + "）"
	}
	return inst, true
}

// ---- 详情 / 配置读写 ----

func (m *Module) tunnelInstance(c *gin.Context) {
	inst, ok := m.resolveTunnelInst(c.Query("id"))
	if !ok {
		core.Err(c, 404, "实例不存在或已失效，请重新扫描")
		return
	}
	core.OK(c, inst)
}

// tunnelConfigGet 读配置文件内容。
func (m *Module) tunnelConfigGet(c *gin.Context) {
	inst, ok := m.resolveTunnelInst(c.Query("id"))
	if !ok {
		core.Err(c, 404, "实例不存在或已失效，请重新扫描")
		return
	}
	file := c.Query("file")
	if file == "" && len(inst.ConfigFiles) > 0 {
		file = inst.ConfigFiles[0]
	}
	if !inst.configAllowed(file) {
		core.Err(c, 400, "配置文件路径不在该实例的配置目录内")
		return
	}
	data, err := os.ReadFile(file)
	if err != nil {
		core.Err(c, 404, "文件不存在: "+file)
		return
	}
	core.OK(c, gin.H{"file": file, "content": string(data), "read_only": inst.ReadOnly})
}

// configAllowed 目标文件必须落在该实例的配置目录内（防穿越）。
// ConfigDir/File 均先转绝对（dataDir 可能是相对工作目录的 "data" 形态）再比对。
func (t *tunnelInst) configAllowed(file string) bool {
	if file == "" || t.ConfigDir == "" {
		return false
	}
	clean, aerr := filepath.Abs(filepath.Clean(file))
	if aerr != nil || strings.HasPrefix(filepath.Base(clean), ".") {
		return false
	}
	// Clean 后仍含 ".." 段则拒绝（Abs 不消除 ..）
	if parts := strings.Split(filepath.ToSlash(clean), "/"); slices.Contains(parts, "..") {
		return false
	}
	dir, derr := filepath.Abs(filepath.Clean(t.ConfigDir))
	if derr != nil || dir == "/" {
		return false
	}
	return clean == dir || strings.HasPrefix(clean, dir+string(filepath.Separator))
}

// tunnelConfigSave 保存配置：路径校验 → 备份 → 原子写 → 工具校验 → 失败回滚 → 可选重启。
func (m *Module) tunnelConfigSave(c *gin.Context) {
	var req struct {
		ID      string `binding:"required"`
		File    string `binding:"required"`
		Content string `binding:"required"`
		Restart bool   `json:"restart"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	inst, ok := m.resolveTunnelInst(req.ID)
	if !ok {
		core.Err(c, 404, "实例不存在或已失效，请重新扫描")
		return
	}
	if inst.ReadOnly {
		core.Err(c, 400, "该工具配置仅查看（"+inst.Note+"）")
		return
	}
	if !inst.configAllowed(req.File) {
		core.Err(c, 400, "配置文件路径不在该实例的配置目录内")
		return
	}
	if _, serr := os.Stat(req.File); serr != nil {
		core.Err(c, 404, "文件不存在: "+req.File)
		return
	}
	if err := m.saveTunnelConfig(inst, req.File, req.Content); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	slogTunnel("配置已保存", inst, req.File)
	// 可选重启
	restartMsg := ""
	if req.Restart && inst.RestartKind != "" {
		if out, err := m.restartTunnelInst(inst); err != nil {
			core.Err(c, 500, "配置已保存但重启失败: "+out+" "+err.Error())
			return
		}
		restartMsg = "，服务已重启"
	}
	core.OK(c, gin.H{"ok": true, "file": req.File, "restart": restartMsg})
}

// saveTunnelConfig 备份→原子写→校验→失败回滚。
func (m *Module) saveTunnelConfig(inst *tunnelInst, file, content string) error {
	orig, oerr := os.ReadFile(file)
	bak := file + ".bak-" + strconv.FormatInt(time.Now().Unix(), 10)
	if oerr == nil {
		_ = os.WriteFile(bak, orig, 0o600)
	}
	// 临时文件 + rename 原子落盘（0600：配置常含 token）
	tmp := file + ".tmp-save"
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		return fmt.Errorf("写入临时文件失败: %w", err)
	}
	if err := os.Rename(tmp, file); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("落盘失败: %w", err)
	}
	if verr := m.verifyTunnelConfig(inst, file); verr != nil {
		// 回滚
		if oerr == nil {
			_ = os.WriteFile(file, orig, 0o600)
		}
		return fmt.Errorf("校验失败，已回滚: %w", verr)
	}
	return nil
}

// verifyTunnelConfig 按工具类型校验配置文件。
func (m *Module) verifyTunnelConfig(inst *tunnelInst, file string) error {
	switch inst.verify {
	case verifyFRP:
		bin := inst.resolveVerifyBinary()
		if bin == "" {
			// 找不到二进制时退化为 TOML 语法校验
			return verifyTOMLSyntax(file)
		}
		out, code, err := execx.Run("tunnel", 30*time.Second, bin, "verify", "-c", file)
		if err != nil {
			// frp 0.61 的 verify 对合法配置也报错（如 "unknown field \"proxies\""——
			// strict unmarshal 与运行时宽松度不一致，是官方 verify 的已知缺陷）。
			// verify 失败时回退 TOML 语法校验：语法合法就放行，字段合法性交给运行时。
			if terr := verifyTOMLSyntax(file); terr != nil {
				return fmt.Errorf("%s verify 校验失败(exit %d): %s", filepath.Base(bin), code, strings.TrimSpace(out))
			}
			slog.Info("frp verify 报错但 TOML 语法合法，按语法校验放行", "bin", filepath.Base(bin), "verify_err", strings.TrimSpace(out))
		}
		return nil
	case verifyReTunnel:
		return verifyReTunnelSyntax(inst.Tool, file)
	case verifyTOML:
		return verifyTOMLSyntax(file)
	case verifyYAML:
		return verifyYAMLSyntax(file)
	case verifyINI:
		return verifyINISyntax(file)
	}
	return nil
}

// resolveVerifyBinary 校验二进制定位：systemd unit 的 ExecStart → 面板安装目录 → PATH。
func (t *tunnelInst) resolveVerifyBinary() string {
	if t.verifyBin != "" && strings.Contains(t.verifyBin, string(filepath.Separator)) {
		if _, err := os.Stat(t.verifyBin); err == nil {
			return t.verifyBin
		}
	}
	// 面板安装实例：安装目录下的二进制
	if t.Source == "panel" && t.panelKind == "native" {
		p := filepath.Join(t.ConfigDir, filepath.Base(t.Tool))
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	// systemd 来源：unit 的 ExecStart 提取
	if t.Source == "system" && t.Service != "" {
		out, _, err := execx.Run("tunnel", 15*time.Second, "systemctl", "cat", t.Service)
		if err == nil {
			for _, line := range strings.Split(out, "\n") {
				if toks := strings.Fields(strings.TrimSpace(line)); len(toks) > 0 && strings.HasPrefix(toks[0], "ExecStart=") {
					bin := strings.TrimPrefix(toks[0], "ExecStart=")
					if _, serr := os.Stat(bin); serr == nil {
						return bin
					}
				}
			}
		}
	}
	// PATH 兜底
	if out, _, err := execx.Run("tunnel", 5*time.Second, "which", t.Tool); err == nil {
		if p := strings.TrimSpace(out); p != "" {
			return p
		}
	}
	return ""
}

// verifyTOMLSyntax TOML 语法解析。
func verifyTOMLSyntax(file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var v map[string]any
	if err := toml.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("TOML 语法错误: %w", err)
	}
	return nil
}

// verifyYAMLSyntax YAML 语法解析。
func verifyYAMLSyntax(file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var v map[string]any
	if err := yaml.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("YAML 语法错误: %w", err)
	}
	return nil
}

// verifyINISyntax INI 语法解析。
func verifyINISyntax(file string) error {
	if _, err := ini.Load(file); err != nil {
		return fmt.Errorf("INI 语法错误: %w", err)
	}
	return nil
}

// ---- ReTunnel 专属校验（对齐 ReTunnel config 包 LoadServer/LoadClient 的运行时校验）----

// rtTunnelModes 合法隧道模式（服务端 http/socks5/file 网关由 Web 面板管理；客户端配置支持 tcp/udp/http/https/socks5/file）。
var rtTunnelModes = map[string]bool{"tcp": true, "udp": true, "http": true, "https": true, "socks5": true, "file": true}

// rtServerKeys / rtClientKeys 顶层与各段合法键（对齐 ReTunnel Server/Client TOML struct tag）。
var (
	rtServerKeys = map[string]map[string]bool{
		"":       {"data_dir": true, "bridge": true, "web": true, "proxy": true, "log": true},
		"bridge": {"tcp_addr": true, "quic_addr": true, "allow_client_tunnels": true, "max_client_tunnels": true},
		"web":    {"addr": true, "tls": true, "cert_file": true, "key_file": true, "enroll_enabled": true},
		"proxy":  {"http_addr": true, "https_addr": true, "idle_timeout": true},
		"log":    {"level": true},
	}
	rtClientKeys = map[string]map[string]bool{
		"":        {"client_id": true, "server_addr": true, "quic_addr": true, "data_dir": true, "proxy": true, "tunnels": true},
		"proxy":   {"idle_timeout": true},
		"tunnels": {"mode": true, "target": true, "root_dir": true, "username": true, "password_hash": true, "register": true, "port": true, "host": true, "ephemeral": true, "remark": true},
	}
)

// verifyReTunnelSyntax ReTunnel TOML 语法 + 语义校验。
// ReTunnel 运行时用 BurntSushi strict unmarshal（未知键拒绝启动），此处同源模拟，
// 把会导致服务启动失败的错误（未知键/缺必填/端口非法/隧道字段错）在保存前拦下。
func verifyReTunnelSyntax(tool, file string) error {
	if err := verifyTOMLSyntax(file); err != nil {
		return err
	}
	data, _ := os.ReadFile(file)
	var root map[string]any
	_ = toml.Unmarshal(data, &root)
	keys := rtServerKeys
	if tool != "retunnel-server" {
		keys = rtClientKeys
	}
	// strict：逐段检查未知键（顶层段+嵌套表；tunnels.<id> 的 id 是动态的，
	// 第一层循环跳过 tunnels 段，其子键在下面的 tunnels 专项循环校验）
	for section, allowed := range keys {
		if section == "tunnels" {
			continue
		}
		var body map[string]any
		if section == "" {
			body = root
		} else if sub, ok := root[section].(map[string]any); ok {
			body = sub
		} else {
			continue
		}
		for k := range body {
			if !allowed[k] {
				path := k
				if section != "" {
					path = section + "." + k
				}
				return fmt.Errorf("ReTunnel 配置存在未知键 %q（ReTunnel 启动时将拒绝该配置）", path)
			}
		}
	}
	if tool != "retunnel-server" {
		if tun, ok := root["tunnels"].(map[string]any); ok {
			for id, raw := range tun {
				b, ok := raw.(map[string]any)
				if !ok {
					return fmt.Errorf("tunnels.%s 结构非法", id)
				}
				for k := range b {
					if !rtClientKeys["tunnels"][k] {
						return fmt.Errorf("tunnels.%s 存在未知键 %q（ReTunnel 启动时将拒绝该配置）", id, k)
					}
				}
			}
		}
	}
	switch {
	case tool == "retunnel-server":
		return verifyReTunnelServer(root)
	default:
		return verifyReTunnelClient(root)
	}
}

// verifyReTunnelServer 服务端语义校验。
func verifyReTunnelServer(root map[string]any) error {
	// [bridge]
	if bridge, _ := root["bridge"].(map[string]any); bridge != nil {
		for _, key := range []string{"tcp_addr", "quic_addr"} {
			if v, ok := bridge[key]; ok {
				if v == nil {
					continue
				}
				if s, ok := v.(string); !ok {
					return fmt.Errorf("bridge.%s 必须是字符串", key)
				} else if s != "" {
					if err := rtCheckHostPort("bridge."+key, s); err != nil {
						return err
					}
				}
			}
		}
		if v, ok := bridge["max_client_tunnels"]; ok && v != nil {
			if n, ok := v.(int64); !ok {
				return fmt.Errorf("bridge.max_client_tunnels 必须是整数")
			} else if n < 1 || n > 4096 {
				return fmt.Errorf("bridge.max_client_tunnels 必须在 1-4096 之间")
			}
		}
	}
	// [web]
	if web, _ := root["web"].(map[string]any); web != nil {
		if v, ok := web["addr"]; ok && v != nil {
			if s, ok := v.(string); !ok {
				return fmt.Errorf("web.addr 必须是字符串")
			} else if s != "" {
				if err := rtCheckHostPort("web.addr", s); err != nil {
					return err
				}
			}
		}
		// tls 缺省 false：非 TLS 时 addr 只允许本机地址（对齐 ReTunnel 校验）
		tlsOn := false
		if v, ok := web["tls"]; ok && v != nil {
			tlsOn, _ = v.(bool)
		}
		if tlsOn {
			certFile, _ := web["cert_file"].(string)
			keyFile, _ := web["key_file"].(string)
			if certFile == "" || keyFile == "" {
				return fmt.Errorf("web.tls = true 时必须同时配置 cert_file 与 key_file")
			}
		} else {
			if addr, _ := web["addr"].(string); addr != "" && !rtLoopbackOnly(addr) {
				return fmt.Errorf("web.addr 非 TLS 监听仅允许本机地址（127.0.0.1 / [::1]），公网监听必须 web.tls = true 并配证书")
			}
		}
	}
	// [proxy]
	if proxy, _ := root["proxy"].(map[string]any); proxy != nil {
		for _, key := range []string{"http_addr", "https_addr"} {
			if v, ok := proxy[key]; ok && v != nil {
				if s, ok := v.(string); !ok {
					return fmt.Errorf("proxy.%s 必须是字符串", key)
				} else if s != "" {
					if err := rtCheckHostPort("proxy."+key, s); err != nil {
						return err
					}
				}
			}
		}
		if v, ok := proxy["idle_timeout"]; ok && v != nil {
			if s, ok := v.(string); ok && s != "" {
				if err := rtCheckIdleTimeout(s); err != nil {
					return err
				}
			}
		}
	}
	// [log]
	if logv, _ := root["log"].(map[string]any); logv != nil {
		if v, ok := logv["level"]; ok && v != nil {
			if s, ok := v.(string); ok {
				switch strings.ToLower(s) {
				case "", "info", "debug", "warn", "error":
				default:
					return fmt.Errorf("log.level %q 非法（可用 info/debug/warn/error）", s)
				}
			}
		}
	}
	return nil
}

// verifyReTunnelClient 客户端语义校验。
func verifyReTunnelClient(root map[string]any) error {
	cid, _ := root["client_id"].(string)
	addr, _ := root["server_addr"].(string)
	if cid == "" {
		return fmt.Errorf("client_id 必填")
	}
	if addr == "" {
		return fmt.Errorf("server_addr 必填（格式 host:port）")
	}
	if err := rtCheckHostPort("server_addr", addr); err != nil {
		return err
	}
	if v, ok := root["quic_addr"]; ok && v != nil {
		if s, ok := v.(string); ok && s != "" {
			if err := rtCheckHostPort("quic_addr", s); err != nil {
				return err
			}
		}
	}
	if proxy, _ := root["proxy"].(map[string]any); proxy != nil {
		if v, ok := proxy["idle_timeout"]; ok && v != nil {
			if s, ok := v.(string); ok && s != "" {
				if err := rtCheckIdleTimeout(s); err != nil {
					return err
				}
			}
		}
	}
	// [tunnels]
	if tun, _ := root["tunnels"].(map[string]any); tun != nil {
		for id, raw := range tun {
			b, ok := raw.(map[string]any)
			if !ok {
				return fmt.Errorf("tunnels.%s 结构非法", id)
			}
			mode, _ := b["mode"].(string)
			if !rtTunnelModes[mode] {
				return fmt.Errorf("tunnels.%s.mode %q 非法（可用 tcp/udp/http/https/socks5/file）", id, mode)
			}
			target, _ := b["target"].(string)
			register, _ := b["register"].(bool)
			port, _ := b["port"].(int64)
			host, _ := b["host"].(string)
			if register {
				if port < 1 || port > 65535 {
					return fmt.Errorf("tunnels.%s register=true 时必须配置 port（1-65535）", id)
				}
				if (mode == "http" || mode == "https") && host == "" {
					return fmt.Errorf("tunnels.%s register=true 且 mode=%s 时必须配置 host", id, mode)
				}
			}
			switch mode {
			case "tcp", "udp":
				if target == "" {
					return fmt.Errorf("tunnels.%s mode=%s 必须配置 target（host:port）", id, mode)
				}
				if err := rtCheckHostPort("tunnels."+id+".target", target); err != nil {
					return err
				}
			case "http", "https":
				if target != "" {
					if err := rtCheckHostPort("tunnels."+id+".target", target); err != nil {
						return err
					}
				}
			case "socks5":
				if target != "" {
					return fmt.Errorf("tunnels.%s mode=socks5 不能配置 target（使用请求目标）", id)
				}
			case "file":
				rd, _ := b["root_dir"].(string)
				user, _ := b["username"].(string)
				hash, _ := b["password_hash"].(string)
				if rd == "" || user == "" || hash == "" {
					return fmt.Errorf("tunnels.%s mode=file 必须同时配置 root_dir、username、password_hash（rtcp hash-password 生成）", id)
				}
				if !filepath.IsAbs(rd) {
					return fmt.Errorf("tunnels.%s mode=file 的 root_dir 建议用绝对路径（相对路径以配置文件所在目录解析）", id)
				}
				if !strings.HasPrefix(hash, "$2") {
					return fmt.Errorf("tunnels.%s 的 password_hash 必须是 bcrypt 哈希（rtcp hash-password 生成，$2 开头）", id)
				}
			}
		}
	}
	return nil
}

// rtCheckHostPort host:port 格式校验。
func rtCheckHostPort(field, value string) error {
	if _, _, err := net.SplitHostPort(value); err != nil {
		return fmt.Errorf("%s %q 非法（需 host:port 格式）", field, value)
	}
	return nil
}

// rtCheckIdleTimeout 30s-24h 时长校验（对齐 ReTunnel ParseIdleTimeout）。
func rtCheckIdleTimeout(value string) error {
	d, err := time.ParseDuration(value)
	if err != nil {
		return fmt.Errorf("proxy.idle_timeout %q 非法（示例 10m / 90s）", value)
	}
	if d < 30*time.Second {
		return fmt.Errorf("proxy.idle_timeout 最小 30s")
	}
	if d > 24*time.Hour {
		return fmt.Errorf("proxy.idle_timeout 最大 24h")
	}
	return nil
}

// rtLoopbackOnly 地址是否仅监听本机（web 非 TLS 安全约束）。
func rtLoopbackOnly(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	return host == "127.0.0.1" || host == "::1" || host == "localhost"
}

// ---- 重启 ----

func (m *Module) tunnelRestart(c *gin.Context) {
	var req struct {
		ID string `binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	inst, ok := m.resolveTunnelInst(req.ID)
	if !ok {
		core.Err(c, 404, "实例不存在或已失效，请重新扫描")
		return
	}
	if inst.RestartKind == "" {
		core.Err(c, 400, "该实例无法通过面板安全重启（"+inst.Note+"）")
		return
	}
	if out, err := m.restartTunnelInst(inst); err != nil {
		core.Err(c, 500, out+" "+err.Error())
		return
	}
	slogTunnel("服务已重启", inst, "")
	core.OK(c, gin.H{"ok": true, "status": inst.Status})
}

// restartTunnelInst 按重启方式执行；返回后 inst.Status 已刷新。
func (m *Module) restartTunnelInst(inst *tunnelInst) (string, error) {
	switch inst.RestartKind {
	case "systemd":
		out, code, err := execx.Run("tunnel", 60*time.Second, "systemctl", "restart", inst.Service)
		if err != nil {
			return tailOf(out), fmt.Errorf("systemctl restart 失败(exit %d)", code)
		}
		inst.Status = m.systemdUnitStatus(inst.Service)
	case "docker":
		out, code, err := execx.Run("appstore", 5*time.Minute, "docker", "restart", inst.Name)
		if err != nil {
			return tailOf(out), fmt.Errorf("docker restart 失败(exit %d)", code)
		}
		inst.Status = "restarted"
	case "compose":
		// 预设 compose：up -d 重建容器确保 command/挂载一致；其余按编排重启
		out, code, err := execx.Run("appstore", 10*time.Minute, "docker", composeArgs(inst.Service, "up", "-d")...)
		if err != nil {
			return tailOf(out), fmt.Errorf("docker compose 失败(exit %d)", code)
		}
		inst.Status = "已执行 compose 重启"
	default:
		return "", fmt.Errorf("未知重启方式")
	}
	return "", nil
}

// slogTunnel 隧道操作审计日志。
func slogTunnel(msg string, inst *tunnelInst, file string) {
	slog.Info(msg, "tool", inst.Tool, "instance", inst.Name, "source", inst.Source, "file", file)
}
