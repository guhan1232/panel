package traffic

import (
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Nginx clupanel 日志格式（combined 追加 xff 字段）：
//   $remote_addr - $remote_user [$time_local] "$request" $status $body_bytes_sent "$http_referer" "$http_user_agent" xff="$http_x_forwarded_for"
// 兼容旧 combined 行（无 xff 字段）。
var combinedRe = regexp.MustCompile(`^(\S+) \S+ \S+ \[([^\]]+)\] "([^"]*)" (\d{3}) (\d+|-)(?: "([^"]*)" "([^"]*)")?(?: xff="([^"]*)")?`)

// logLine 解析出的一行日志的统计所需子集。
type logLine struct {
	ip    string
	at    time.Time
	day   string
	bytes int64
}

// parseCombined 解析一行站点访问日志；非标准格式（用户改过 log_format）返回 false 丢弃。
func parseCombined(line string) (logLine, bool) {
	m := combinedRe.FindStringSubmatch(line)
	if m == nil {
		return logLine{}, false
	}
	at, err := time.Parse("02/Jan/2006:15:04:05 -0700", m[2])
	if err != nil {
		return logLine{}, false
	}
	var bytes int64
	if m[5] != "-" {
		bytes, _ = strconv.ParseInt(m[5], 10, 64)
	}
	return logLine{ip: realIP(m[1], m[8]), at: at, day: at.Format("2006-01-02"), bytes: bytes}, true
}

// realIP 提取真实访客 IP：
// CDN 回源时 $remote_addr 是 CDN 节点，X-Forwarded-For 链（client, proxy1, …）的
// 最左侧非内网 IP 即真实访客——取 XFF 第一个公网地址；无 XFF 或全为内网时回落 $remote_addr
// （直连访客通常不携带 XFF，$remote_addr 即真实 IP）。
func realIP(remote, xff string) string {
	if xff != "" && xff != "-" {
		for _, part := range strings.Split(xff, ",") {
			p := strings.TrimSpace(part)
			if p == "" {
				continue
			}
			if host, _, err := net.SplitHostPort(p); err == nil {
				p = host // 容错：个别代理会带端口
			}
			ip := net.ParseIP(p)
			if ip == nil || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
				continue // 内网/回环/非法片段：跳过，继续沿链找
			}
			return p
		}
	}
	return remote
}
