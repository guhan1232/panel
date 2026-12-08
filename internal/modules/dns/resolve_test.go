package dns

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// 内存 provider：测试绝不构造真实服务商客户端。
type memoryProvider struct {
	records []Record
	zones   []Zone
	next    int
}

func (p *memoryProvider) ListZones() ([]Zone, error) { return p.zones, nil }
func (p *memoryProvider) ListRecords(string) ([]Record, error) {
	return append([]Record(nil), p.records...), nil
}
func (p *memoryProvider) CreateRecord(zone, sub, typ, value string, ttl int) (string, error) {
	p.next++
	id := fmt.Sprintf("record-%d", p.next)
	p.records = append(p.records, Record{ID: id, Name: fullName(sub, zone), Type: typ, Value: value, TTL: ttl})
	return id, nil
}
func (p *memoryProvider) UpdateRecord(zone, id, sub, typ, value string, ttl int) error {
	for i := range p.records {
		if p.records[i].ID == id {
			p.records[i] = Record{ID: id, Name: fullName(sub, zone), Type: typ, Value: value, TTL: ttl}
			return nil
		}
	}
	return fmt.Errorf("record not found: %s", id)
}
func (p *memoryProvider) DeleteRecord(_ string, id string) error {
	for i := range p.records {
		if p.records[i].ID == id {
			p.records = append(p.records[:i], p.records[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("record not found: %s", id)
}

func dnsTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&ResolveLog{}, &DnsAccount{}, &siteRef{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestRecordIdentityIsolation(t *testing.T) {
	for _, typ := range []string{"A", "AAAA", "CNAME"} {
		for _, target := range []string{"example.com", "www.example.com", "*.example.com", "*.www.example.com"} {
			t.Run(typ+"/"+target, func(t *testing.T) {
				p := &memoryProvider{zones: []Zone{{Name: "example.com"}}}
				m := New(dnsTestDB(t), "")
				for _, d := range []string{"example.com", "www.example.com", "*.example.com", "*.www.example.com"} {
					if d != target {
						_, _ = p.CreateRecord("example.com", relativeTestName(d), typ, "old", 600)
					}
				}
				unrelated := append([]Record(nil), p.records...)
				created, err := m.upsertOn(p, "memory", target, typ, "new", 600)
				if err != nil || created.Action != "create" || created.Domain != target {
					t.Fatalf("create: %+v %v", created, err)
				}
				updated, err := m.upsertOn(p, "memory", target, typ, "updated", 600)
				if err != nil || updated.Action != "update" || updated.Record != created.Record {
					t.Fatalf("update: %+v %v", updated, err)
				}
				skipped, err := m.upsertOn(p, "memory", target, typ, "updated", 600)
				if err != nil || skipped.Action != "skip" {
					t.Fatalf("skip: %+v %v", skipped, err)
				}
				items, removed := m.clearNamedRecords(p, "memory", "site", target, []string{typ})
				if len(items) != 1 || items[0].Status != "success" {
					t.Fatalf("clear: %+v", items)
				}
				// CLOUD-11：clearNamedRecords 返回删除成功记录快照（供失败补偿回滚）
				if len(removed) != 1 || removed[0].Value != "updated" {
					t.Fatalf("removed snapshot: %+v", removed)
				}
				if !reflect.DeepEqual(p.records, unrelated) {
					t.Fatalf("unrelated records changed: %+v", p.records)
				}
			})
		}
	}
}

func relativeTestName(d string) string {
	switch d {
	case "example.com":
		return ""
	case "www.example.com":
		return "www"
	case "*.example.com":
		return "*"
	default:
		return "*.www"
	}
}

func TestWildcardZoneMatching(t *testing.T) {
	p := &memoryProvider{zones: []Zone{{Name: "example.com"}, {Name: "sub.example.com"}}}
	for _, domain := range []string{"*.Sub.Example.Com.", `\052.sub.example.com`} {
		zone, sub, full, err := zoneFor(p, domain)
		if err != nil || zone != "sub.example.com" || sub != "*" || full != "*.sub.example.com" {
			t.Fatalf("zoneFor(%q) = %q %q %q %v", domain, zone, sub, full, err)
		}
	}
}

func TestWildcardCDNAndSiteRemoval(t *testing.T) {
	db := dnsTestDB(t)
	p := &memoryProvider{zones: []Zone{{Name: "example.com"}}}
	for _, sub := range []string{"", "www", "*"} {
		_, _ = p.CreateRecord("example.com", sub, "A", "192.0.2.1", 600)
	}
	unrelated := append([]Record(nil), p.records[:2]...)
	original := PROVIDERS
	PROVIDERS = []providerSpec{{ID: "memory", Supported: true, Build: func(map[string]string) (Provider, error) { return p, nil }}}
	t.Cleanup(func() { PROVIDERS = original })
	account := DnsAccount{Provider: "memory"}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"cdn.example.net", "updated.example.net"} {
		items := CnameForSiteSync(db, account.ID, "site", []CnamePair{{Domain: "*.EXAMPLE.com.", Cname: value}})
		if len(items) == 0 {
			t.Fatal("missing CDN results")
		}
		for _, item := range items {
			if item.Domain != "*.example.com" || item.Status != "success" {
				t.Fatalf("CDN: %+v", items)
			}
		}
		if !reflect.DeepEqual(p.records[:2], unrelated) {
			t.Fatal("CDN changed unrelated records")
		}
		if len(p.records) != 3 || p.records[2].Name != "*.example.com" || p.records[2].Type != "CNAME" || p.records[2].Value != value {
			t.Fatalf("CDN records: %+v", p.records)
		}
	}
	items := RemoveForSite(db, account.ID, "site", []string{"*.example.com"})
	if len(items) != 1 || items[0].Status != "success" || !reflect.DeepEqual(p.records, unrelated) {
		t.Fatalf("remove: %+v records: %+v", items, p.records)
	}
}
// CLOUD-12：清理归属判定——解析日志有本站写入痕迹的记录删除；
// 无痕迹（手工同名）跳过不删（status=skipped）；共享域名跳过。
func TestRemoveForSiteOwnership(t *testing.T) {
	db := dnsTestDB(t)
	p := &memoryProvider{zones: []Zone{{Name: "example.com"}}}
	original := PROVIDERS
	PROVIDERS = []providerSpec{{ID: "memory", Supported: true, Build: func(map[string]string) (Provider, error) { return p, nil }}}
	t.Cleanup(func() { PROVIDERS = original })
	account := DnsAccount{Provider: "memory"}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	// 本站接入写入：产生解析日志痕迹（CnameForSiteSync 的 create success 日志）
	if items := CnameForSiteSync(db, account.ID, "mysite", []CnamePair{{Domain: "app.example.com", Cname: "cdn.example.net"}}); len(items) == 0 || items[0].Status != "success" {
		t.Fatalf("setup CNAME: %+v", items)
	}
	// 手工同名记录：无任何日志痕迹
	if _, err := p.CreateRecord("example.com", "manual", "A", "203.0.113.9", 600); err != nil {
		t.Fatal(err)
	}
	// 共享域名：另一现存站点也绑定
	if err := db.Create(&siteRef{Name: "other", Domains: "shared.example.com"}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateRecord("example.com", "shared", "A", "192.0.2.7", 600); err != nil {
		t.Fatal(err)
	}
	items := RemoveForSite(db, account.ID, "mysite", []string{"app.example.com", "manual.example.com", "shared.example.com"})
	byDomain := map[string]ResolveItem{}
	for _, item := range items {
		byDomain[item.Domain] = item
	}
	// 本站接入记录：删除成功
	if it := byDomain["app.example.com"]; it.Status != "success" {
		t.Fatalf("本站接入记录应删除: %+v", it)
	}
	// 手工同名记录：跳过保留
	if it := byDomain["manual.example.com"]; it.Status != "skipped" {
		t.Fatalf("手工记录应跳过: %+v", it)
	}
	// 共享域名：跳过
	if it := byDomain["shared.example.com"]; it.Status != "skipped" {
		t.Fatalf("共享域名应跳过: %+v", it)
	}
	// 记录实际状态：本站记录已删、手工与共享保留（CLOUD-12 不误删）
	manualAlive, sharedAlive := false, false
	for _, rec := range p.records {
		if rec.Name == "manual.example.com" {
			manualAlive = true
		}
		if rec.Name == "shared.example.com" {
			sharedAlive = true
		}
	}
	if !manualAlive || !sharedAlive {
		t.Fatalf("手工/共享记录应保留不删: %+v", p.records)
	}
}
