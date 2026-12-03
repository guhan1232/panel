// Cloudflare（官方 SDK：cloudflare-go/v4，API Token 鉴权）。
package dns

import (
	"context"
	"fmt"
	"strings"
	"time"

	cf "github.com/cloudflare/cloudflare-go/v4"
	"github.com/cloudflare/cloudflare-go/v4/dns"
	"github.com/cloudflare/cloudflare-go/v4/option"
	"github.com/cloudflare/cloudflare-go/v4/zones"
)

type cloudflareProvider struct {
	c *cf.Client
}

func buildCloudflare(fields map[string]string) (Provider, error) {
	c := cf.NewClient(option.WithAPIToken(fields["api_token"]))
	return &cloudflareProvider{c: c}, nil
}

func cfErr(op string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %v", op, err)
}

func cfCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 60*time.Second)
}

// zoneID 名称 → zone id（zones 包过滤查询）。
func (p *cloudflareProvider) zoneID(zone string) (string, error) {
	z := cleanName(zone)
	ctx, cancel := cfCtx()
	defer cancel()
	auto := p.c.Zones.ListAutoPaging(ctx, zones.ZoneListParams{Name: cf.F(z)})
	for auto.Next() {
		zn := auto.Current()
		if cleanName(zn.Name) == z {
			return zn.ID, nil
		}
	}
	if err := auto.Err(); err != nil {
		return "", cfErr("查询域名列表", err)
	}
	return "", fmt.Errorf("Cloudflare 账户中未找到域名 %s", z)
}

func (p *cloudflareProvider) ListZones() ([]Zone, error) {
	ctx, cancel := cfCtx()
	defer cancel()
	var out []Zone
	auto := p.c.Zones.ListAutoPaging(ctx, zones.ZoneListParams{PerPage: cf.F(float64(100))})
	for auto.Next() {
		zn := auto.Current()
		name := cleanName(zn.Name)
		if name != "" {
			out = append(out, Zone{ID: zn.ID, Name: name})
		}
	}
	if err := auto.Err(); err != nil {
		return nil, cfErr("查询域名列表", err)
	}
	return out, nil
}

// cfRecord 提取记录统一字段（v4 响应为联合类型，逐成员断言）。
func cfRecord(v dns.RecordResponse) (id, name, rtype, content string, ttl float64, ok bool) {
	switch r := v.AsUnion().(type) {
	case dns.RecordResponseARecord:
		return r.ID, r.Name, "A", r.Content, float64(r.TTL), true
	case dns.RecordResponseAAAARecord:
		return r.ID, r.Name, "AAAA", r.Content, float64(r.TTL), true
	case dns.RecordResponseCNAMERecord:
		return r.ID, r.Name, "CNAME", r.Content, float64(r.TTL), true
	case dns.RecordResponseTXTRecord:
		return r.ID, r.Name, "TXT", r.Content, float64(r.TTL), true
	case dns.RecordResponseMXRecord:
		return r.ID, r.Name, "MX", r.Content, float64(r.TTL), true
	case dns.RecordResponseNSRecord:
		return r.ID, r.Name, "NS", r.Content, float64(r.TTL), true
	}
	return "", "", "", "", 0, false
}

func (p *cloudflareProvider) ListRecords(zone string) ([]Record, error) {
	zid, err := p.zoneID(zone)
	if err != nil {
		return nil, err
	}
	ctx, cancel := cfCtx()
	defer cancel()
	var out []Record
	auto := p.c.DNS.Records.ListAutoPaging(ctx, dns.RecordListParams{ZoneID: cf.F(zid)})
	for auto.Next() {
		id, name, rtype, content, ttl, ok := cfRecord(auto.Current())
		if !ok {
			continue
		}
		out = append(out, Record{
			ID: id, Name: cleanName(name), Type: rtype,
			Value: strings.TrimSpace(content), TTL: int(ttl),
		})
	}
	if err := auto.Err(); err != nil {
		return nil, cfErr("查询解析记录", err)
	}
	return out, nil
}

// cfNewParam 按类型构造创建参数（v4 各类型独立 Body 结构，直接实现联合接口）。
func cfNewParam(name, rtype, value string, ttl int) dns.RecordNewParamsBodyUnion {
	t := cf.F(dns.TTL(ttl))
	switch strings.ToUpper(rtype) {
	case "A":
		return dns.ARecordParam{Name: cf.F(name), Type: cf.F(dns.ARecordTypeA), Content: cf.F(value), TTL: t}
	case "AAAA":
		return dns.AAAARecordParam{Name: cf.F(name), Type: cf.F(dns.AAAARecordTypeAAAA), Content: cf.F(value), TTL: t}
	case "CNAME":
		return dns.CNAMERecordParam{Name: cf.F(name), Type: cf.F(dns.CNAMERecordTypeCNAME), Content: cf.F(value), TTL: t}
	case "TXT":
		return dns.TXTRecordParam{Name: cf.F(name), Type: cf.F(dns.TXTRecordTypeTXT), Content: cf.F(value), TTL: t}
	case "MX":
		return dns.MXRecordParam{Name: cf.F(name), Type: cf.F(dns.MXRecordTypeMX), Content: cf.F(value), Priority: cf.F(float64(10)), TTL: t}
	case "NS":
		return dns.NSRecordParam{Name: cf.F(name), Type: cf.F(dns.NSRecordTypeNS), Content: cf.F(value), TTL: t}
	}
	return nil
}

func (p *cloudflareProvider) CreateRecord(zone, sub, rtype, value string, ttl int) (string, error) {
	zid, err := p.zoneID(zone)
	if err != nil {
		return "", err
	}
	body := cfNewParam(fullName(sub, zone), rtype, value, ttl)
	if body == nil {
		return "", fmt.Errorf("Cloudflare 不支持的记录类型: %s", rtype)
	}
	ctx, cancel := cfCtx()
	defer cancel()
	res, err := p.c.DNS.Records.New(ctx, dns.RecordNewParams{ZoneID: cf.F(zid), Body: body})
	if err != nil {
		return "", cfErr("创建解析记录", err)
	}
	if res != nil {
		if id, _, _, _, _, ok := cfRecord(*res); ok {
			return id, nil
		}
	}
	return "", nil
}

// UpdateRecord 先校验参数，再原位更新；任何失败都不删除旧记录或更换其 ID。
func (p *cloudflareProvider) UpdateRecord(zone, recordID, sub, rtype, value string, ttl int) error {
	body, ok := cfNewParam(fullName(sub, zone), rtype, value, ttl).(dns.RecordUpdateParamsBodyUnion)
	if !ok {
		return fmt.Errorf("Cloudflare 不支持的记录类型: %s", rtype)
	}
	if strings.TrimSpace(recordID) == "" {
		return fmt.Errorf("Cloudflare 更新记录 ID 不能为空")
	}
	zid, err := p.zoneID(zone)
	if err != nil {
		return err
	}
	ctx, cancel := cfCtx()
	defer cancel()
	_, err = p.c.DNS.Records.Update(ctx, recordID, dns.RecordUpdateParams{ZoneID: cf.F(zid), Body: body})
	return cfErr("更新解析记录", err)
}

func (p *cloudflareProvider) DeleteRecord(zone, recordID string) error {
	zid, err := p.zoneID(zone)
	if err != nil {
		return err
	}
	ctx, cancel := cfCtx()
	defer cancel()
	if _, err := p.c.DNS.Records.Delete(ctx, recordID, dns.RecordDeleteParams{ZoneID: cf.F(zid)}); err != nil {
		return cfErr("删除解析记录", err)
	}
	return nil
}
