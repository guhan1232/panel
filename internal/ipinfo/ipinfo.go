// Package ipinfo IP 归属地查询。
// 数据源：https://ipv4.ink/ipv4?ip=<IPv4>（IPv6 走同构的 https://ipv6.ink/ipv6 端点）。
// 查询结果缓存 12 小时；内网/回环/无效地址不请求远程接口，直接返回本地标记；
// 查询失败做短负缓存（5 分钟）避免打爆上游；同一 IP 的并发查询自动合并。
// 供在线会话列表与审计日志展示归属地。
package ipinfo

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	ipv4API      = "https://ipv4.ink/ipv4?ip="
	ipv6API      = "https://ipv6.ink/ipv6?ip=" // IPv6 兜底端点（同构地址，失败即短负缓存）
	successTTL   = 12 * time.Hour              // 成功结果缓存 12 小时
	failureTTL   = 5 * time.Minute             // 失败负缓存，避免短时间内反复请求
	queryTimeout = 6 * time.Second
	cacheMax     = 16384 // 缓存条目上限，超出时触发过期清理
)

// Info 归属地信息（取 ipv4.ink 返回 data 对象的展示所需子集）。
type Info struct {
	Country  string `json:"country"`
	Province string `json:"province"`
	City     string `json:"city"`
	District string `json:"district"`
	ISP      string `json:"isp"`
}

// Display 拼接为 "国家 省份 城市 区县" 展示串（运营商字段前端按需单独展示）。
func (i Info) Display() string {
	parts := make([]string, 0, 4)
	for _, s := range []string{i.Country, i.Province, i.City, i.District} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " ")
}

// empty 是否无有效归属地（含全部为本地标记的情况不会走到这里）。
func (i Info) empty() bool {
	return i.Country == "" && i.Province == "" && i.City == "" && i.District == "" && i.ISP == ""
}

// Empty 导出判空（OBS-04：traffic 归属地消费方区分成功与可重试失败——
// 空 Info 表示 Lookup 短暂失败，调用方不应标记完成而应保留重试机会）。
func (i Info) Empty() bool {
	return i.empty()
}

type cacheEntry struct {
	info Info
	exp  time.Time
}

type inflightCall struct {
	wg   sync.WaitGroup
	info Info
}

var (
	mu       sync.Mutex
	cache    = map[string]cacheEntry{}
	inflight = map[string]*inflightCall{}
	client   = &http.Client{Timeout: queryTimeout}
)

// Lookup 查询 IP 归属地（成功结果缓存 12 小时）。
// 内网/回环/无效地址直接返回标记不查 API；失败返回零值并短缓存。
func Lookup(ipStr string) Info {
	if ipStr == "" {
		return Info{}
	}
	if info, ok := localInfo(ipStr); ok {
		return info
	}
	now := time.Now()
	mu.Lock()
	if e, ok := cache[ipStr]; ok && now.Before(e.exp) {
		mu.Unlock()
		return e.info
	}
	// 并发合并：同 IP 只发起一次远程查询，其余等待共享结果
	if cl, ok := inflight[ipStr]; ok {
		mu.Unlock()
		cl.wg.Wait()
		return cl.info
	}
	cl := &inflightCall{}
	cl.wg.Add(1)
	inflight[ipStr] = cl
	mu.Unlock()

	info := fetchRemote(ipStr)

	mu.Lock()
	delete(inflight, ipStr)
	ttl := successTTL
	if info.empty() {
		ttl = failureTTL
	}
	if len(cache) >= cacheMax {
		trimExpired(now)
	}
	cache[ipStr] = cacheEntry{info: info, exp: time.Now().Add(ttl)}
	mu.Unlock()

	cl.info = info
	cl.wg.Done()
	return info
}

// localInfo 内网/回环/未指定/无效地址的本地标记；ok=false 表示公网地址需远程查询。
func localInfo(ipStr string) (Info, bool) {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return Info{Country: "未知"}, true
	}
	switch {
	case ip.IsLoopback():
		return Info{Country: "本机"}, true
	case ip.IsPrivate(), ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast():
		return Info{Country: "内网"}, true
	case ip.IsUnspecified():
		return Info{Country: "未知"}, true
	}
	return Info{}, false
}

// trimExpired 清理过期缓存项（调用方需持锁，仅在上限时触发）；仍超限则整体重置。
func trimExpired(now time.Time) {
	for k, e := range cache {
		if now.After(e.exp) {
			delete(cache, k)
		}
	}
	if len(cache) >= cacheMax {
		cache = make(map[string]cacheEntry)
	}
}

type apiResp struct {
	Data struct {
		CountryName  string `json:"country_name"`
		ProvinceName string `json:"province_name"`
		CityName     string `json:"city_name"`
		DistrictName string `json:"district_name"`
		ISP          string `json:"isp"`
	} `json:"data"`
}

// fetchRemote 调用在线接口查询归属地；IPv4 走 ipv4.ink，IPv6 走同构 ipv6.ink 端点。
func fetchRemote(ipStr string) Info {
	parsed := net.ParseIP(ipStr)
	if parsed == nil {
		return Info{}
	}
	base := ipv4API
	if parsed.To4() == nil {
		base = ipv6API
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+url.QueryEscape(ipStr), nil)
	if err != nil {
		return Info{}
	}
	resp, err := client.Do(req)
	if err != nil {
		slog.Debug("ipinfo: 查询失败", "ip", ipStr, "err", err)
		return Info{}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		slog.Debug("ipinfo: 查询失败", "ip", ipStr, "status", resp.StatusCode)
		return Info{}
	}
	var r apiResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&r); err != nil {
		slog.Debug("ipinfo: 响应解析失败", "ip", ipStr, "err", err)
		return Info{}
	}
	d := r.Data
	return Info{
		Country:  d.CountryName,
		Province: d.ProvinceName,
		City:     d.CityName,
		District: d.DistrictName,
		ISP:      d.ISP,
	}
}
