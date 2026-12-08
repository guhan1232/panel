// Package firewall 防火墙管理：宝塔式端口规则（协议/端口段/来源/策略/方向/备注），
// 规则以面板数据库为准（导入/导出/同步），应用到 ufw 或 firewalld；支持 Web 一键安装与端口防扫描。
package firewall

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
)

var portSpecRe = regexp.MustCompile(`^\d+(-\d+)?(,\d+(-\d+)?)*$`)

// 命令执行边界，离线测试使用替身，绝不触碰宿主防火墙。
var runFirewall = execx.Run

func validateDirection(r *FirewallRule, tool string) error {
	if r.Direction != "" && r.Direction != "in" && r.Direction != "out" {
		return fmt.Errorf("方向须为 in/out: %s", r.Direction)
	}
	if tool != "ufw" && tool != "firewalld" {
		return fmt.Errorf("不支持的防火墙: %s", tool)
	}
	if tool == "firewalld" && r.Direction == "out" {
		return fmt.Errorf("firewalld 暂不支持出站方向 out，未执行任何规则命令")
	}
	return nil
}

// panelListen 面板监听地址（install/sync 时防自锁放行）。
var panelListen string

// FirewallRule 面板托管的防火墙规则（导入导出与同步的权威来源）。
type FirewallRule struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Protocol  string    `gorm:"size:8" json:"protocol"`  // tcp | udp
	Ports     string    `gorm:"size:128" json:"ports"`   // 80,88,90-99（入参原样）
	Source    string    `gorm:"size:64" json:"source"`   // 空=所有IP，或 IP/CIDR
	Action    string    `gorm:"size:8" json:"action"`    // accept | deny
	Direction string    `gorm:"size:8" json:"direction"` // in | out
	Remark    string    `gorm:"size:128" json:"remark"`
	Auto      bool      `json:"auto"`               // 系统生成（防扫描预置等）
	Applied   string    `gorm:"type:text" json:"-"` // 已执行命令（删除/同步重放用）
	CreatedAt time.Time `json:"created_at"`
}

func (FirewallRule) TableName() string { return "firewall_rules" }

var dbh *gorm.DB

func Register(api gin.IRouter, listen string, gdb *gorm.DB) {
	panelListen = listen
	dbh = gdb
	if err := gdb.AutoMigrate(&FirewallRule{}); err != nil {
		slog.Warn("防火墙规则表迁移失败", "err", err)
	}
	g := api.Group("/firewall")
	g.GET("/status", status)
	g.GET("/rules", listRules)
	g.POST("/rule", addRule)
	g.DELETE("/rule/:id", delRule)
	g.POST("/rules/import", importRules)
	g.GET("/rules/export", exportRules)
	g.POST("/sync", syncRules)
	g.POST("/anti-scan", antiScan)
	g.POST("/switch", switchFw)
	g.POST("/install", install)
}

// detect 结果缓存：防火墙工具在面板运行期不变，缓存避免每次状态查询/规则操作
// 都重复执行 --version 探测命令（开关与刷新延迟的主要来源之一）。TTL 兜底，
// 一键安装成功后 resetDetect 立即失效，让新装工具被识别。
var (
	detectMu   sync.RWMutex
	detectTool string
	detectErr  error
	detectAt   time.Time
)

const detectTTL = 5 * time.Minute

func detect() (string, error) {
	detectMu.RLock()
	if detectTool != "" || detectErr != nil {
		tool, err, at := detectTool, detectErr, detectAt
		detectMu.RUnlock()
		if at.Add(detectTTL).After(time.Now()) {
			return tool, err
		}
	} else {
		detectMu.RUnlock()
	}
	detectMu.Lock()
	defer detectMu.Unlock()
	// 双重检查：并发探测时另一协程可能已完成
	if (detectTool != "" || detectErr != nil) && detectAt.Add(detectTTL).After(time.Now()) {
		return detectTool, detectErr
	}
	if out, _, err := runFirewall("firewall", 10*time.Second, "ufw", "--version"); err == nil && strings.Contains(out, "ufw") {
		detectTool, detectErr, detectAt = "ufw", nil, time.Now()
		return "ufw", nil
	}
	if _, _, err := runFirewall("firewall", 10*time.Second, "firewall-cmd", "--version"); err == nil {
		detectTool, detectErr, detectAt = "firewalld", nil, time.Now()
		return "firewalld", nil
	}
	detectTool, detectErr, detectAt = "", fmt.Errorf("未检测到 ufw 或 firewalld（可在防火墙页一键安装；云服务器的安全组在云控制台管理）"), time.Now()
	return "", detectErr
}

