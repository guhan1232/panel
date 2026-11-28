// 华为云解析 DNS（官方 SDK：huaweicloud-sdk-go-v3/services/dns）。
// 公网解析为全局服务，region 仅决定接入端点，默认 cn-north-4 可管理全部公网 zone。
package dns

import (
	"fmt"
	"strings"

	"github.com/huaweicloud/huaweicloud-sdk-go-v3/core/auth/basic"
	dns "github.com/huaweicloud/huaweicloud-sdk-go-v3/services/dns/v2"
	dnsmodel "github.com/huaweicloud/huaweicloud-sdk-go-v3/services/dns/v2/model"
	dnsregion "github.com/huaweicloud/huaweicloud-sdk-go-v3/services/dns/v2/region"
)

type huaweiProvider struct {
	c *dns.DnsClient
}

func buildHuawei(fields map[string]string) (Provider, error) {
	region := strings.TrimSpace(fields["region"])
	if region == "" {
		region = "cn-north-4"
	}
	auth := basic.NewCredentialsBuilder().
		WithAk(fields["access_key"]).
		WithSk(fields["secret_key"]).
		Build()
	c := dns.NewDnsClient(
		dns.DnsClientBuilder().
			WithRegion(dnsregion.ValueOf(region)).
			WithCredential(auth).
			Build())
	return &huaweiProvider{c: c}, nil
}

func i32(v int32) *int32 { return &v }

func hwErr(op string, err error) error {
	if err == nil {
		return nil // 成功也走这里：不判 nil 会把 nil 包成「操作: <nil>」假错误
	}
	if det, ok := err.(fmt.Stringer); ok {
		return fmt.Errorf("%s: %s", op, det.String())
	}
	return fmt.Errorf("%s: %v", op, err)
}

// zoneID 按名称查 zone id（华为云记录集接口需要 zone id）。
func (p *huaweiProvider) zoneID(zone string) (string, error) {
	z := cleanName(zone)
	resp, err := p.c.ListPublicZones(&dnsmodel.ListPublicZonesRequest{Limit: i32(500)})
	if err != nil {
		return "", hwErr("查询域名列表", err)
	}
	if resp.Zones != nil {
		for _, zn := range *resp.Zones {
			if cleanName(*zn.Name) == z {
				return *zn.Id, nil
			}
		}
	}
	return "", fmt.Errorf("华为云账户中未找到域名 %s（请确认已在华为云云解析控制台添加该公网域名）", z)
}

func (p *huaweiProvider) ListZones() ([]Zone, error) {
	resp, err := p.c.ListPublicZones(&dnsmodel.ListPublicZonesRequest{Limit: i32(500)})
	if err != nil {
		return nil, hwErr("查询域名列表", err)
	}
	out := make([]Zone, 0)
	if resp.Zones != nil {
		for _, zn := range *resp.Zones {
			name := cleanName(*zn.Name)
			if name != "" && zn.Id != nil {
				out = append(out, Zone{ID: *zn.Id, Name: name})
			}
		}
	}
	return out, nil
}

func (p *huaweiProvider) ListRecords(zone string) ([]Record, error) {
	zid, err := p.zoneID(zone)
	if err != nil {
		return nil, err
	}
	resp, err := p.c.ListRecordSetsByZone(&dnsmodel.ListRecordSetsByZoneRequest{ZoneId: zid, Limit: i32(500)})
	if err != nil {
		return nil, hwErr("查询解析记录", err)
	}
	out := make([]Record, 0)
	if resp.Recordsets == nil {
		return out, nil
	}
	for _, rs := range *resp.Recordsets {
		// 华为云为 RRset：同名同类型可能聚合多值，取首个作为展示值
		val := ""
		if rs.Records != nil && len(*rs.Records) > 0 {
			val = strings.TrimSpace((*rs.Records)[0])
		}
		rec := Record{ID: *rs.Id, Name: cleanName(*rs.Name), Type: *rs.Type, Value: val, Line: "default"}
		if rs.Ttl != nil {
			rec.TTL = int(*rs.Ttl)
		}
		out = append(out, rec)
	}
	return out, nil
}

func (p *huaweiProvider) CreateRecord(zone, sub, rtype, value string, ttl int) (string, error) {
	zid, err := p.zoneID(zone)
	if err != nil {
		return "", err
	}
	resp, err := p.c.CreateRecordSet(&dnsmodel.CreateRecordSetRequest{
		ZoneId: zid,
		Body: &dnsmodel.CreateRecordSetRequestBody{
			Name:    fullName(sub, zone) + ".",
			Type:    rtype,
			Ttl:     i32(int32(ttl)),
			Records: []string{value},
		},
	})
	if err != nil {
		return "", hwErr("创建解析记录", err)
	}
	if resp.Id != nil {
		return *resp.Id, nil
	}
	return "", nil
}

func (p *huaweiProvider) UpdateRecord(zone, recordID, sub, rtype, value string, ttl int) error {
	zid, err := p.zoneID(zone)
	if err != nil {
		return err
	}
	records := []string{value}
	_, err = p.c.UpdateRecordSet(&dnsmodel.UpdateRecordSetRequest{
		ZoneId:      zid,
		RecordsetId: recordID,
		Body: &dnsmodel.UpdateRecordSetReq{
			Ttl:     i32(int32(ttl)),
			Records: &records,
		},
	})
	return hwErr("更新解析记录", err)
}

func (p *huaweiProvider) DeleteRecord(zone, recordID string) error {
	zid, err := p.zoneID(zone)
	if err != nil {
		return err
	}
	_, err = p.c.DeleteRecordSet(&dnsmodel.DeleteRecordSetRequest{
		ZoneId:      zid,
		RecordsetId: recordID,
	})
	return hwErr("删除解析记录", err)
}
