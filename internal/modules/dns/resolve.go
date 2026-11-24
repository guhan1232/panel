// 网站自动解析：建站/改站后按账户自动 Upsert A 记录指向服务器公网 IP。
package dns

import (
	"fmt"
	"log/slog"
	"net"
	"strings"

	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/selfcert"
)

// matchZone 找域名所属 zone：最长后缀匹配。
func matchZone(p Provider, domain string) (*Zone, error) {
	d := cleanName(domain)
	d = strings.TrimPrefix(d, "*.")
	zones, err := p.ListZones()
	if err != nil {
		return nil, fmt.Errorf("获取域名列表失败: %v", err)
	}
	var best *Zone
	for i := range zones {
		z := zones[i].Name
		if d == z || strings.HasSuffix(d, "."+z) {
			if best == nil || len(z) > len(best.Name) {
				best = &zones[i]
			}
		}
	}
	if best == nil {
		return nil, fmt.Errorf("账户中未找到与 %s 匹配的主域名（请先在服务商控制台添加该域名）", d)
	}
	return best, nil
}

// UpsertResult 单域名解析结果。
type UpsertResult struct {
	Domain string `json:"domain"`
	Zone   string `json:"zone"`
	Action string `json:"action"` // create | update | skip
	Record string `json:"record"`
}

// upsertOn 幂等写入一条记录：已一致跳过，存在不同值更新，不存在创建。
func (m *Module) upsertOn(p Provider, providerID, domain, rtype, value string, ttl int) (*UpsertResult, error) {
	zone, err := matchZone(p, domain)
	if err != nil {
		return nil, err
	}
	z := cleanName(zone.Name)
	d := strings.TrimPrefix(cleanName(domain), "*.")
	sub := strings.TrimSuffix(d, z)
	sub = strings.TrimSuffix(sub, ".")
	if sub == d { // TrimSuffix 未命中（不应发生，兜底）
		sub = ""
	}
	full := fullName(sub, z)

	recs, err := p.ListRecords(z)
	if err != nil {
		return nil, fmt.Errorf("查询解析记录失败: %v", err)
	}
	var hit *Record
	for i := range recs {
		if strings.EqualFold(recs[i].Type, rtype) && cleanName(recs[i].Name) == full {
			hit = &recs[i]
			break
		}
	}
	if hit != nil && strings.TrimSpace(hit.Value) == strings.TrimSpace(value) {
		return &UpsertResult{Domain: d, Zone: z, Action: "skip", Record: hit.ID}, nil
	}
	if hit != nil {
		if err := p.UpdateRecord(z, hit.ID, sub, rtype, value, ttl); err != nil {
			return nil, err
		}
		return &UpsertResult{Domain: d, Zone: z, Action: "update", Record: hit.ID}, nil
	}
	id, err := p.CreateRecord(z, sub, rtype, value, ttl)
	if err != nil {
		return nil, err
	}
	return &UpsertResult{Domain: d, Zone: z, Action: "create", Record: id}, nil
}

// pickPublicIPv4 优先取公网 IPv4（解析 A 记录用），无则回退第一个公网 IP。
func pickPublicIPv4() string {
	for _, ip := range selfcert.PublicIPs() {
		if ip.To4() != nil {
			return ip.String()
		}
	}
	if ips := selfcert.PublicIPs(); len(ips) > 0 {
		return ips[0].String()
	}
	return ""
}

// ResolveForSite 网站创建/更新后的自动解析（异步调用）：
// 对每个绑定域名（跳过泛域名通配）Upsert A 记录指向服务器公网 IP，结果写日志。
func ResolveForSite(db *gorm.DB, accountID uint, site string, domains []string) {
	m := New(db, "")
	a, err := m.loadAccount(int(accountID))
	if err != nil {
		slog.Warn("网站自动解析失败", "site", site, "err", err)
		return
	}
	ip := pickPublicIPv4()
	if ip == "" {
		slog.Warn("未探测到公网 IP，网站自动解析跳过", "site", site)
		m.log(a.Provider, site, "", "A", "", "create", "failed", "未探测到服务器公网 IP")
		return
	}
	p, err := m.providerFor(a)
	if err != nil {
		slog.Warn("网站自动解析失败", "site", site, "err", err)
		m.log(a.Provider, site, "", "A", ip, "create", "failed", err.Error())
		return
	}
	slog.Info("开始网站自动解析", "site", site, "domains", strings.Join(domains, ","), "ip", ip)
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" || !strings.Contains(d, ".") || net.ParseIP(d) != nil {
			continue // 跳过空值/纯 IP/非法形态
		}
		res, err := m.upsertOn(p, a.Provider, d, "A", ip, 600)
		if err != nil {
			slog.Warn("网站自动解析失败", "site", site, "domain", d, "err", err)
			m.log(a.Provider, site, d, "A", ip, "create", "failed", err.Error())
			continue
		}
		m.log(a.Provider, site, d, "A", ip, res.Action, "success", "")
	}
}

// ResolveForSiteAsync 后台执行（建站流程不阻塞）。
func ResolveForSiteAsync(db *gorm.DB, accountID uint, site string, domains []string) {
	if accountID == 0 {
		return
	}
	cp := make([]string, len(domains))
	copy(cp, domains)
	go ResolveForSite(db, accountID, site, cp)
}