// resetDetect 清除探测缓存（安装防火墙后调用，使新工具立即被识别）。
func resetDetect() {
	detectMu.Lock()
	detectTool, detectErr, detectAt = "", nil, time.Time{}
	detectMu.Unlock()
}

// detectPM 探测包管理器（debian→apt，rhel→dnf/yum）。
func detectPM() (string, error) {
	if _, _, err := runFirewall("firewall", 5*time.Second, "apt-get", "--version"); err == nil {
		return "apt", nil
	}
	if _, _, err := runFirewall("firewall", 5*time.Second, "dnf", "--version"); err == nil {
		return "dnf", nil
	}
	if _, _, err := runFirewall("firewall", 5*time.Second, "yum", "--version"); err == nil {
		return "yum", nil
	}
	return "", fmt.Errorf("未识别的包管理器（仅支持 apt/dnf/yum 系发行版）")
}

// panelPort 从监听地址取端口（用于防自锁放行）。
func panelPort() string {
	p := panelListen
	if idx := strings.LastIndex(p, ":"); idx >= 0 {
		p = p[idx+1:]
	}
	if p == "" || p == "0" {
		return "27958"
	}
	return p
}

func status(c *gin.Context) {
	antiScan := core.GetSetting(dbh, KAntiScan) == "1"
	tool, err := detect()
	if err != nil {
		// 云服务器场景兜底：云镜像普遍未装 ufw/firewalld，但平台层有云安全组、
		// 系统层常有 nftables/iptables 在生效——如实上报，避免误判"服务器没有防火墙"。
		native, nativeOn := detectNative()
		core.OK(c, gin.H{
			"tool": "none", "enabled": false, "anti_scan": antiScan,
			"message":       err.Error(),
			"native_tool":   native,
			"native_active": nativeOn,
			// 本机无任何生效防火墙规则 → 所有端口在本机层面直接放行（直通）。
			// 这是未装防火墙云机的常态，前端据此展示正常态而非红色警示。
			"direct_open": !nativeOn,
			"cloud":       detectCloud(),
		})
		return
	}
	enabled := false

	if tool == "ufw" {
		out, _, _ := runFirewall("firewall", 10*time.Second, "ufw", "status")
		enabled = strings.Contains(out, "Status: active")
	} else {
		out, _, err := runFirewall("firewall", 10*time.Second, "firewall-cmd", "--state")
		enabled = err == nil && strings.TrimSpace(out) == "running"
	}
	core.OK(c, gin.H{"tool": tool, "enabled": enabled, "anti_scan": antiScan})
}

