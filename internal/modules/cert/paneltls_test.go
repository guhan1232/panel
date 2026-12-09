package cert

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cnb.cool/hanyuxin/panel/internal/selfcert"
)

// panelCertFixture 用内置 FRP 经典 ECDSA CA 纯 Go 签一对测试证书并按托管证书目录结构落盘。
// 不用面板 ML-DSA 链（签发需系统 OpenSSL 3.5+，CI 镜像版本不定）。
func panelCertFixture(t *testing.T, dir, name string, panelTLS bool) {
	t.Helper()
	caPEM, caKeyPEM, err := selfcert.BuiltinCA(selfcert.BuiltinFRPCA)
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := selfcert.IssueFromCA(caPEM, caKeyPEM, nil, []string{"test.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	certDir := filepath.Join(dir, "certs-managed", name)
	if err := os.MkdirAll(certDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(certDir, "fullchain.pem"), certPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(certDir, "privkey.pem"), keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	meta := certMeta{
		Domains: []string{"test.example.com"}, Source: "acme", CA: "letsencrypt",
		Challenge: "http01", PanelTLS: panelTLS, IssuedAt: time.Now(),
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(certDir, "meta.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// 面板 HTTPS 托管证书识别：仅 panel_tls 标记的证书算面板证书（IP/域名证书自动续期
// 状态展示与续期回写的依据）。
func TestPanelManagedCert(t *testing.T) {
	dir := t.TempDir()
	panelCertFixture(t, dir, "203.0.113.10", true)
	panelCertFixture(t, dir, "panel.example.com", false)
	m := New(nil, dir)
	pc := m.PanelManagedCert()
	if pc == nil {
		t.Fatal("未识别出 panel_tls 标记的面板托管证书")
	}
	if pc.Domain != "203.0.113.10" {
		t.Fatalf("面板托管证书主域=%s，期望 203.0.113.10", pc.Domain)
	}
}

func TestPanelManagedCertNone(t *testing.T) {
	dir := t.TempDir()
	panelCertFixture(t, dir, "panel.example.com", false)
	if pc := New(nil, dir).PanelManagedCert(); pc != nil {
		t.Fatalf("无 panel_tls 标记时不应返回面板证书，got %s", pc.Domain)
	}
}

// 续期回写 hook 注入与调用（issueDomains 签发成功且 meta.PanelTLS 时触发）。
func TestSetPanelCertHook(t *testing.T) {
	m := New(nil, t.TempDir())
	if m.panelHook != nil {
		t.Fatal("默认不应有 hook")
	}
	called := 0
	m.SetPanelCertHook(func(certPEM, keyPEM []byte) { called++ })
	m.panelHook(nil, nil)
	if called != 1 {
		t.Fatalf("hook 调用次数=%d，期望 1", called)
	}
}

// N13：续期阈值随有效期缩放——短期证书（IP 证书 ≈6 天）按 2/3 有效期，普通证书固定 30 天。
func TestRenewThresholdShortLived(t *testing.T) {
	now := time.Now()
	short := Info{NotBefore: now.Add(-2 * 24 * time.Hour), NotAfter: now.Add(4 * 24 * time.Hour)} // 有效期 6 天
	if got := renewThresholdDays(short); got != 4 {
		t.Fatalf("短期证书续期阈值=%d，期望 4", got)
	}
	normal := Info{NotBefore: now.Add(-60 * 24 * time.Hour), NotAfter: now.Add(30 * 24 * time.Hour)} // 有效期 90 天
	if got := renewThresholdDays(normal); got != 30 {
		t.Fatalf("普通证书续期阈值=%d，期望 30", got)
	}
}
// 续期判定边界：剩余天数**等于**阈值必须触发。此前严格 < 有边界盲区——IP 证书
// 阈值 4、DaysLeft 整数截断，剩 4 天整不满足 <4 整窗口空转，拖到剩 3 天才续。
func TestNeedsRenewBoundary(t *testing.T) {
	now := time.Now()
	ip := Info{NotBefore: now.Add(-2 * 24 * time.Hour), NotAfter: now.Add(4 * 24 * time.Hour), DaysLeft: 4} // 6 天证书阈值 4
	if !needsRenew(ip) {
		t.Fatal("IP 证书剩余 4 天（=阈值）应触发续期")
	}
	if !needsRenew(Info{DaysLeft: 3}) {
		t.Fatal("剩余 3 天（<阈值）应触发续期")
	}
	if needsRenew(Info{NotBefore: now.Add(-2 * 24 * time.Hour), NotAfter: now.Add(4 * 24 * time.Hour), DaysLeft: 5}) {
		t.Fatal("IP 证书剩余 5 天（>阈值）不应触发续期")
	}
	if !needsRenew(Info{DaysLeft: 30}) {
		t.Fatal("普通证书剩余 30 天（=阈值）应触发续期")
	}
	if needsRenew(Info{DaysLeft: 31}) {
		t.Fatal("普通证书剩余 31 天（>阈值）不应触发续期")
	}
	if needsRenew(Info{DaysLeft: -31}) {
		t.Fatal("过期超 30 天不应触发续期")
	}
}
// ipCertFixture 签一对 IP SAN（非 DNS SAN）证书并按托管证书目录结构落盘——IP 证书
// 的 SAN 在 x509.IPAddresses（DNSNames 为空），与 panelCertFixture 的 DNS SAN 互补。
func ipCertFixture(t *testing.T, dir, name string, panelTLS bool) {
	t.Helper()
	caPEM, caKeyPEM, err := selfcert.BuiltinCA(selfcert.BuiltinFRPCA)
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := selfcert.IssueFromCA(caPEM, caKeyPEM, []net.IP{net.ParseIP(name).To4()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	certDir := filepath.Join(dir, "certs-managed", name)
	if err := os.MkdirAll(certDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(certDir, "fullchain.pem"), certPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(certDir, "privkey.pem"), keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	meta := certMeta{
		Domains: []string{name}, Source: "acme", CA: "letsencrypt",
		Challenge: "http01", PanelTLS: panelTLS, IssuedAt: time.Now(),
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(certDir, "meta.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// IP 证书 SAN 解析：scan 的 Domains 必须含 IP 字符串。此前只取 leaf.DNSNames 致 IP
// 托管证书 Domains 空——CLOUD-18 惰性迁移条件 len(Domains)>0 永不成立、绑定补不上，
// 面板 HTTPS 续期回写被误跳过，panel.crt 停留旧证书到期失效（2026-12-09 现场实测）。
func TestScanIPCertDomains(t *testing.T) {
	dir := t.TempDir()
	ipCertFixture(t, dir, "203.0.113.10", true)
	m := New(nil, dir)
	infos, _ := m.scan()
	if len(infos) != 1 {
		t.Fatalf("扫描证书数=%d，期望 1", len(infos))
	}
	if len(infos[0].Domains) != 1 || infos[0].Domains[0] != "203.0.113.10" {
		t.Fatalf("IP 证书 Domains=%v，期望 [203.0.113.10]", infos[0].Domains)
	}
	pc := m.PanelManagedCert()
	if pc == nil {
		t.Fatal("panel_tls 标记的 IP 托管证书未被识别")
	}
	if len(pc.Domains) == 0 {
		t.Fatal("IP 托管证书 Domains 不应为空（CLOUD-18 惰性迁移依赖 Domains[0] 补绑定）")
	}
}