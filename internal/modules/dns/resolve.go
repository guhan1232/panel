// 网站域名接入解析：直连模式 upsert A 记录指向服务器公网 IP；CDN 模式 upsert CNAME
// 指向 CDN 分配值。两者均先清理同名冲突记录（A/CNAME 不能共存），同步接口返回逐域名结果，
// 异步包装（旧调用方）复用同一执行体，结果写解析日志。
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

// ResolveItem 域名接入解析的逐域名执行结果（同步接口返回）。
type ResolveItem struct {
	Domain  string `json:"domain"`
	Type    string `json:"type"`              // A | CNAME | AAAA
	Value   string `json:"value"`             // 解析目标（IP 或 CNAME 值）
	Action  string `json:"action"`            // create | update | skip | delete | failed
	Status  string `json:"status"`            // success | failed
	Message string `json:"message,omitempty"` // 失败原因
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

// pickPublicIPv4 严格取公网 IPv4（A 记录只能写 IPv4；探测不到返回空串，绝不回退 IPv6）。
func pickPublicIPv4() string {
	for _, ip := range selfcert.PublicIPs() {
		if ip.To4() != nil {
			return ip.String()
		}
	}
	return ""
}

// zoneFor 域名 → zone / 相对记录名（sub）/ 完整记录名（full）。
func zoneFor(p Provider, domain string) (zone, sub, full string, err error) {
	d := strings.TrimPrefix(cleanName(domain), "*.")
	z, err := matchZone(p, d)
	if err != nil {
		return "", "", "", err
	}
	zone = cleanName(z.Name)
	sub = strings.TrimSuffix(d, zone)
	sub = strings.TrimSuffix(sub, ".")
	if sub == d { // TrimSuffix 未命中（不应发生，兜底）
		sub = ""
	}
	full = fullName(sub, zone)
	return zone, sub, full, nil
}

// clearNamedRecords 删除域名同名的指定类型记录（接入方式切换时清理冲突：A/AAAA 与 CNAME 不能共存）。
func (m *Module) clearNamedRecords(p Provider, provider, site, domain string, types []string) []ResolveItem {
	var items []ResolveItem
	zone, _, full, err := zoneFor(p, domain)
	if err != nil {
		return append(items, ResolveItem{Domain: domain, Type: types[0], Action: "failed", Status: "failed", Message: err.Error()})
	}
	recs, err := p.ListRecords(zone)
	if err != nil {
		return append(items, ResolveItem{Domain: domain, Type: types[0], Action: "failed", Status: "failed", Message: "查询解析记录失败: " + err.Error()})
	}
	for i := range recs {
		rt := strings.ToUpper(recs[i].Type)
		wanted := false
		for _, t := range types {
			if rt == t {
				wanted = true
				break
			}
		}
		if !wanted || cleanName(recs[i].Name) != full {
			continue
		}
		if err := p.DeleteRecord(zone, recs[i].ID); err != nil {
			m.log(provider, site, domain, rt, recs[i].Value, "delete", "failed", err.Error())
			items = append(items, ResolveItem{Domain: domain, Type: rt, Value: recs[i].Value, Action: "delete", Status: "failed", Message: err.Error()})
		} else {
			m.log(provider, site, domain, rt, recs[i].Value, "delete", "success", "接入方式切换，移除冲突记录")
			items = append(items, ResolveItem{Domain: domain, Type: rt, Value: recs[i].Value, Action: "delete", Status: "success"})
		}
	}
	return items
}

// ResolveForSiteSync 同步执行直连接入解析：逐域名清理同名 CNAME（从 CDN 切回直连的冲突清理），
// upsert A 记录指向服务器公网 IP。结果同步返回并写解析日志。
func ResolveForSiteSync(db *gorm.DB, accountID uint, site string, domains []string) []ResolveItem {
	m := New(db, "")
	var items []ResolveItem
	a, err := m.loadAccount(int(accountID))
	if err != nil {
		slog.Warn("网站接入解析失败", "site", site, "err", err)
		for _, d := range domains {
			items = append(items, ResolveItem{Domain: d, Type: "A", Action: "failed", Status: "failed", Message: "解析账户不存在"})
		}
		return items
	}
	ip := pickPublicIPv4()
	if ip == "" {
		slog.Warn("未探测到公网 IP，网站接入解析跳过", "site", site)
		m.log(a.Provider, site, "", "A", "", "create", "failed", "未探测到服务器公网 IP")
		for _, d := range domains {
			items = append(items, ResolveItem{Domain: d, Type: "A", Action: "failed", Status: "failed", Message: "未探测到服务器公网 IP"})
		}
		return items
	}
	p, err := m.providerFor(a)
	if err != nil {
		slog.Warn("网站接入解析失败", "site", site, "err", err)
		for _, d := range domains {
			items = append(items, ResolveItem{Domain: d, Type: "A", Action: "failed", Status: "failed", Message: err.Error()})
		}
		return items
	}
	slog.Info("开始网站接入解析", "site", site, "domains", strings.Join(domains, ","), "ip", ip)
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" || !strings.Contains(d, ".") || net.ParseIP(d) != nil {
			continue // 跳过空值/纯 IP/非法形态
		}
		items = append(items, m.clearNamedRecords(p, a.Provider, site, d, []string{"CNAME"})...)
		res, err := m.upsertOn(p, a.Provider, d, "A", ip, 600)
		if err != nil {
			slog.Warn("网站接入解析失败", "site", site, "domain", d, "err", err)
			m.log(a.Provider, site, d, "A", ip, "create", "failed", err.Error())
			items = append(items, ResolveItem{Domain: d, Type: "A", Value: ip, Action: "failed", Status: "failed", Message: err.Error()})
			continue
		}
		m.log(a.Provider, site, d, "A", ip, res.Action, "success", "")
		items = append(items, ResolveItem{Domain: d, Type: "A", Value: ip, Action: res.Action, Status: "success"})
	}
	return items
}

