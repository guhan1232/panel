// 应用安装后自动放行端口（ufw/firewalld）。
// 端口来源：参数（port / *_port）、脚本 PANEL_INFO_PORT 标记、compose ports 映射的宿主端口。
// 数据库类应用（mysql/redis 等）不自动放行——数据库端口暴露公网风险高，由用户在防火墙页自行处理。
// 云服务器的安全组不在本机防火墙层面，需用户自行放行（状态消息中已提示）。
package appstore

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"cnb.cool/hanyuxin/panel/internal/execx"
)

// dbAppKeyPatterns 数据库类应用 key 片段：命中则跳过自动放行。
var dbAppKeyPatterns = []string{"mysql", "maria", "postgres", "redis", "mongo", "memcached", "rabbitmq"}

// paramPorts 从安装参数里收集端口值（key 为 port 或以 _port 结尾，值须为 1-65535 数字）。
// 按 key 排序遍历，保证输出顺序确定（map 遍历顺序随机，测试与放行结果需可复现）。
func paramPorts(p map[string]string) []string {
	keys := make([]string, 0, len(p))
	for k := range p {
		if k == "port" || strings.HasSuffix(k, "_port") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	var out []string
	seen := map[string]bool{}
	for _, k := range keys {
		v := p[k]
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < 1 || n > 65535 || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, strings.TrimSpace(v))
	}
	return out
}

// composeHostPortsRe 匹配 compose ports 映射的宿主端口（- "8088:80" / - 33061:3306）；
// 带 IP 绑定（127.0.0.1:8088:80）与端口段（8080-8090:80）不匹配——前者本就不对外，后者不自动展开。
var composeHostPortsRe = regexp.MustCompile(`(?m)^\s*-\s*"?(\d{1,5}):\d{1,5}(?:/tcp|/udp)?"?\s*$`)

// composeHostPorts 从 compose YAML 文本提取宿主端口（去重，上限 10 个）。
func composeHostPorts(content string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range composeHostPortsRe.FindAllStringSubmatch(content, -1) {
		p := m[1]
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
		if len(out) >= 10 {
			break
		}
	}
	return out
}

// openFirewallPorts 用 ufw 优先、firewalld 兜底放行 TCP 端口。
// 返回实际执行放行的工具名（"" = 本机无可用防火墙，静默跳过）。
func openFirewallPorts(ports []string) string {
	if len(ports) == 0 {
		return ""
	}
	if _, _, err := execx.Run("appstore", 30*time.Second, "ufw", "allow", ports[0]+"/tcp"); err == nil {
		for _, p := range ports[1:] {
			_, _, _ = execx.Run("appstore", 30*time.Second, "ufw", "allow", p+"/tcp")
		}
		return "ufw"
	}
	if _, _, err := execx.Run("appstore", 5*time.Second, "firewall-cmd", "--version"); err == nil {
		args := make([]string, 0, len(ports)*2+2)
		args = append(args, "--permanent")
		for _, p := range ports {
			args = append(args, "--add-port="+p+"/tcp")
		}
		_, _, _ = execx.Run("appstore", 30*time.Second, "firewall-cmd", args...)
		_, _, _ = execx.RunShell("appstore", 30*time.Second, "firewall-cmd --reload")
		return "firewalld"
	}
	return ""
}

// autoOpenAppPorts 安装成功后收集并放行端口。返回放行的端口列表与使用的防火墙工具。
// 数据库类应用（appKey 命中 dbAppKeyPatterns）返回空——不自动暴露数据库端口。
func autoOpenAppPorts(appKey, kind string, p map[string]string, info map[string]string, composeContent string) (opened []string, tool string) {
	if kind == "package" {
		return nil, "" // 系统包不走此逻辑（网站模块在创建站点时放行 80/443）
	}
	for _, frag := range dbAppKeyPatterns {
		if strings.Contains(strings.ToLower(appKey), frag) {
			return nil, ""
		}
	}
	ports := paramPorts(p)
	if info != nil && info["PORTS"] != "" {
		ports = append(ports, strings.Split(info["PORTS"], ",")...)
	}
	if composeContent != "" {
		ports = append(ports, composeHostPorts(composeContent)...)
	}
	// 去重保序
	seen := map[string]bool{}
	var uniq []string
	for _, v := range ports {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		uniq = append(uniq, v)
	}
	if len(uniq) == 0 {
		return nil, ""
	}
	tool = openFirewallPorts(uniq)
	if tool == "" {
		return nil, ""
	}
	return uniq, tool
}
