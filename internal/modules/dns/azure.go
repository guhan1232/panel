// Azure DNS（官方 SDK：azure-sdk-for-go/sdk/resourcemanager/dns + azidentity）。
// 记录 ID 统一编码为 Azure 资源 ID（内含资源组/记录类型/相对名，更新删除时解析）。
package dns

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/dns/armdns"
)

type azureProvider struct {
	cred        *azidentity.ClientSecretCredential
	subID       string
	recordSets  *armdns.RecordSetsClient
}

func buildAzure(fields map[string]string) (Provider, error) {
	cred, err := azidentity.NewClientSecretCredential(
		fields["tenant_id"], fields["client_id"], fields["client_secret"], nil)
	if err != nil {
		return nil, fmt.Errorf("构造 Azure 凭据失败: %v", err)
	}
	subID := fields["subscription_id"]
	rs, err := armdns.NewRecordSetsClient(subID, cred, nil)
	if err != nil {
		return nil, fmt.Errorf("构造 Azure 记录集客户端失败: %v", err)
	}
	return &azureProvider{cred: cred, subID: subID, recordSets: rs}, nil
}

func azErr(op string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %v", op, err)
}

func azCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 60*time.Second)
}

func (p *azureProvider) zonesClient() (*armdns.ZonesClient, error) {
	return armdns.NewZonesClient(p.subID, p.cred, nil)
}

// parseZoneID 从 zone 资源 ID 中解析资源组与 zone 名。
func parseZoneID(id string) (rg, zone string) {
	segs := strings.Split(strings.Trim(id, "/"), "/")
	zone = segs[len(segs)-1]
	for i, s := range segs {
		if strings.EqualFold(s, "resourceGroups") && i+1 < len(segs) {
			rg = segs[i+1]
		}
	}
	return
}

func (p *azureProvider) ListZones() ([]Zone, error) {
	zc, err := p.zonesClient()
	if err != nil {
		return nil, azErr("构造客户端", err)
	}
	ctx, cancel := azCtx()
	defer cancel()
	var out []Zone
	pager := zc.NewListPager(nil)
	for pager.More() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, azErr("查询域名列表", err)
		}
		for _, z := range page.Value {
			name := cleanName(*z.Name)
			if name != "" {
				out = append(out, Zone{ID: name, Name: name})
			}
		}
	}
	return out, nil
}

// azType 记录类型 → armdns.RecordType。
func azType(rtype string) (armdns.RecordType, error) {
	switch strings.ToUpper(rtype) {
	case "A":
		return armdns.RecordTypeA, nil
	case "AAAA":
		return armdns.RecordTypeAAAA, nil
	case "CNAME":
		return armdns.RecordTypeCNAME, nil
	case "TXT":
		return armdns.RecordTypeTXT, nil
	case "MX":
		return armdns.RecordTypeMX, nil
	}
	return "", fmt.Errorf("Azure DNS 不支持的记录类型: %s", rtype)
}

// azProps 构造记录集属性。
func azProps(rtype, value string, ttl int) *armdns.RecordSetProperties {
	t := int64(ttl)
	props := &armdns.RecordSetProperties{TTL: &t}
	switch strings.ToUpper(rtype) {
	case "A":
		props.ARecords = []*armdns.ARecord{{IPv4Address: &value}}
	case "AAAA":
		props.AaaaRecords = []*armdns.AaaaRecord{{IPv6Address: &value}}
	case "CNAME":
		props.CnameRecord = &armdns.CnameRecord{Cname: &value}
	case "TXT":
		v := value
		props.TxtRecords = []*armdns.TxtRecord{{Value: []*string{&v}}}
	case "MX":
		props.MxRecords = []*armdns.MxRecord{{Exchange: &value, Preference: int32Ptr(10)}}
	}
	return props
}

func int32Ptr(v int32) *int32 { return &v }

// azRecordValue 从记录集属性中取展示值。
func azRecordValue(rtype string, props *armdns.RecordSetProperties) string {
	if props == nil {
		return ""
	}
	switch strings.ToUpper(rtype) {
	case "A":
		if len(props.ARecords) > 0 && props.ARecords[0].IPv4Address != nil {
			return *props.ARecords[0].IPv4Address
		}
	case "AAAA":
		if len(props.AaaaRecords) > 0 && props.AaaaRecords[0].IPv6Address != nil {
			return *props.AaaaRecords[0].IPv6Address
		}
	case "CNAME":
		if props.CnameRecord != nil && props.CnameRecord.Cname != nil {
			return *props.CnameRecord.Cname
		}
	case "TXT":
		if len(props.TxtRecords) > 0 && len(props.TxtRecords[0].Value) > 0 && props.TxtRecords[0].Value[0] != nil {
			return *props.TxtRecords[0].Value[0]
		}
	case "MX":
		if len(props.MxRecords) > 0 && props.MxRecords[0].Exchange != nil {
			return *props.MxRecords[0].Exchange
		}
	}
	return ""
}

