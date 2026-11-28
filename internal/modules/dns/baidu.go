// 百度智能云解析 DNS（官方 SDK：bce-sdk-go/services/dns，云解析 BCD）。
package dns

import (
	"fmt"
	"strings"

	"github.com/baidubce/bce-sdk-go/services/dns"
)

type baiduProvider struct {
	c *dns.Client
}

func buildBaidu(fields map[string]string) (Provider, error) {
	c, err := dns.NewClient(fields["access_key"], fields["secret_key"], "dns.baidubce.com")
	if err != nil {
		return nil, fmt.Errorf("构造百度云客户端失败: %v", err)
	}
	return &baiduProvider{c: c}, nil
}

func bdErr(op string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %v", op, err)
}

func (p *baiduProvider) ListZones() ([]Zone, error) {
	var out []Zone
	marker := ""
	for i := 0; i < 50; i++ {
		resp, err := p.c.ListZone(&dns.ListZoneRequest{Marker: marker, MaxKeys: 100})
		if err != nil {
			return nil, bdErr("查询域名列表", err)
		}
		for _, z := range resp.Zones {
			name := cleanName(z.Name)
			if name != "" {
				out = append(out, Zone{ID: name, Name: name})
			}
		}
		if !resp.IsTruncated || resp.NextMarker == "" {
			break
		}
		marker = resp.NextMarker
	}
	return out, nil
}

func (p *baiduProvider) ListRecords(zone string) ([]Record, error) {
	z := cleanName(zone)
	var out []Record
	marker := ""
	for i := 0; i < 50; i++ {
		resp, err := p.c.ListRecord(z, &dns.ListRecordRequest{Marker: marker, MaxKeys: 100})
		if err != nil {
			return nil, bdErr("查询解析记录", err)
		}
		for _, r := range resp.Records {
			out = append(out, Record{
				ID:    r.Id,
				Name:  fullName(cleanName(r.Rr), z),
				Type:  r.Type,
				Value: strings.TrimSpace(r.Value),
				TTL:   int(r.Ttl),
				Line:  r.Line,
			})
		}
		if !resp.IsTruncated || resp.NextMarker == "" {
			break
		}
		marker = resp.NextMarker
	}
	return out, nil
}

func (p *baiduProvider) CreateRecord(zone, sub, rtype, value string, ttl int) (string, error) {
	z := cleanName(zone)
	rr := cleanName(sub)
	if rr == "@" {
		rr = ""
	}
	ttl32 := int32(ttl)
	line := "default"
	// CreateRecord 无返回 ID，创建后按 rr+type 检索获取
	if err := p.c.CreateRecord(z, &dns.CreateRecordRequest{
		Rr: rr, Type: rtype, Value: value, Ttl: &ttl32, Line: &line,
	}, ""); err != nil {
		return "", bdErr("创建解析记录", err)
	}
	resp, err := p.c.ListRecord(z, &dns.ListRecordRequest{Rr: rr, MaxKeys: 100})
	if err != nil {
		return "", nil // 记录已创建，仅 ID 回查失败，不阻断
	}
	for _, r := range resp.Records {
		if strings.EqualFold(r.Type, rtype) && strings.TrimSpace(r.Value) == value {
			return r.Id, nil
		}
	}
	return "", nil
}

func (p *baiduProvider) UpdateRecord(zone, recordID, sub, rtype, value string, ttl int) error {
	rr := cleanName(sub)
	if rr == "@" {
		rr = ""
	}
	ttl32 := int32(ttl)
	if err := p.c.UpdateRecord(cleanName(zone), recordID, &dns.UpdateRecordRequest{
		Rr: rr, Type: rtype, Value: value, Ttl: &ttl32,
	}, ""); err != nil {
		return bdErr("更新解析记录", err)
	}
	return nil
}

func (p *baiduProvider) DeleteRecord(zone, recordID string) error {
	if err := p.c.DeleteRecord(cleanName(zone), recordID, ""); err != nil {
		return bdErr("删除解析记录", err)
	}
	return nil
}