// ResolveForSite 后台自动解析（兼容旧调用方）：复用同步执行体，结果写解析日志。
func ResolveForSite(db *gorm.DB, accountID uint, site string, domains []string) {
	ResolveForSiteSync(db, accountID, site, domains)
}

// ResolveForSiteAsync 后台执行（建站流程不阻塞，旧调用方兼容）。
func ResolveForSiteAsync(db *gorm.DB, accountID uint, site string, domains []string) {
	if accountID == 0 {
		return
	}
	cp := make([]string, len(domains))
	copy(cp, domains)
	go ResolveForSite(db, accountID, site, cp)
}

// CnamePair CDN 加速解析对：加速域名 → CDN 分配的 CNAME。
type CnamePair struct {
	Domain string
	Cname  string
}

// CnameForSiteSync 同步执行 CDN 接入解析：逐域名清理同名 A/AAAA，upsert CNAME 指向 CDN 分配值。
// 结果同步返回并写解析日志。
func CnameForSiteSync(db *gorm.DB, accountID uint, site string, pairs []CnamePair) []ResolveItem {
	m := New(db, "")
	var items []ResolveItem
	a, err := m.loadAccount(int(accountID))
	if err != nil {
		slog.Warn("CDN 接入解析失败", "site", site, "err", err)
		for _, pair := range pairs {
			items = append(items, ResolveItem{Domain: pair.Domain, Type: "CNAME", Value: pair.Cname, Action: "failed", Status: "failed", Message: "解析账户不存在"})
		}
		return items
	}
	p, err := m.providerFor(a)
	if err != nil {
		slog.Warn("CDN 接入解析失败", "site", site, "err", err)
		for _, pair := range pairs {
			items = append(items, ResolveItem{Domain: pair.Domain, Type: "CNAME", Value: pair.Cname, Action: "failed", Status: "failed", Message: err.Error()})
		}
		return items
	}
	for _, pair := range pairs {
		d := strings.TrimPrefix(cleanName(pair.Domain), "*.")
		cname := strings.TrimSpace(pair.Cname)
		if d == "" || !strings.Contains(d, ".") || cname == "" {
			continue
		}
		zone, sub, full, err := zoneFor(p, d)
		if err != nil {
			slog.Warn("CDN 接入解析失败", "site", site, "domain", d, "err", err)
			m.log(a.Provider, site, d, "CNAME", cname, "create", "failed", err.Error())
			items = append(items, ResolveItem{Domain: d, Type: "CNAME", Value: cname, Action: "failed", Status: "failed", Message: err.Error()})
			continue
		}
		items = append(items, m.clearNamedRecords(p, a.Provider, site, d, []string{"A", "AAAA"})...)
		recs, err := p.ListRecords(zone)
		if err != nil {
			slog.Warn("CDN 接入解析失败", "site", site, "domain", d, "err", err)
			m.log(a.Provider, site, d, "CNAME", cname, "create", "failed", err.Error())
			items = append(items, ResolveItem{Domain: d, Type: "CNAME", Value: cname, Action: "failed", Status: "failed", Message: "查询解析记录失败: " + err.Error()})
			continue
		}
		var hit *Record
		for i := range recs {
			if strings.EqualFold(recs[i].Type, "CNAME") && cleanName(recs[i].Name) == full {
				hit = &recs[i]
				break
			}
		}
		if hit != nil && strings.TrimSpace(hit.Value) == cname {
			m.log(a.Provider, site, d, "CNAME", cname, "skip", "success", "")
			items = append(items, ResolveItem{Domain: d, Type: "CNAME", Value: cname, Action: "skip", Status: "success"})
			continue
		}
		if hit != nil {
			if err := p.UpdateRecord(zone, hit.ID, sub, "CNAME", cname, 600); err != nil {
				slog.Warn("CDN 接入解析失败", "site", site, "domain", d, "err", err)
				m.log(a.Provider, site, d, "CNAME", cname, "update", "failed", err.Error())
				items = append(items, ResolveItem{Domain: d, Type: "CNAME", Value: cname, Action: "update", Status: "failed", Message: err.Error()})
				continue
			}
			m.log(a.Provider, site, d, "CNAME", cname, "update", "success", "")
			items = append(items, ResolveItem{Domain: d, Type: "CNAME", Value: cname, Action: "update", Status: "success"})
			continue
		}
		if _, err := p.CreateRecord(zone, sub, "CNAME", cname, 600); err != nil {
			slog.Warn("CDN 接入解析失败", "site", site, "domain", d, "err", err)
			m.log(a.Provider, site, d, "CNAME", cname, "create", "failed", err.Error())
			items = append(items, ResolveItem{Domain: d, Type: "CNAME", Value: cname, Action: "failed", Status: "failed", Message: err.Error()})
			continue
		}
		m.log(a.Provider, site, d, "CNAME", cname, "create", "success", "")
		items = append(items, ResolveItem{Domain: d, Type: "CNAME", Value: cname, Action: "create", Status: "success"})
	}
	return items
}

