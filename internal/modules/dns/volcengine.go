// 火山引擎云解析 DNS（官方 SDK：volcengine-go-sdk/service/dns）。
package dns

import (
	"fmt"
	"strings"

	dnssdk "github.com/volcengine/volcengine-go-sdk/service/dns"
	"github.com/volcengine/volcengine-go-sdk/volcengine"
	"github.com/volcengine/volcengine-go-sdk/volcengine/credentials"
	"github.com/volcengine/volcengine-go-sdk/volcengine/session"
)

type volcProvider struct {
	c *dnssdk.DNS
}

func buildVolcengine(fields map[string]string) (Provider, error) {
	cfg := volcengine.NewConfig().
		WithRegion("cn-north-1").
		WithCredentials(credentials.NewStaticCredentials(fields["access_key"], fields["secret_key"], ""))
	sess, err := session.NewSession(cfg)
	if err != nil {
		return nil, fmt.Errorf("构造火山引擎会话失败: %v", err)
	}
	return &volcProvider{c: dnssdk.New(sess)}, nil
}

func vcErr(op string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %v", op, err)
}

func i64p(v int64) *int64 { return &v }
func strp(v string) *string { return &v }
func i32p(v int32) *int32 { return &v }

func vstr(p *string) string {
	if p != nil {
		return *p
	}
	return ""
}

// zoneID 按名称查 ZID（火山记录接口需要数字 zone id）。
func (p *volcProvider) zoneID(zone string) (int64, error) {
	z := cleanName(zone)
	for page := int32(1); page <= 50; page++ {
		out, err := p.c.ListZones(&dnssdk.ListZonesInput{PageNumber: i32p(page), PageSize: i32p(100)})
		if err != nil {
			return 0, vcErr("查询域名列表", err)
		}
		for _, zn := range out.Zones {
			if cleanName(vstr(zn.ZoneName)) == z && zn.ZID != nil {
				return int64(*zn.ZID), nil
			}
		}
		if out.Total != nil && page*100 >= *out.Total {
			break
		}
	}
	return 0, fmt.Errorf("火山引擎账户中未找到域名 %s（请确认已在火山引擎云解析控制台添加该域名）", z)
}

func (p *volcProvider) ListZones() ([]Zone, error) {
	var out []Zone
	for page := int32(1); page <= 50; page++ {
		res, err := p.c.ListZones(&dnssdk.ListZonesInput{PageNumber: i32p(page), PageSize: i32p(100)})
		if err != nil {
			return nil, vcErr("查询域名列表", err)
		}
		for _, zn := range res.Zones {
			name := cleanName(vstr(zn.ZoneName))
			if name != "" {
				out = append(out, Zone{ID: name, Name: name})
			}
		}
		if res.Total != nil && page*100 >= *res.Total {
			break
		}
	}
	return out, nil
}

func (p *volcProvider) ListRecords(zone string) ([]Record, error) {
	zid, err := p.zoneID(zone)
	if err != nil {
		return nil, err
	}
	z := cleanName(zone)
	var out []Record
	for page := int32(1); page <= 50; page++ {
		res, err := p.c.ListRecords(&dnssdk.ListRecordsInput{ZID: i64p(zid), PageNumber: i32p(page), PageSize: i32p(100)})
		if err != nil {
			return nil, vcErr("查询解析记录", err)
		}
		for _, r := range res.Records {
			rec := Record{Name: fullName(cleanName(vstr(r.Host)), z)}
			if r.RecordID != nil {
				rec.ID = *r.RecordID
			}
			if r.Type != nil {
				rec.Type = *r.Type
			}
			if r.Value != nil {
				rec.Value = strings.TrimSpace(*r.Value)
			}
			if r.TTL != nil {
				rec.TTL = int(*r.TTL)
			}
			if r.Line != nil {
				rec.Line = *r.Line
			}
			out = append(out, rec)
		}
		if res.TotalCount != nil && page*100 >= *res.TotalCount {
			break
		}
	}
	return out, nil
}

func (p *volcProvider) CreateRecord(zone, sub, rtype, value string, ttl int) (string, error) {
	zid, err := p.zoneID(zone)
	if err != nil {
		return "", err
	}
	out, err := p.c.CreateRecord(&dnssdk.CreateRecordInput{
		ZID:   i64p(zid),
		Host:  strp(cleanName(sub)),
		Type:  strp(rtype),
		Value: strp(value),
		TTL:   i32p(int32(ttl)),
		Line:  strp("default"),
	})
	if err != nil {
		return "", vcErr("创建解析记录", err)
	}
	if out.RecordID != nil {
		return *out.RecordID, nil
	}
	return "", nil
}

func (p *volcProvider) UpdateRecord(zone, recordID, sub, rtype, value string, ttl int) error {
	_, err := p.c.UpdateRecord(&dnssdk.UpdateRecordInput{
		RecordID: strp(recordID),
		Host:     strp(cleanName(sub)),
		Type:     strp(rtype),
		Value:    strp(value),
		TTL:      i32p(int32(ttl)),
		Line:     strp("default"),
	})
	if err != nil {
		return vcErr("更新解析记录", err)
	}
	return nil
}

func (p *volcProvider) DeleteRecord(zone, recordID string) error {
	if _, err := p.c.DeleteRecord(&dnssdk.DeleteRecordInput{RecordID: strp(recordID)}); err != nil {
		return vcErr("删除解析记录", err)
	}
	return nil
}
