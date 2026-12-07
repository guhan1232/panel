package setting

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/config"
	"cnb.cool/hanyuxin/panel/internal/modules/cert"
	"cnb.cool/hanyuxin/panel/internal/selfcert"
)

// panelManagedFixture 用内置 FRP 经典 ECDSA CA 纯 Go 签测试证书（不依赖系统 openssl），
// 按 ACME 托管证书目录结构落盘并带 panel_tls 标记。
func panelManagedFixture(t *testing.T, dir, name string) {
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
	meta := map[string]any{
		"domains": []string{"test.example.com"}, "source": "acme", "ca": "letsencrypt",
		"challenge": "http01", "panel_tls": true, "issued_at": time.Now(),
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(certDir, "meta.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// tlsStatus 上报公共 CA 托管证书自动续期状态（acme_managed）与 IP 证书支持（supported=true）。
func TestTLSStatusAcmeManaged(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	panelManagedFixture(t, dir, "203.0.113.10")
	m := &Module{cfg: &config.Config{DataDir: dir}, cert: cert.New(nil, dir)}
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	m.tlsStatus(ctx)
	body := rec.Body.String()
	if !strings.Contains(body, `"acme_managed"`) {
		t.Fatalf("tlsStatus 未上报 acme_managed：%s", body)
	}
	if !strings.Contains(body, `"auto_renew":true`) {
		t.Fatalf("acme_managed 应标记自动续期：%s", body)
	}
	if !strings.Contains(body, `"supported":true`) {
		t.Fatalf("tlsStatus 应上报 IP 证书支持：%s", body)
	}
}

// 无面板托管证书时不上报 acme_managed（builtin / 自定义 CA 场景）。
func TestTLSStatusNoAcmeManaged(t *testing.T) {
	gin.SetMode(gin.TestMode)
	m := &Module{cfg: &config.Config{DataDir: t.TempDir()}}
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	m.tlsStatus(ctx)
	if strings.Contains(rec.Body.String(), "acme_managed") {
		t.Fatalf("无面板托管证书时不应上报 acme_managed：%s", rec.Body.String())
	}
}

// tlsApply acme 模式：未填域名/IP 直接 400，不进入 ACME 签发路径。
func TestTLSApplyAcmeEmptyDomain(t *testing.T) {
	gin.SetMode(gin.TestMode)
	m := &Module{cfg: &config.Config{DataDir: t.TempDir()}}
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest("POST", "/api/setting/tls/apply", strings.NewReader(`{"mode":"acme","acme_domain":" "}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	m.tlsApply(ctx)
	if !strings.Contains(rec.Body.String(), "请填写要签发的域名或 IP") {
		t.Fatalf("空 acme_domain 应报错提示域名或 IP：%s", rec.Body.String())
	}
}

// LE 注册邮箱默认值：IP 场景用保留域占位（IP 无域名可挂）；域名场景 admin@域名；显式邮箱透传。
func TestAcmeEmailDefault(t *testing.T) {
	if got := acmeEmailDefault("203.0.113.10", ""); got != "admin@panel.local" {
		t.Fatalf("IP 空邮箱默认=%s，期望 admin@panel.local", got)
	}
	if got := acmeEmailDefault("panel.example.com", ""); got != "admin@panel.example.com" {
		t.Fatalf("域名空邮箱默认=%s，期望 admin@panel.example.com", got)
	}
	if got := acmeEmailDefault("203.0.113.10", "me@example.com"); got != "me@example.com" {
		t.Fatalf("显式邮箱被覆盖=%s", got)
	}
}

// SyncPanelCert 续期回写：把新证书/私钥写到面板证书路径（首次签发走 writePanelCertAndRestart，
// 续期仅落盘，TLS 握手按 mtime 动态加载免重启生效）。
func TestSyncPanelCert(t *testing.T) {
	dir := t.TempDir()
	m := &Module{cfg: &config.Config{DataDir: dir}}
	m.SyncPanelCert([]byte("cert-pem"), []byte("key-pem"))
	data, err := os.ReadFile(filepath.Join(dir, "certs", "panel", "panel.crt"))
	if err != nil || string(data) != "cert-pem" {
		t.Fatalf("panel.crt 回写失败: %v %q", err, data)
	}
	kdata, err := os.ReadFile(filepath.Join(dir, "certs", "panel", "panel.key"))
	if err != nil || string(kdata) != "key-pem" {
		t.Fatalf("panel.key 回写失败: %v %q", err, kdata)
	}
}