// switchFw 启用/关闭防火墙（ufw enable/disable；firewalld 服务启停）。
// 启用前防自锁：先放行 SSH（实际端口）与面板端口，与一键安装同策略。
func switchFw(c *gin.Context) {
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Enabled == nil {
		core.Err(c, 400, "参数 enabled 必填")
		return
	}
	tool, err := detect()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	var out string
	var code int
	if *req.Enabled {
		sshPorts := detectSSHPorts()
		if tool == "ufw" {
			// OBS-11：防自锁放行逐条核验——任一失败即中止启用（此时 ufw 尚未 enable，
			// 无自锁风险）；不能带着放行失败继续 enable 切断 SSH/面板。
			for _, p := range sshPorts {
				_, acode, aerr := runFirewall("firewall", 15*time.Second, "ufw", "allow", p+"/tcp")
				if aerr != nil || acode != 0 {
					core.Err(c, 500, fmt.Sprintf("放行 SSH 端口 %s 失败(exit %d)，已取消启用以避免自锁", p, acode))
					return
				}
			}
			_, acode, aerr := runFirewall("firewall", 15*time.Second, "ufw", "allow", panelPort()+"/tcp")
			if aerr != nil || acode != 0 {
				core.Err(c, 500, fmt.Sprintf("放行面板端口 %s 失败(exit %d)，已取消启用以避免自锁", panelPort(), acode))
				return
			}
			out, code, err = runFirewall("firewall", 60*time.Second, "ufw", "--force", "enable")
		} else {
			out, code, err = runFirewall("firewall", 60*time.Second, "sh", "-c", "systemctl enable --now firewalld")
			if err == nil && code == 0 {
				// 防自锁端口一次性批量放行（一条 firewall-cmd 携带全部 --add-port + 单次 reload），
				// 逐条串行会为每个端口各起一次进程并各等一次锁，是开关卡顿的主要来源。
				args := make([]string, 0, len(sshPorts)+2)
				args = append(args, "--permanent")
				for _, p := range sshPorts {
					args = append(args, "--add-port="+p+"/tcp")
				}
				args = append(args, "--add-port="+panelPort()+"/tcp")
				// OBS-11：放行或 reload 失败必须回滚停用——服务已启用而管理端口未放行
				// 是最危险的自锁状态，不能把失败响应成"已放行"。
				_, acode, aerr := runFirewall("firewall", 30*time.Second, "firewall-cmd", args...)
				if aerr != nil || acode != 0 {
					_, _, _ = runFirewall("firewall", 60*time.Second, "sh", "-c", "systemctl disable --now firewalld")
					core.Err(c, 500, fmt.Sprintf("放行 SSH(%s)/面板(%s) 失败(exit %d)，已停用 firewalld 防自锁，请排查后重试",
						strings.Join(sshPorts, "/"), panelPort(), acode))
					return
				}
				_, acode, aerr = runFirewall("firewall", 30*time.Second, "firewall-cmd", "--reload")
				if aerr != nil || acode != 0 {
					_, _, _ = runFirewall("firewall", 60*time.Second, "sh", "-c", "systemctl disable --now firewalld")
					core.Err(c, 500, "规则重载失败，已停用 firewalld 防自锁；请排查后再启用")
					return
				}
			}
		}
		if err != nil || code != 0 {
			core.Err(c, 500, fmt.Sprintf("启用 %s 失败(exit %d): %s（已放行 SSH %s 与面板端口 %s）", tool, code, out, strings.Join(sshPorts, "/"), panelPort()))
			return
		}
		core.OK(c, gin.H{"enabled": true, "tool": tool, "message": fmt.Sprintf("防火墙已启用（已放行 SSH %s 与面板端口 %s）", strings.Join(sshPorts, "/"), panelPort())})
		return
	}
	if tool == "ufw" {
		out, code, err = runFirewall("firewall", 60*time.Second, "ufw", "disable")
	} else {
		out, code, err = runFirewall("firewall", 60*time.Second, "sh", "-c", "systemctl disable --now firewalld")
	}
	if err != nil || code != 0 {
		core.Err(c, 500, fmt.Sprintf("关闭 %s 失败(exit %d): %s", tool, code, out))
		return
	}
	core.OK(c, gin.H{"enabled": false, "tool": tool, "message": "防火墙已关闭"})
}

// ---- 端口规格展开：80,88,90-99 → ["80,88", "90:99"]（ufw 形式）----

func expandGroups(spec string) ([]string, error) {
	spec = strings.ReplaceAll(spec, "，", ",")
	tokens := strings.Split(spec, ",")
	var singles, ranges []string
	for _, t := range tokens {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if strings.Contains(t, "-") {
			parts := strings.SplitN(t, "-", 2)
			lo, err1 := strconv.Atoi(parts[0])
			hi, err2 := strconv.Atoi(parts[1])
			if err1 != nil || err2 != nil || lo < 1 || hi > 65535 || lo > hi {
				return nil, fmt.Errorf("端口范围 %s 无效", t)
			}
			ranges = append(ranges, fmt.Sprintf("%d:%d", lo, hi))
		} else {
			n, err := strconv.Atoi(t)
			if err != nil || n < 1 || n > 65535 {
				return nil, fmt.Errorf("端口 %s 无效", t)
			}
			singles = append(singles, t)
		}
	}
	if len(singles) == 0 && len(ranges) == 0 {
		return nil, fmt.Errorf("端口不能为空")
	}
	var groups []string
	if len(singles) > 0 {
		groups = append(groups, strings.Join(singles, ","))
	}
	groups = append(groups, ranges...)
	return groups, nil
}

// appliedCmd 已应用的命令（删除/同步重放）。
type appliedCmd struct {
	Args            []string `json:"args,omitempty"`               // ufw 参数（不含 ufw 本体）
	FwCmdArgs       []string `json:"fw_cmd_args,omitempty"`        // firewalld 参数（不含 firewall-cmd 本体）
	RemoveFwCmdArgs []string `json:"remove_fw_cmd_args,omitempty"` // firewalld 删除参数
	RemoveArgs      []string `json:"remove_args,omitempty"`        // ufw 删除参数
	// 旧版字段（v0.42.18 之前）：Shell 回放存在拼接注入风险，已废弃——
	// 仅为 JSON 兼容保留定义，删除/同步不再执行 Shell 回放。
	Shell       string `json:"shell,omitempty"`
	RemoveShell string `json:"remove_shell,omitempty"`
}

