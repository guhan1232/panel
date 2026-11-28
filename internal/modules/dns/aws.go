// AWS Route 53（官方 SDK：aws-sdk-go-v2/service/route53）。
// 记录 ID 编码为 JSON（name/type/ttl/values，DELETE 变更批次需要完整记录值）。
package dns

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	rtypes "github.com/aws/aws-sdk-go-v2/service/route53/types"
)

type awsProvider struct {
	c *route53.Client
}

func buildAWS(fields map[string]string) (Provider, error) {
	region := strings.TrimSpace(fields["region"])
	if region == "" {
		region = "us-east-1"
	}
	cfg, err := config.LoadDefaultConfig(context.Background(),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			fields["access_key"], fields["secret_key"], "")),
		config.WithRegion(region))
	if err != nil {
		return nil, fmt.Errorf("构造 AWS 客户端失败: %v", err)
	}
	return &awsProvider{c: route53.NewFromConfig(cfg)}, nil
}

func awsErr(op string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %v", op, err)
}

func awsCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 60*time.Second)
}

// hostedZoneID 名称 → hostedzone id。
func (p *awsProvider) hostedZoneID(zone string) (string, error) {
	z := cleanName(zone)
	ctx, cancel := awsCtx()
	defer cancel()
	var marker *string
	for i := 0; i < 20; i++ {
		out, err := p.c.ListHostedZones(ctx, &route53.ListHostedZonesInput{Marker: marker})
		if err != nil {
			return "", awsErr("查询域名列表", err)
		}
		for _, hz := range out.HostedZones {
			if cleanName(aws.ToString(hz.Name)) == z {
				return strings.TrimPrefix(aws.ToString(hz.Id), "/hostedzone/"), nil
			}
		}
		if !out.IsTruncated {
			break
		}
		marker = out.NextMarker
	}
	return "", fmt.Errorf("AWS 账户中未找到托管区域 %s", z)
}

func (p *awsProvider) ListZones() ([]Zone, error) {
	ctx, cancel := awsCtx()
	defer cancel()
	var out []Zone
	var marker *string
	for i := 0; i < 20; i++ {
		res, err := p.c.ListHostedZones(ctx, &route53.ListHostedZonesInput{Marker: marker})
		if err != nil {
			return nil, awsErr("查询域名列表", err)
		}
		for _, z := range res.HostedZones {
			name := cleanName(aws.ToString(z.Name))
			if name != "" {
				out = append(out, Zone{ID: strings.TrimPrefix(aws.ToString(z.Id), "/hostedzone/"), Name: name})
			}
		}
		if !res.IsTruncated {
			break
		}
		marker = res.NextMarker
	}
	return out, nil
}

func awsRecordName(name string, rtypes rtypes.RRType) string {
	return fmt.Sprintf("%s|%s", cleanName(name), strings.ToUpper(string(rtypes)))
}

// encodeRecordID DELETE 需要 name/type/ttl/values 完整信息，JSON+base64 编码。
func encodeRecordID(name, rtype string, ttl int64, values []string) string {
	raw, _ := json.Marshal(map[string]any{"n": name, "t": rtype, "ttl": ttl, "v": values})
	return base64.StdEncoding.EncodeToString(raw)
}

type awsRecordMeta struct {
	Name string   `json:"n"`
	Type string   `json:"t"`
	TTL  int64    `json:"ttl"`
	Vals []string `json:"v"`
}

func decodeRecordID(id string) (*awsRecordMeta, error) {
	raw, err := base64.StdEncoding.DecodeString(id)
	if err != nil {
		return nil, fmt.Errorf("记录 ID 非法")
	}
	var m awsRecordMeta
	if json.Unmarshal(raw, &m) != nil {
		return nil, fmt.Errorf("记录 ID 非法")
	}
	return &m, nil
}

func rrTypeOf(rtype string) (rtypes.RRType, error) {
	switch strings.ToUpper(rtype) {
	case "A":
		return rtypes.RRTypeA, nil
	case "AAAA":
		return rtypes.RRTypeAaaa, nil
	case "CNAME":
		return rtypes.RRTypeCname, nil
	case "TXT":
		return rtypes.RRTypeTxt, nil
	case "MX":
		return rtypes.RRTypeMx, nil
	}
	return "", fmt.Errorf("Route 53 不支持的记录类型: %s", rtype)
}

func rrValues(rtype, value string) []rtypes.ResourceRecord {
	switch strings.ToUpper(rtype) {
	case "TXT":
		return []rtypes.ResourceRecord{{Value: aws.String(fmt.Sprintf("%q", value))}}
	}
	return []rtypes.ResourceRecord{{Value: aws.String(value)}}
}

func rrDisplayValue(rtype string, rr rtypes.ResourceRecordSet) string {
	if len(rr.ResourceRecords) == 0 {
		return ""
	}
	v := aws.ToString(rr.ResourceRecords[0].Value)
	// TXT 记录 SDK 返回带引号形式，展示去引号
	if strings.ToUpper(string(rr.Type)) == "TXT" {
		v = strings.Trim(v, `"`)
	}
	return v
}

