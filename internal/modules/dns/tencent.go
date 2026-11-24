// 腾讯云 DNSPod（官方 SDK：tencentcloud-sdk-go/tencentcloud/dnspod）。
package dns

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/common"
	"github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/common/errors"
	"github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/common/profile"
	dnspod "github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/dnspod/v20210323"
)

type tencentProvider struct {
	c *dnspod.Client
}

func buildTencent(fields map[string]string) (Provider, error) {
	cred := common.NewCredential(fields["secret_id"], fields["secret_key"])
	cpf := profile.NewClientProfile()
	c, err := dnspod.NewClient(cred, "", cpf)
	if err != nil {
		return nil, fmt.Errorf("构造腾讯云客户端失败: %v", err)
	}
	return &tencentProvider{c: c}, nil
}

func sval(p *string) string {
	if p != nil {
		return *p
	}
	return ""
}

func u64val(p *uint64) uint64 {
	if p != nil {
		return *p
	}
	return 0
}

// noRecordErr DNSPod 查询记录为空时返回特定错误码，视为空列表。
func noRecordErr(err error) bool {
	if e, ok := err.(*errors.TencentCloudSDKError); ok {
		code := strings.ToUpper(e.Code)
		return strings.Contains(code, "NORECORD") ||
			strings.Contains(code, "NODATA") ||
			code == "RESOURCENOTFOUND.NORECORDOFDOMAIN" ||
			code == "RESOURCENOTFOUND.NODATAEXISTS"
	}
	return false
}

func (p *tencentProvider) ListZones() ([]Zone, error) {
	var out []Zone
	offset := int64(0)
	for {
		resp, err := p.c.DescribeDomainList(&dnspod.DescribeDomainListRequest{
			Offset: common.Int64Ptr(offset),
			Limit:  common.Int64Ptr(500),
		})
		if err != nil {
			return nil, fmt.Errorf("查询域名列表: %v", err)
		}
		if resp.Response == nil || len(resp.Response.DomainList) == 0 {
			break
		}
		for _, d := range resp.Response.DomainList {
			name := cleanName(sval(d.Name))
			if name != "" {
				out = append(out, Zone{ID: name, Name: name})
			}
		}
		offset += int64(len(resp.Response.DomainList))
		if len(resp.Response.DomainList) < 500 {
			break
		}
	}
	return out, nil
}

func (p *tencentProvider) ListRecords(zone string) ([]Record, error) {
	z := cleanName(zone)
	resp, err := p.c.DescribeRecordList(&dnspod.DescribeRecordListRequest{Domain: common.StringPtr(z)})
	if err != nil {
		if noRecordErr(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("查询解析记录: %v", err)
	}
	if resp.Response == nil {
		return nil, nil
	}
	out := make([]Record, 0, len(resp.Response.RecordList))
	for _, r := range resp.Response.RecordList {
		sub := cleanName(sval(r.Name))
		name := fullName(sub, z)
		out = append(out, Record{
			ID:    strconv.FormatUint(u64val(r.RecordId), 10),
			Name:  name,
			Type:  sval(r.Type),
			Value: strings.TrimSpace(sval(r.Value)),
			TTL:   int(u64val(r.TTL)),
			Line:  sval(r.Line),
		})
	}
	return out, nil
}

func (p *tencentProvider) CreateRecord(zone, sub, rtype, value string, ttl int) (string, error) {
	resp, err := p.c.CreateRecord(&dnspod.CreateRecordRequest{
		Domain:     common.StringPtr(cleanName(zone)),
		SubDomain:  common.StringPtr(cleanName(sub)),
		RecordType: common.StringPtr(rtype),
		RecordLine: common.StringPtr("默认"),
		Value:      common.StringPtr(value),
		TTL:        common.Uint64Ptr(uint64(ttl)),
	})
	if err != nil {
		return "", fmt.Errorf("创建解析记录: %v", err)
	}
	if resp.Response != nil {
		return strconv.FormatUint(u64val(resp.Response.RecordId), 10), nil
	}
	return "", nil
}

func (p *tencentProvider) UpdateRecord(zone, recordID, sub, rtype, value string, ttl int) error {
	rid, err := strconv.ParseUint(recordID, 10, 64)
	if err != nil {
		return fmt.Errorf("记录 ID 非法: %s", recordID)
	}
	_, err = p.c.ModifyRecord(&dnspod.ModifyRecordRequest{
		Domain:     common.StringPtr(cleanName(zone)),
		RecordId:   common.Uint64Ptr(rid),
		SubDomain:  common.StringPtr(cleanName(sub)),
		RecordType: common.StringPtr(rtype),
		RecordLine: common.StringPtr("默认"),
		Value:      common.StringPtr(value),
		TTL:        common.Uint64Ptr(uint64(ttl)),
	})
	if err != nil {
		return fmt.Errorf("更新解析记录: %v", err)
	}
	return nil
}

func (p *tencentProvider) DeleteRecord(zone, recordID string) error {
	rid, err := strconv.ParseUint(recordID, 10, 64)
	if err != nil {
		return fmt.Errorf("记录 ID 非法: %s", recordID)
	}
	_, err = p.c.DeleteRecord(&dnspod.DeleteRecordRequest{
		Domain:   common.StringPtr(cleanName(zone)),
		RecordId: common.Uint64Ptr(rid),
	})
	if err != nil {
		return fmt.Errorf("删除解析记录: %v", err)
	}
	return nil
}