func marshalApplied(cmds []appliedCmd) string {
	b, _ := json.Marshal(cmds)
	return string(b)
}

// ufwArgs 生成一条规则的 ufw 参数（不含 ufw 本体）。
func ufwArgs(r *FirewallRule, group string, withComment bool) []string {
	verb := "allow"
	if r.Action == "deny" {
		verb = "deny"
	}
	dir := ""
	if r.Direction == "out" {
		dir = "out"
	}
	var args []string
	if r.Source == "" {
		args = []string{verb, dir, group + "/" + r.Protocol}
	} else {
		args = []string{verb, dir, "from", r.Source, "to", "any", "port", group, "proto", r.Protocol}
	}
	// 压缩空元素
	clean := args[:0]
	for _, a := range args {
		if a != "" {
			clean = append(clean, a)
		}
	}
	args = clean
	if withComment && r.Remark != "" {
		args = append(args, "comment", r.Remark)
	}
	return args
}

// firewalldRuleArgs 生成一条规则的 firewall-cmd 参数数组（不经 shell，杜绝拼接注入）。
// Source 已在 applyRule 中严格校验为合法 IP/CIDR；端口与协议均为白名单值。
func firewalldRuleArgs(r *FirewallRule, group string) (args, removeArgs []string, err error) {
	if err = validateDirection(r, "firewalld"); err != nil {
		return nil, nil, err
	}
	if r.Source == "" && r.Action == "accept" && r.Direction == "in" {
		port := strings.ReplaceAll(group, ":", "-")
		args = []string{"--permanent", "--add-port=" + port + "/" + r.Protocol}
		removeArgs = []string{"--permanent", "--remove-port=" + port + "/" + r.Protocol}
		return
	}
	// rich rule
	var parts []string
	if r.Source != "" {
		family := "ipv4"
		if strings.Contains(r.Source, ":") {
			family = "ipv6"
		}
		parts = append(parts, fmt.Sprintf("family=%s", family), fmt.Sprintf("source address=%s", r.Source))
	}
	port := strings.ReplaceAll(group, ":", "-")
	parts = append(parts, fmt.Sprintf("port port=%s protocol=%s", port, r.Protocol))
	if r.Action == "deny" {
		parts = append(parts, "drop")
	} else {
		parts = append(parts, "accept")
	}
	rich := "rule " + strings.Join(parts, " ")
	args = []string{"--permanent", "--add-rich-rule=" + rich}
	removeArgs = []string{"--permanent", "--remove-rich-rule=" + rich}
	return
}

// validateSource 来源地址严格解析：含 "/" 时必须是合法 CIDR，否则必须是合法 IP，
// 拒绝一切其它形式（防止带斜杠等畸形输入绕过校验后被拼进命令）。
func validateSource(source string) error {
	if source == "" {
		return nil
	}
	if strings.Contains(source, "/") {
		if _, _, err := net.ParseCIDR(source); err != nil {
			return fmt.Errorf("来源应为合法 CIDR（如 192.168.1.0/24）")
		}
		return nil
	}
	if net.ParseIP(source) == nil {
		return fmt.Errorf("来源应为 IP 或 CIDR（如 10.0.0.1、192.168.1.0/24）")
	}
	return nil
}

// applyRule 执行规则（ufw/firewalld），返回已应用命令记录。
func applyRule(r *FirewallRule, tool string) ([]appliedCmd, error) {
	if err := validateDirection(r, tool); err != nil {
		return nil, err
	}
	groups, err := expandGroups(r.Ports)
	if err != nil {
		return nil, err
	}
	if err := validateSource(r.Source); err != nil {
		return nil, err
	}
	var cmds []appliedCmd
	for _, g := range groups {
		if tool == "ufw" {
			args := ufwArgs(r, g, true)
			out, code, err := runFirewall("firewall", 30*time.Second, "ufw", args...)
			if err != nil && strings.Contains(out, "comment") {
				// 老版本 ufw 不支持 comment，去注释重试
				args = ufwArgs(r, g, false)
				out, code, err = runFirewall("firewall", 30*time.Second, "ufw", args...)
			}
			if err != nil {
				return cmds, fmt.Errorf("ufw 执行失败(exit %d): %s", code, out)
			}
			cmds = append(cmds, appliedCmd{Args: args, RemoveArgs: append([]string{"delete"}, args...)})
		} else {
			fwArgs, fwRemove, err := firewalldRuleArgs(r, g)
			if err != nil {
				return cmds, err
			}
			out, code, err := runFirewall("firewall", 30*time.Second, "firewall-cmd", fwArgs...)
			if err != nil && (strings.Contains(out, "ALREADY_ENABLED") || strings.Contains(out, "already")) {
				err = nil
			}
			if err != nil {
				return cmds, fmt.Errorf("firewall-cmd 执行失败(exit %d): %s", code, out)
			}
			cmds = append(cmds, appliedCmd{FwCmdArgs: fwArgs, RemoveFwCmdArgs: fwRemove})
		}
	}
	if tool == "firewalld" {
		_, _, _ = runFirewall("firewall", 30*time.Second, "firewall-cmd", "--reload")
	}
	return cmds, nil
}