// azRID 记录 ID 解析：资源 ID → (rg, zone?, relativeName, recordType)。
// 格式 .../resourceGroups/{rg}/providers/Microsoft.Network/dnsZones/{zone}/{TYPE}/{name}
func parseRecordID(id string) (rg, zone, relative string, rtype armdns.RecordType) {
	segs := strings.Split(strings.Trim(id, "/"), "/")
	relative = segs[len(segs)-1]
	rtype = armdns.RecordType(segs[len(segs)-2])
	for i, s := range segs {
		if strings.EqualFold(s, "resourceGroups") && i+1 < len(segs) {
			rg = segs[i+1]
		}
		if strings.EqualFold(s, "dnsZones") && i+1 < len(segs) {
			zone = segs[i+1]
		}
	}
	return
}

func (p *azureProvider) ListRecords(zone string) ([]Record, error) {
	// zone 名需对应资源组：遍历订阅下 zone 找同名
	zc, err := p.zonesClient()
	if err != nil {
		return nil, azErr("构造客户端", err)
	}
	ctx, cancel := azCtx()
	defer cancel()
	zName := cleanName(zone)
	rg := ""
	pager := zc.NewListPager(nil)
	for pager.More() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, azErr("查询域名列表", err)
		}
		for _, z := range page.Value {
			if cleanName(*z.Name) == zName && z.ID != nil {
				rg, _ = parseZoneID(*z.ID)
			}
		}
	}
	if rg == "" {
		return nil, fmt.Errorf("Azure 订阅中未找到 DNS 区域 %s", zName)
	}
	var out []Record
	rp := p.recordSets.NewListByDNSZonePager(rg, zName, nil)
	for rp.More() {
		page, err := rp.NextPage(ctx)
		if err != nil {
			return nil, azErr("查询解析记录", err)
		}
		for _, rs := range page.Value {
			rtype := ""
			if rs.Type != nil {
				// "Microsoft.Network/dnsZones/A"
				parts := strings.Split(*rs.Type, "/")
				rtype = parts[len(parts)-1]
			}
			out = append(out, Record{
				ID:    *rs.ID,
				Name:  cleanName(*rs.Name),
				Type:  rtype,
				Value: azRecordValue(rtype, rs.Properties),
				TTL:   int(*rs.Properties.TTL),
			})
		}
	}
	return out, nil
}

func (p *azureProvider) CreateRecord(zone, sub, rtype, value string, ttl int) (string, error) {
	zid, err := p.azZoneResourceID(zone)
	if err != nil {
		return "", err
	}
	rg, zName := parseZoneID(zid)
	rt, err := azType(rtype)
	if err != nil {
		return "", err
	}
	rel := cleanName(sub)
	if rel == "" {
		rel = "@"
	}
	ctx, cancel := azCtx()
	defer cancel()
	res, err := p.recordSets.CreateOrUpdate(ctx, rg, zName, rel, rt,
		armdns.RecordSet{Properties: azProps(rtype, value, ttl)}, nil)
	if err != nil {
		return "", azErr("创建解析记录", err)
	}
	if res.ID != nil {
		return *res.ID, nil
	}
	return "", nil
}

func (p *azureProvider) azZoneResourceID(zone string) (string, error) {
	zc, err := p.zonesClient()
	if err != nil {
		return "", azErr("构造客户端", err)
	}
	ctx, cancel := azCtx()
	defer cancel()
	zName := cleanName(zone)
	pager := zc.NewListPager(nil)
	for pager.More() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return "", azErr("查询域名列表", err)
		}
		for _, z := range page.Value {
			if cleanName(*z.Name) == zName && z.ID != nil {
				return *z.ID, nil
			}
		}
	}
	return "", fmt.Errorf("Azure 订阅中未找到 DNS 区域 %s", zName)
}

func (p *azureProvider) UpdateRecord(zone, recordID, sub, rtype, value string, ttl int) error {
	rg, zName, rel, rt := parseRecordID(recordID)
	if rt == "" {
		return fmt.Errorf("记录 ID 无法解析")
	}
	ctx, cancel := azCtx()
	defer cancel()
	_, err := p.recordSets.CreateOrUpdate(ctx, rg, zName, rel, rt,
		armdns.RecordSet{Properties: azProps(rtype, value, ttl)}, nil)
	if err != nil {
		return azErr("更新解析记录", err)
	}
	return nil
}

func (p *azureProvider) DeleteRecord(zone, recordID string) error {
	rg, zName, rel, rt := parseRecordID(recordID)
	if rt == "" {
		return fmt.Errorf("记录 ID 无法解析")
	}
	ctx, cancel := azCtx()
	defer cancel()
	_, err := p.recordSets.Delete(ctx, rg, zName, rel, rt, nil)
	if err != nil {
		return azErr("删除解析记录", err)
	}
	return nil
}
