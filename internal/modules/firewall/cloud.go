// cloud.go —— 云环境识别与系统原生防火墙探测。
//
// 云服务器的防火墙分两层：
//  1. 平台层【云安全组】：华为云/阿里云/腾讯云等控制台管理，不在本机；
//  2. 系统层防火墙：ufw / firewalld / nftables / iptables。
//
// 云厂商镜像普遍未预装面板托管工具（ufw/firewalld），探测不到时会
// 误判成"服务器没有防火墙"。本文件提供：
//   - detectCloud：依据 DMI 产品信息识别云服务商（零网络请求）；
//   - detectNative：探测本机 nftables / iptables 是否有规则在生效。
//
// 两者仅在状态展示层兜底，面板规则托管仍只支持 ufw/firewalld。
package firewall

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// dmiDir DMI 产品信息目录（测试替身可换成临时目录）。
var dmiDir = "/sys/class/dmi/id"

// dmiRead 读取单个 DMI 属性（Windows 桌面版等无此目录时返回空串，安全降级）。
func dmiRead(name string) string {
	b, err := os.ReadFile(filepath.Join(dmiDir, name))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// detectCloud 依据 DMI 产品信息识别云服务商（云厂商镜像均预设 DMI，
// 裸金属/物理机/未识别 VPS 返回空串）。
// 判定顺序即优先级：华为云的 chassis_asset_tag 固定为 HUAWEICLOUD，
// 是区分 OpenStack 系云（华为云基于 OpenStack，sys_vendor 为
// OpenStack Foundation）的唯一可靠标记，必须先于 OpenStack 匹配。
func detectCloud() string {
	vendor := strings.ToLower(dmiRead("sys_vendor") + " " + dmiRead("board_vendor"))
	product := strings.ToLower(dmiRead("product_name"))
	asset := strings.ToUpper(dmiRead("chassis_asset_tag"))
	switch {
	case strings.Contains(asset, "HUAWEICLOUD"):
		return "华为云"
	case strings.Contains(vendor, "alibaba") || strings.Contains(product, "alibaba"):
		return "阿里云"
	case strings.Contains(vendor, "tencent") || strings.Contains(product, "tencent"):
		return "腾讯云"
	case strings.Contains(vendor, "amazon") || strings.Contains(product, "amazon"):
		return "AWS"
	case strings.Contains(vendor, "microsoft"):
		return "微软 Azure"
	case strings.Contains(vendor, "google") || strings.Contains(product, "google"):
		return "谷歌云"
	case strings.Contains(vendor, "oracle"):
		return "甲骨文云"
	case strings.Contains(vendor, "baidu") || strings.Contains(product, "baidu"):
		return "百度智能云"
	case strings.Contains(asset, "HUAWEI") || strings.Contains(vendor, "huawei") || strings.Contains(product, "huawei"):
		return "华为云"
	case strings.Contains(vendor, "openstack") || strings.Contains(product, "openstack"):
		return "OpenStack 系云"
	}
	return ""
}

// ---- 系统原生防火墙探测 ----

var (
	nativeMu     sync.Mutex
	nativeName   string // nftables | iptables | ""（未检测到）
	nativeActive bool   // 是否有规则在生效
	nativeAt     time.Time
)

// detectNative 探测系统原生防火墙（带缓存，TTL 与托管工具探测一致）。
func detectNative() (string, bool) {
	nativeMu.Lock()
	defer nativeMu.Unlock()
	if nativeAt.Add(detectTTL).After(time.Now()) {
		return nativeName, nativeActive
	}
	name, active := probeNative()
	nativeName, nativeActive, nativeAt = name, active, time.Now()
	return name, active
}

// resetNative 清除原生防火墙探测缓存（测试隔离用）。
func resetNative() {
	nativeMu.Lock()
	nativeName, nativeActive, nativeAt = "", false, time.Time{}
	nativeMu.Unlock()
}

// probeNative 单次探测：nftables 优先（新发行版默认后端，iptables-nft
// 与其共享规则表，避免同一套规则报告两次），iptables 兜底。
// 仅在 host 命令边界（runFirewall）内执行，测试用替身拦截。
func probeNative() (string, bool) {
	// nftables：规则集非空即视为在用（Docker/系统组件写入的规则同样真实生效）
	if out, code, err := runFirewall("firewall", 8*time.Second, "sh", "-c", "nft list ruleset 2>/dev/null"); err == nil && code == 0 && strings.Contains(out, "table ") {
		return "nftables", true
	}
	// iptables：存在 -A 规则行，或默认策略为 DROP/REJECT（无规则也全量拒绝，
	// 不能误判成端口直通）即视为在用；仅默认 ACCEPT 策略等于裸表，不构成防火墙
	if out, code, err := runFirewall("firewall", 8*time.Second, "sh", "-c", "iptables -S 2>/dev/null"); err == nil && code == 0 && (strings.Contains(out, "-A ") || iptablesDefaultDeny(out)) {
		return "iptables", true
	}
	return "", false
}

// iptablesDefaultDeny 识别默认拒绝策略（-P INPUT DROP / -P FORWARD REJECT 等）。
func iptablesDefaultDeny(dump string) bool {
	for _, line := range strings.Split(dump, "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		if len(f) == 3 && f[0] == "-P" && (f[2] == "DROP" || f[2] == "REJECT") {
			return true
		}
	}
	return false
}