// removeRule 删除规则：ufw 回放参数数组；firewalld 按规则对象重新生成删除参数。
// 存量数据中的 Shell 字符串记录不再回放（避免执行历史遗留的拼接命令）。
func removeRule(r *FirewallRule) error {
	tool, err := detect()
	if err != nil {
		return err
	}
	if err := validateDirection(r, tool); err != nil {
		return err
	}
	groups, err := expandGroups(r.Ports)
	if err != nil {
		return err
	}
	for _, g := range groups {
		if tool == "ufw" {
			args := ufwArgs(r, g, r.Remark != "")
			_, _, _ = runFirewall("firewall", 30*time.Second, "ufw", append([]string{"delete"}, args...)...)
		} else {
			_, fwRemove, err := firewalldRuleArgs(r, g)
			if err != nil {
				return err
			}
			_, _, _ = runFirewall("firewall", 30*time.Second, "firewall-cmd", fwRemove...)
		}
	}
	if tool == "firewalld" {
		_, _, _ = runFirewall("firewall", 30*time.Second, "firewall-cmd", "--reload")
	}
	return nil
}

// detectSSHPorts 探测 sshd 实际监听端口：ss -tlnp 为准（多端口/多地址监听全部纳入），
// sshd_config 的全部 Port 行兜底（容器内可能看不到进程），均失败回退 22。
// 防自锁关键：sshd 多端口监听时只放行其中一个，另一端口会被默认拒绝锁外。
func detectSSHPorts() []string {
	set := map[string]bool{}
	if out, _, err := runFirewall("firewall", 5*time.Second, "sh", "-c",
		"ss -tlnp 2>/dev/null | awk '/[s]shd/{print $4}'"); err == nil {
		for _, f := range strings.Fields(out) {
			if i := strings.LastIndex(f, ":"); i >= 0 {
				if p, e := strconv.Atoi(f[i+1:]); e == nil && p >= 1 && p <= 65535 {
					set[strconv.Itoa(p)] = true
				}
			}
		}
	}
	if out, _, err := runFirewall("firewall", 5*time.Second, "sh", "-c",
		"grep -Ei '^[[:space:]]*Port[[:space:]]+[0-9]+' /etc/ssh/sshd_config /etc/ssh/sshd_config.d/*.conf 2>/dev/null"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			if f := strings.Fields(line); len(f) >= 2 {
				if p, e := strconv.Atoi(f[len(f)-1]); e == nil && p >= 1 && p <= 65535 {
					set[strconv.Itoa(p)] = true
				}
			}
		}
	}
	if len(set) == 0 {
		return []string{"22"}
	}
	ports := make([]string, 0, len(set))
	for p := range set {
		ports = append(ports, p)
	}
	sort.Strings(ports)
	return ports
}

// allowSSHPorts 防自锁：放行全部 SSH 实际监听端口（直接应用，不入面板规则库）。
func allowSSHPorts(tool string) {
	for _, p := range detectSSHPorts() {
		if tool == "ufw" {
			_, _, _ = runFirewall("firewall", 30*time.Second, "ufw", "allow", p+"/tcp")
		} else {
			_, _, _ = runFirewall("firewall", 30*time.Second, "firewall-cmd", "--permanent", "--add-port="+p+"/tcp")
		}
	}
	if tool != "ufw" {
		_, _, _ = runFirewall("firewall", 30*time.Second, "firewall-cmd", "--reload")
	}
}

