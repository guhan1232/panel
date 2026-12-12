package setting

import (
	"bytes"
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

// tlsApply upload 模式：证书或私钥缺一即 400。
func TestTLSApplyUploadMissing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	m := &Module{cfg: &config.Config{DataDir: t.TempDir()}}
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest("POST", "/api/setting/tls/apply", strings.NewReader(`{"mode":"upload","cert_pem":"-----BEGIN CERTIFICATE-----","key_pem":""}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	m.tlsApply(ctx)
	if !strings.Contains(rec.Body.String(), "请同时提供证书（PEM）与私钥（PEM）") {
		t.Fatalf("缺私钥应报错提示同时提供：%s", rec.Body.String())
	}
}

// tlsApply upload 模式：证书与私钥失配（无法 X509KeyPair）直接 400，不落盘不重启。
func TestTLSApplyUploadMismatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	caPEM, caKeyPEM, err := selfcert.BuiltinCA(selfcert.BuiltinFRPCA)
	if err != nil {
		t.Fatal(err)
	}
	certA, _, err := selfcert.IssueFromCA(caPEM, caKeyPEM, nil, []string{"a.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	_, keyB, err := selfcert.IssueFromCA(caPEM, caKeyPEM, nil, []string{"b.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]string{"mode": "upload", "cert_pem": string(certA), "key_pem": string(keyB)})
	m := &Module{cfg: &config.Config{DataDir: dir}, restartHook: func() { t.Fatal("失配证书不应触发重启") }}
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest("POST", "/api/setting/tls/apply", bytes.NewReader(payload))
	ctx.Request.Header.Set("Content-Type", "application/json")
	m.tlsApply(ctx)
	if !strings.Contains(rec.Body.String(), "配对校验失败") {
		t.Fatalf("失配对应报配对校验失败：%s", rec.Body.String())
	}
	// 不落盘：panel.crt 不存在
	if _, err := os.Stat(filepath.Join(dir, "certs", "panel", "panel.crt")); !os.IsNotExist(err) {
		t.Fatalf("失配对不得落盘 panel.crt")
	}
}

// tlsApply upload 模式：有效证书对通过校验，落盘 panel/panel.crt、写 config 启用 HTTPS、
// 记录来源 tls_panel_mode=upload；重启动作走注入的 no-op hook（测试进程不被 exec 替换）。
func TestTLSApplyUploadOK(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	caPEM, caKeyPEM, err := selfcert.BuiltinCA(selfcert.BuiltinFRPCA)
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := selfcert.IssueFromCA(caPEM, caKeyPEM, nil, []string{"panel.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]string{"mode": "upload", "cert_pem": string(certPEM), "key_pem": string(keyPEM)})
	restarted := make(chan struct{})
	m := &Module{cfg: &config.Config{DataDir: dir, Path: filepath.Join(dir, "config.yaml")}, restartHook: func() { close(restarted) }}
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest("POST", "/api/setting/tls/apply", bytes.NewReader(payload))
	ctx.Request.Header.Set("Content-Type", "application/json")
	m.tlsApply(ctx)
	if !strings.Contains(rec.Body.String(), `"restarting":true`) {
		t.Fatalf("有效对应返回 restarting:true：%s", rec.Body.String())
	}
	// 落盘成对且内容匹配
	if data, err := os.ReadFile(filepath.Join(dir, "certs", "panel", "panel.crt")); err != nil || !bytes.Equal(data, certPEM) {
		t.Fatalf("panel.crt 未正确落盘：%v", err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "certs", "panel", "panel.key")); err != nil || !bytes.Equal(data, keyPEM) {
		t.Fatalf("panel.key 未正确落盘：%v", err)
	}
	// config 已切 HTTPS 且指向落盘路径
	if !m.cfg.Server.TLS.Enabled || m.cfg.Server.TLS.Cert != filepath.Join(dir, "certs", "panel", "panel.crt") {
		t.Fatalf("config 未更新 TLS 路径：%+v", m.cfg.Server.TLS)
	}
	// 重启 hook 被异步触发
	select {
	case <-restarted:
	case <-time.After(2 * time.Second):
		t.Fatal("restartHook 未被触发")
	}
}

// LE 注册邮箱默认值：IP 场景返回空串（ACME 注册不带 contact——.local 等保留域占位
// 被 LE invalidContact 拒绝）；域名场景 admin@域名；显式邮箱透传。
func TestAcmeEmailDefault(t *testing.T) {
	if got := AcmeEmailDefault("203.0.113.10", ""); got != "" {
		t.Fatalf("IP 空邮箱默认=%q，期望空串（ACME 注册不带 contact）", got)
	}
	if got := AcmeEmailDefault("panel.example.com", ""); got != "admin@panel.example.com" {
		t.Fatalf("域名空邮箱默认=%s，期望 admin@panel.example.com", got)
	}
	if got := AcmeEmailDefault("203.0.113.10", "me@example.com"); got != "me@example.com" {
		t.Fatalf("显式邮箱被覆盖=%s", got)
	}
}

// SyncPanelCert 续期回写：优先写 config 当前生效的证书路径（首启兜底 Ensure 路径 / 设置页
// 签发路径均可被续期覆盖），config 未配置时回退默认 panel/panel.crt。TLS 握手按 mtime
// 动态加载，免重启生效。SEC-10：回写走成对发布（配对校验），fixture 用真实签发证书对。
func TestSyncPanelCert(t *testing.T) {
	dir := t.TempDir()
	caPEM, caKeyPEM, err := selfcert.BuiltinCA(selfcert.BuiltinFRPCA)
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := selfcert.IssueFromCA(caPEM, caKeyPEM, nil, []string{"renew.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	// 回退默认路径（config 未配置 cert/key）
	m := &Module{cfg: &config.Config{DataDir: dir}}
	m.SyncPanelCert(certPEM, keyPEM)
	data, err := os.ReadFile(filepath.Join(dir, "certs", "panel", "panel.crt"))
	if err != nil || !bytes.Equal(data, certPEM) {
		t.Fatalf("panel.crt 默认路径回写失败: %v %q", err, data)
	}
	kdata, err := os.ReadFile(filepath.Join(dir, "certs", "panel", "panel.key"))
	if err != nil || !bytes.Equal(kdata, keyPEM) {
		t.Fatalf("panel.key 默认路径回写失败: %v %q", err, kdata)
	}

	// config 当前生效路径（如首启兜底 Ensure 的 data/certs/panel.crt）优先
	certPath := filepath.Join(dir, "certs", "panel.crt")
	keyPath := filepath.Join(dir, "certs", "panel.key")
	m2 := &Module{cfg: &config.Config{DataDir: dir,
		Server: config.ServerConfig{TLS: config.TLSConfig{Cert: certPath, Key: keyPath}}}}
	m2.SyncPanelCert(certPEM, keyPEM)
	if data, err := os.ReadFile(certPath); err != nil || !bytes.Equal(data, certPEM) {
		t.Fatalf("config 生效路径回写失败: %v %q", err, data)
	}
	if data, err := os.ReadFile(keyPath); err != nil || !bytes.Equal(data, keyPEM) {
		t.Fatalf("config 生效路径回写失败: %v %q", err, data)
	}
}