// CnameForSite 后台自动解析（兼容旧调用方）。
func CnameForSite(db *gorm.DB, accountID uint, site string, pairs []CnamePair) {
	CnameForSiteSync(db, accountID, site, pairs)
}

// CnameForSiteAsync 后台执行（建站流程不阻塞，旧调用方兼容）。
func CnameForSiteAsync(db *gorm.DB, accountID uint, site string, pairs []CnamePair) {
	if accountID == 0 || len(pairs) == 0 {
		return
	}
	cp := make([]CnamePair, len(pairs))
	copy(cp, pairs)
	go CnameForSite(db, accountID, site, cp)
}

// RemoveForSite 删除站点的接入解析记录（删除网站链路调用）：对每个绑定域名删除
// 同名 A/AAAA/CNAME 记录（直连与 CDN 接入写入的都可能存在）。accountID>0 只用该账户；
// 否则遍历全部 DNS 账户（记录在哪个账户的 zone 下就在哪删，zone 不在该账户属正常跳过）。
// 尽力而为：结果写解析日志并返回，失败不阻断删除。
func RemoveForSite(db *gorm.DB, accountID uint, site string, domains []string) []ResolveItem {
	m := New(db, "")
	var items []ResolveItem
	var accounts []DnsAccount
	if accountID > 0 {
		if a, err := m.loadAccount(int(accountID)); err == nil {
			accounts = append(accounts, *a)
		} else {
			slog.Warn("网站删除清理解析：账户不存在", "site", site, "err", err)
		}
	} else {
		m.db.Order("id ASC").Find(&accounts)
	}
	for i := range accounts {
		a := &accounts[i]
		p, err := m.providerFor(a)
		if err != nil {
			continue // 凭据失效等：跳过该账户
		}
		for _, d := range domains {
			d = strings.ToLower(strings.TrimSpace(d))
			if d == "" || !strings.Contains(d, ".") || net.ParseIP(d) != nil || strings.HasPrefix(d, "*.") {
				continue
			}
			zone, _, full, err := zoneFor(p, d)
			if err != nil {
				continue // zone 不在该账户：正常（换下一账户）
			}
			recs, err := p.ListRecords(zone)
			if err != nil {
				slog.Warn("网站删除清理解析：查询记录失败", "site", site, "domain", d, "provider", a.Provider, "err", err)
				continue
			}
			for j := range recs {
				rt := strings.ToUpper(recs[j].Type)
				if rt != "A" && rt != "AAAA" && rt != "CNAME" {
					continue
				}
				if cleanName(recs[j].Name) != full {
					continue
				}
				if err := p.DeleteRecord(zone, recs[j].ID); err != nil {
					m.log(a.Provider, site, d, rt, recs[j].Value, "delete", "failed", err.Error())
					items = append(items, ResolveItem{Domain: d, Type: rt, Value: recs[j].Value, Action: "delete", Status: "failed", Message: err.Error()})
				} else {
					m.log(a.Provider, site, d, rt, recs[j].Value, "delete", "success", "删除网站，清理接入解析")
					items = append(items, ResolveItem{Domain: d, Type: rt, Value: recs[j].Value, Action: "delete", Status: "success"})
				}
			}
		}
	}
	return items
}

// siteRef sites 表只读投影（域名接入同步解析用，避免反向依赖 website 模块）。
type siteRef struct {
	ID      uint   `gorm:"primaryKey"`
	Name    string
	Domains string
}

func (siteRef) TableName() string { return "sites" }

// splitSiteDomains 拆分站点绑定域名字段（空格/逗号/分号/换行分隔）。
func splitSiteDomains(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool { return r == ' ' || r == ',' || r == ';' || r == '\n' })
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}