// ensureBase 防自锁：保证 SSH 与面板端口放行（直接 ufw/firewalld，不入库）。
func ensureBase() {
	tool, err := detect()
	if err != nil {
		return
	}
	allowSSHPorts(tool)
	if tool == "ufw" {
		_, _, _ = runFirewall("firewall", 30*time.Second, "ufw", "allow", panelPort()+"/tcp")
	} else {
		_, _, _ = runFirewall("firewall", 30*time.Second, "firewall-cmd", "--permanent", "--add-port="+panelPort()+"/tcp")
		_, _, _ = runFirewall("firewall", 30*time.Second, "firewall-cmd", "--reload")
	}
}

// seedIfEmpty 首次接管时把现有放行规则导入面板（避免升级后列表为空）。
func seedIfEmpty() {
	var count int64
	dbh.Model(&FirewallRule{}).Count(&count)
	if count > 0 {
		return
	}
	tool, err := detect()
	if err != nil {
		return
	}
	now := time.Now()
	if tool == "ufw" {
		out, _, _ := runFirewall("firewall", 15*time.Second, "ufw", "status")
		seen := map[string]bool{}
		for _, line := range strings.Split(out, "\n") {
			f := strings.Fields(line)
			if len(f) < 2 || (f[1] != "ALLOW" && f[1] != "LIMIT") || strings.Contains(line, "(v6)") {
				continue
			}
			spec := f[0]
			if spec == "Anywhere" || seen[spec] {
				continue
			}
			seen[spec] = true
			port, proto := spec, "tcp"
			if i := strings.Index(spec, "/"); i > 0 {
				port, proto = spec[:i], spec[i+1:]
			}
			if !portSpecRe.MatchString(port) {
				continue
			}
			action := "accept"
			if f[1] == "LIMIT" {
				action = "deny"
			}
			row := FirewallRule{Protocol: proto, Ports: port, Source: "", Action: action, Direction: "in", Remark: "接管现有规则", Applied: marshalApplied(nil), CreatedAt: now}
			dbh.Create(&row)
		}
	} else {
		out, _, _ := runFirewall("firewall", 15*time.Second, "firewall-cmd", "--list-ports", "--permanent")
		for _, p := range strings.Fields(out) {
			port, proto := p, "tcp"
			if i := strings.Index(p, "/"); i > 0 {
				port, proto = p[:i], p[i+1:]
			}
			row := FirewallRule{Protocol: proto, Ports: port, Action: "accept", Direction: "in", Remark: "接管现有规则", CreatedAt: now}
			dbh.Create(&row)
		}
	}
}

// ---- 接口 ----

func listRules(c *gin.Context) {
	seedIfEmpty()
	var rows []FirewallRule
	dbh.Order("id DESC").Find(&rows)
	core.OK(c, rows)
}