func (p *awsProvider) ListRecords(zone string) ([]Record, error) {
	zid, err := p.hostedZoneID(zone)
	if err != nil {
		return nil, err
	}
	ctx, cancel := awsCtx()
	defer cancel()
	var out []Record
	var marker *string
	for i := 0; i < 20; i++ {
		res, err := p.c.ListResourceRecordSets(ctx, &route53.ListResourceRecordSetsInput{
			HostedZoneId: aws.String(zid), StartRecordName: marker, MaxItems: aws.Int32(100),
		})
		if err != nil {
			return nil, awsErr("查询解析记录", err)
		}
		for _, rr := range res.ResourceRecordSets {
			t := strings.ToUpper(string(rr.Type))
			if t == "SOA" || t == "NS" {
				continue // 系统记录不展示/不可编辑
			}
			vals := make([]string, 0, len(rr.ResourceRecords))
			for _, v := range rr.ResourceRecords {
				vals = append(vals, aws.ToString(v.Value))
			}
			var ttl int64
			if rr.TTL != nil {
				ttl = *rr.TTL
			}
			out = append(out, Record{
				ID:    encodeRecordID(aws.ToString(rr.Name), t, ttl, vals),
				Name:  cleanName(aws.ToString(rr.Name)),
				Type:  t,
				Value: rrDisplayValue(t, rr),
				TTL:   int(ttl),
			})
		}
		if !res.IsTruncated {
			break
		}
		marker = res.NextRecordName
	}
	return out, nil
}

func (p *awsProvider) CreateRecord(zone, sub, rtype, value string, ttl int) (string, error) {
	zid, err := p.hostedZoneID(zone)
	if err != nil {
		return "", err
	}
	rt, err := rrTypeOf(rtype)
	if err != nil {
		return "", err
	}
	ctx, cancel := awsCtx()
	defer cancel()
	fqdn := fullName(sub, zone)
	_, err = p.c.ChangeResourceRecordSets(ctx, &route53.ChangeResourceRecordSetsInput{
		HostedZoneId: aws.String(zid),
		ChangeBatch: &rtypes.ChangeBatch{Changes: []rtypes.Change{{
			Action: rtypes.ChangeActionCreate,
			ResourceRecordSet: &rtypes.ResourceRecordSet{
				Name:            aws.String(fqdn),
				Type:            rt,
				TTL:             aws.Int64(int64(ttl)),
				ResourceRecords: rrValues(rtype, value),
			},
		}}},
	})
	if err != nil {
		return "", awsErr("创建解析记录", err)
	}
	return encodeRecordID(fqdn, strings.ToUpper(rtype), int64(ttl), []string{value}), nil
}

func (p *awsProvider) UpdateRecord(zone, recordID, sub, rtype, value string, ttl int) error {
	m, err := decodeRecordID(recordID)
	if err != nil {
		return err
	}
	zid, err := p.hostedZoneID(zone)
	if err != nil {
		return err
	}
	rt, err := rrTypeOf(rtype)
	if err != nil {
		return err
	}
	// 先 DELETE 旧值再 UPSERT 新值（同 name+type 多值场景需完整旧值）
	changes := []rtypes.Change{{
		Action: rtypes.ChangeActionDelete,
		ResourceRecordSet: &rtypes.ResourceRecordSet{
			Name: aws.String(m.Name), Type: rtypes.RRType(strings.ToUpper(m.Type)),
			TTL: aws.Int64(m.TTL),
			ResourceRecords: ptrRecords(m.Vals),
		},
	}, {
		Action: rtypes.ChangeActionUpsert,
		ResourceRecordSet: &rtypes.ResourceRecordSet{
			Name: aws.String(fullName(sub, zone)), Type: rt,
			TTL: aws.Int64(int64(ttl)), ResourceRecords: rrValues(rtype, value),
		},
	}}
	ctx, cancel := awsCtx()
	defer cancel()
	_, err = p.c.ChangeResourceRecordSets(ctx, &route53.ChangeResourceRecordSetsInput{
		HostedZoneId: aws.String(zid), ChangeBatch: &rtypes.ChangeBatch{Changes: changes},
	})
	if err != nil {
		return awsErr("更新解析记录", err)
	}
	return nil
}

func ptrRecords(vals []string) []rtypes.ResourceRecord {
	out := make([]rtypes.ResourceRecord, 0, len(vals))
	for _, v := range vals {
		out = append(out, rtypes.ResourceRecord{Value: aws.String(v)})
	}
	return out
}

func (p *awsProvider) DeleteRecord(zone, recordID string) error {
	m, err := decodeRecordID(recordID)
	if err != nil {
		return err
	}
	zid, err := p.hostedZoneID(zone)
	if err != nil {
		return err
	}
	ctx, cancel := awsCtx()
	defer cancel()
	_, err = p.c.ChangeResourceRecordSets(ctx, &route53.ChangeResourceRecordSetsInput{
		HostedZoneId: aws.String(zid),
		ChangeBatch: &rtypes.ChangeBatch{Changes: []rtypes.Change{{
			Action: rtypes.ChangeActionDelete,
			ResourceRecordSet: &rtypes.ResourceRecordSet{
				Name: aws.String(m.Name), Type: rtypes.RRType(strings.ToUpper(m.Type)),
				TTL: aws.Int64(m.TTL), ResourceRecords: ptrRecords(m.Vals),
			},
		}}},
	})
	if err != nil {
		return awsErr("删除解析记录", err)
	}
	return nil
}
