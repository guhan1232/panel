package cert

import (
	"strings"
	"testing"
)

// DNS-01 凭据不可用拦截：CLOUD-08 引用制 DNS-01 证书续期时账户凭据读取失败且无
// 签发时快照，renewDnsCfg 返回 nil——此前不拦截会退化走 HTTP-01：泛域名 HTTP-01
// 必败，且 nginx 80 让位白折腾。issueDomains 入口必须显式拒绝而非静默退化。
func TestIssueDomainsRejectsDNS01WithoutCredentials(t *testing.T) {
	m := New(nil, t.TempDir())
	// 泛域名 + dns01 挑战 + 凭据缺失：必须报错，且错误信息指向 DNS 凭据问题
	_, err := m.issueDomains("letsencrypt", []string{"*.missing.example.com"},
		"a@b.example.com", false, nil, "", "", "dns01", false)
	if err == nil {
		t.Fatal("dns01 挑战但凭据缺失应显式报错，不应退化 HTTP-01")
	}
	if !strings.Contains(err.Error(), "DNS-01") {
		t.Fatalf("错误信息应指明 DNS-01 凭据问题，got: %v", err)
	}
	// 普通 http01 签发（dns=nil）不受拦截影响：错误不应来自凭据拦截
	//（http01 会走到 nginx 让位/账户注册段才失败，此处仅验证拦截条件不含 http01）
	_, err2 := m.issueDomains("letsencrypt", []string{"defang.invalid"},
		"a@b.example.com", false, nil, "", "", "http01", false)
	if err2 != nil && strings.Contains(err2.Error(), "DNS-01") {
		t.Fatalf("http01 路径不应触发 DNS-01 凭据拦截，got: %v", err2)
	}
}