func addRule(c *gin.Context) {
	var req struct {
		Protocol  string `binding:"required,oneof=tcp udp"`
		Ports     string `binding:"required"`
		Source    string `json:"source"`
		Action    string `binding:"required,oneof=accept deny"`
		Direction string `binding:"required,oneof=in out"`
		Remark    string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if _, err := expandGroups(req.Ports); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	tool, err := detect()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	r := FirewallRule{Protocol: req.Protocol, Ports: strings.ReplaceAll(req.Ports, "，", ","), Source: strings.TrimSpace(req.Source), Action: req.Action, Direction: req.Direction, Remark: strings.TrimSpace(req.Remark)}
	if err := validateDirection(&r, tool); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	cmds, err := applyRule(&r, tool)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	r.Applied = marshalApplied(cmds)
	if err := dbh.Create(&r).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	slog.Info("防火墙规则已添加", "ports", r.Ports, "action", r.Action, "source", r.Source)
	core.OK(c, r)
}

func delRule(c *gin.Context) {
	var r FirewallRule
	if err := dbh.First(&r, c.Param("id")).Error; err != nil {
		core.Err(c, 404, "规则不存在")
		return
	}
	if err := removeRule(&r); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	dbh.Delete(&r)
	core.OK(c, nil)
}

// importRules 批量导入（JSON 数组，字段同 addRule）。
func importRules(c *gin.Context) {
	var req struct {
		Rules []FirewallRule `binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	tool, err := detect()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	// 整批预检方向，避免前面的入站规则已生效后才发现不支持的出站规则。
	for i := range req.Rules {
		req.Rules[i].Direction = strings.ToLower(strings.TrimSpace(req.Rules[i].Direction))
		if err := validateDirection(&req.Rules[i], tool); err != nil {
			core.Err(c, 400, err.Error())
			return
		}
	}
	ok, fail := 0, 0
	var lastErr string
	for _, r := range req.Rules {
		r.ID = 0
		r.Protocol = strings.ToLower(strings.TrimSpace(r.Protocol))
		r.Action = strings.ToLower(strings.TrimSpace(r.Action))
		r.Direction = strings.ToLower(strings.TrimSpace(r.Direction))
		if r.Direction == "" {
			r.Direction = "in"
		}
		if r.Action == "" {
			r.Action = "accept"
		}
		if r.Protocol != "tcp" && r.Protocol != "udp" {
			fail++
			lastErr = "协议须为 tcp/udp: " + r.Protocol
			continue
		}
		if r.Action != "accept" && r.Action != "deny" {
			r.Action = "accept"
		}
		cmds, err := applyRule(&r, tool)
		if err != nil {
			fail++
			lastErr = err.Error()
			continue
		}
		r.Applied = marshalApplied(cmds)
		if err := dbh.Create(&r).Error; err != nil {
			fail++
			lastErr = err.Error()
			continue
		}
		ok++
	}
	msg := fmt.Sprintf("导入 %d 条", ok)
	if fail > 0 {
		msg += fmt.Sprintf("，失败 %d 条（%s）", fail, lastErr)
	}
	core.OK(c, gin.H{"ok": ok, "fail": fail, "message": msg})
}

// exportRules 导出全部规则（JSON 下载）。
func exportRules(c *gin.Context) {
	var rows []FirewallRule
	dbh.Order("id ASC").Find(&rows)
	for i := range rows {
		rows[i].Applied = ""
	}
	data, _ := json.MarshalIndent(rows, "", "  ")
	c.Header("Content-Disposition", "attachment; filename=hanyuxin-firewall-rules.json")
	c.Data(200, "application/json", data)
}

// syncRules 同步规则：防自锁放行 → 全量重放面板规则（ufw 同命令幂等）。
func syncRules(c *gin.Context) {
	tool, err := detect()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	var rows []FirewallRule
	dbh.Order("id ASC").Find(&rows)
	for i := range rows {
		if err := validateDirection(&rows[i], tool); err != nil {
			core.Err(c, 400, err.Error())
			return
		}
	}
	ensureBase()
	ok, fail := 0, 0
	var lastErr string
	for i := range rows {
		cmds, err := applyRule(&rows[i], tool)
		if err != nil {
			fail++
			lastErr = err.Error()
			continue
		}
		rows[i].Applied = marshalApplied(cmds)
		dbh.Model(&rows[i]).Update("applied", rows[i].Applied)
		ok++
	}
	msg := fmt.Sprintf("同步 %d 条规则", ok)
	if fail > 0 {
		msg += fmt.Sprintf("，失败 %d 条（%s）", fail, lastErr)
	}
	core.OK(c, gin.H{"ok": ok, "fail": fail, "message": msg})
}

// antiScan 端口防扫描：SSH 限速（ufw limit）+ 预置高危端口拒绝规则。
var antiScanPorts = []string{"21", "23", "135", "137", "138", "139", "445", "3389"}

const KAntiScan = "firewall_anti_scan"

func antiScan(c *gin.Context) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	tool, err := detect()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if req.Enabled {
		if tool == "ufw" {
			for _, p := range detectSSHPorts() {
				_, _, _ = runFirewall("firewall", 30*time.Second, "ufw", "limit", p+"/tcp")
			}
		}
		for _, p := range antiScanPorts {
			var count int64
			dbh.Model(&FirewallRule{}).Where("auto = ? AND ports = ?", true, p).Count(&count)
			if count > 0 {
				continue
			}
			r := FirewallRule{Protocol: "tcp", Ports: p, Action: "deny", Direction: "in", Remark: "防扫描（高危端口）", Auto: true}
			cmds, err := applyRule(&r, tool)
			if err != nil {
				continue
			}
			r.Applied = marshalApplied(cmds)
			dbh.Create(&r)
		}
		core.SetSetting(dbh, KAntiScan, "1")
		core.OK(c, gin.H{"enabled": true, "message": "防扫描已开启：SSH 限速 + " + strconv.Itoa(len(antiScanPorts)) + " 个高危端口拒绝"})
		return
	}
	// 关闭：移除自动规则
	var rows []FirewallRule
	dbh.Where("auto = ?", true).Find(&rows)
	for i := range rows {
		removeRule(&rows[i])
		dbh.Delete(&rows[i])
	}
	if tool == "ufw" {
		for _, p := range detectSSHPorts() {
			_, _, _ = runFirewall("firewall", 30*time.Second, "ufw", "limit", p+"/tcp")
		}
	}
	core.SetSetting(dbh, KAntiScan, "0")
	core.OK(c, gin.H{"enabled": false, "message": "防扫描已关闭（SSH 限速保留）"})
}

// install 一键安装防火墙（默认安装）。防自锁：启用前先放行 SSH 与面板端口。
func install(c *gin.Context) {
	if _, err := detect(); err == nil {
		core.OK(c, gin.H{"ok": true, "message": "防火墙已存在，无需安装"})
		return
	}
	pm, err := detectPM()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	var tool, out string
	var code int
	sshPorts := detectSSHPorts()
	if pm == "apt" {
		out, code, err = runFirewall("firewall", 600*time.Second, "sh", "-c", "DEBIAN_FRONTEND=noninteractive apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq ufw")
		tool = "ufw"
		if err != nil {
			core.Err(c, 500, fmt.Sprintf("安装 ufw 失败(exit %d): %s", code, out))
			return
		}
		// OBS-11：放行逐条核验，失败禁止 enable（ufw 刚安装尚未启用，中止无自锁风险）
		for _, p := range sshPorts {
			_, acode, aerr := runFirewall("firewall", 30*time.Second, "ufw", "allow", p+"/tcp")
			if aerr != nil || acode != 0 {
				core.Err(c, 500, fmt.Sprintf("放行 SSH 端口 %s 失败(exit %d)，已取消启用 ufw 以避免自锁", p, acode))
				return
			}
		}
		_, acode, aerr := runFirewall("firewall", 30*time.Second, "ufw", "allow", panelPort()+"/tcp")
		if aerr != nil || acode != 0 {
			core.Err(c, 500, fmt.Sprintf("放行面板端口 %s 失败(exit %d)，已取消启用 ufw 以避免自锁", panelPort(), acode))
			return
		}
		out, code, err = runFirewall("firewall", 30*time.Second, "ufw", "--force", "enable")
		if err != nil || code != 0 {
			core.Err(c, 500, fmt.Sprintf("启用 ufw 失败(exit %d): %s（已放行 SSH %s 与面板端口 %s）", code, out, strings.Join(sshPorts, "/"), panelPort()))
			return
		}
	} else {
		out, code, err = runFirewall("firewall", 600*time.Second, "sh", "-c", pm+" install -y firewalld && systemctl enable --now firewalld")
		tool = "firewalld"
		if err != nil {
			core.Err(c, 500, fmt.Sprintf("安装 firewalld 失败(exit %d): %s", code, out))
			return
		}
		// 防自锁：SSH（全部实际监听端口）与面板端口一并放行；OBS-11：
		// 放行/reload 失败必须回滚停用，不能把未生效状态报成安装成功。
		args := make([]string, 0, len(sshPorts)+2)
		args = append(args, "--permanent")
		for _, p := range sshPorts {
			args = append(args, "--add-port="+p+"/tcp")
		}
		args = append(args, "--add-port="+panelPort()+"/tcp")
		_, acode, aerr := runFirewall("firewall", 30*time.Second, "firewall-cmd", args...)
		if aerr != nil || acode != 0 {
			_, _, _ = runFirewall("firewall", 60*time.Second, "sh", "-c", "systemctl disable --now firewalld")
			core.Err(c, 500, fmt.Sprintf("放行 SSH(%s)/面板(%s) 失败(exit %d)，已停用 firewalld 防自锁，请排查后重试",
				strings.Join(sshPorts, "/"), panelPort(), acode))
			return
		}
		_, acode, aerr = runFirewall("firewall", 30*time.Second, "firewall-cmd", "--reload")
		if aerr != nil || acode != 0 {
			_, _, _ = runFirewall("firewall", 60*time.Second, "sh", "-c", "systemctl disable --now firewalld")
			core.Err(c, 500, "规则重载失败，已停用 firewalld 防自锁；请排查后重新安装")
			return
		}
	}
	slog.Info("防火墙安装完成", "tool", tool, "panel_port", panelPort(), "ssh_ports", strings.Join(sshPorts, "/"))
	resetDetect() // 新装的工具立即被识别，无需等探测缓存过期
	core.OK(c, gin.H{"ok": true, "tool": tool, "ssh_ports": sshPorts,
		"message": "安装完成，已放行 SSH(" + strings.Join(sshPorts, "/") + "/tcp) 与面板端口 " + panelPort() + "/tcp"})
}
