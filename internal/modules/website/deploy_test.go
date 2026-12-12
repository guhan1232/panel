package website

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 测试证书：SAN = [example.com, *.hanyuxin.cn, 1.2.3.4]（一张证书覆盖精确/泛域名/IP 匹配场景）
func genTestCertPEM(t *testing.T, sans []string) ([]byte, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: sans[0]},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, s := range sans {
		if ip := net.ParseIP(s); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, s)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
}

// applyCertFixture 站点 domains 参数化（newSiteFixture 固定 old.example 不满足匹配矩阵）
func newApplyCertFixture(t *testing.T, domains string) *siteFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "sites.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	m := New(db, dir)
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	s := Site{Name: "mc-site", Type: "static", Root: "/www/wwwroot/mc-site", Domains: domains, Enabled: true, AccessMode: "none"}
	if err := db.Create(&s).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&s, s.ID).Error; err != nil {
		t.Fatal(err)
	}
	f := &siteFixture{m: m, old: s, active: filepath.Join(dir, "clupanel_"+s.Name+".conf")}
	f.inactive = f.active + ".off"
	if err := os.WriteFile(f.active, []byte(genConf(&s)), 0o600); err != nil {
		t.Fatal(err)
	}
	f.running = genConf(&s)
	if err := os.WriteFile(filepath.Join(dir, logFormatFile), []byte(logFormatContent), 0o644); err != nil {
		t.Fatal(err)
	}
	m.runtime = &siteRuntime{dir: dir, run: f.run, write: atomicConfigWrite, running: func() (bool, bool) { return true, true }}
	f.router = gin.New()
	f.router.POST("/sites/apply-cert", m.applyCert)
	return f
}

// putCert 写入 certs-managed/<domain>/fullchain.pem + privkey.pem（真实部署路径）
func putCert(t *testing.T, f *siteFixture, domain string, certPEM, keyPEM []byte) {
	t.Helper()
	certDir := filepath.Join(f.m.dataDir, "certs-managed", domain)
	if err := os.MkdirAll(certDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(certDir, "fullchain.pem"), certPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(certDir, "privkey.pem"), keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
}

func postApplyCert(f *siteFixture, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/sites/apply-cert", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	return w
}

type applyCertResp struct {
	Code int    `json:"code"` // core 契约：HTTP 恒 200，业务码在 body.code（0=成功）
	Msg  string `json:"msg"`
	Data struct {
		Site string `json:"site"`
	} `json:"data"`
}

// 按域名匹配命中：SAN 精确相等 / 泛域名单层覆盖 / IP 相等均部署成功；
// 不匹配（异域/多级子域/裸域/站点泛域名）显式拒绝，杜绝浏览器告警的假 HTTPS。
func TestApplyCertDomainMatching(t *testing.T) {
	certPEM, keyPEM := genTestCertPEM(t, []string{"example.com", "*.hanyuxin.cn", "1.2.3.4"})

	cases := []struct {
		name    string
		domains string
		want    int // 期望 body.code（0=成功）
		msgPart string
	}{
		{name: "精确相等", domains: "example.com", want: 0},
		{name: "多域名任一命中", domains: "old.cn minecraft.hanyuxin.cn", want: 0},
		{name: "泛域名单层覆盖", domains: "www.hanyuxin.cn", want: 0},
		{name: "IP SAN 相等", domains: "1.2.3.4", want: 0},
		{name: "异域拒绝", domains: "other.com", want: 400, msgPart: "不覆盖"},
		{name: "多级子域拒绝", domains: "a.b.hanyuxin.cn", want: 400, msgPart: "不覆盖"},
		{name: "裸域不被泛域名覆盖", domains: "hanyuxin.cn", want: 400, msgPart: "不覆盖"},
		{name: "站点泛域名不相等拒绝", domains: "*.example.cn", want: 400, msgPart: "不覆盖"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newApplyCertFixture(t, tc.domains)
			putCert(t, f, "example.com", certPEM, keyPEM)
			w := postApplyCert(f, fmt.Sprintf(`{"site_id":%d,"cert_domain":"example.com"}`, f.old.ID))
			if w.Code != http.StatusOK || !json.Valid(w.Body.Bytes()) {
				t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
			}
			var resp applyCertResp
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatal(err)
			}
			if resp.Code != tc.want {
				t.Fatalf("body.code %d, want %d: %s", resp.Code, tc.want, w.Body.String())
			}
			if resp.Code == 0 {
				if resp.Data.Site != "mc-site" {
					t.Fatalf("响应 site=%q, want mc-site", resp.Data.Site)
				}
				// reload 已执行，active conf 含证书路径
				if !strings.Contains(f.running, "ssl_certificate") {
					t.Fatalf("conf 未写入 ssl_certificate: %s", f.running)
				}
				// DB 已提交
				var s Site
				if err := f.m.db.First(&s, f.old.ID).Error; err != nil || s.SSLCert == "" {
					t.Fatalf("DB ssl_cert 未更新: %v %q", err, s.SSLCert)
				}
			} else if !strings.Contains(resp.Msg, tc.msgPart) {
				t.Fatalf("错误信息应含 %q: %q", tc.msgPart, resp.Msg)
			}
		})
	}
}

func TestApplyCertGuardsAndForceHTTPS(t *testing.T) {
	certPEM, keyPEM := genTestCertPEM(t, []string{"example.com", "*.hanyuxin.cn"})

	t.Run("证书不存在 404", func(t *testing.T) {
		f := newApplyCertFixture(t, "example.com")
		w := postApplyCert(f, fmt.Sprintf(`{"site_id":%d,"cert_domain":"ghost.example.com"}`, f.old.ID))
		var resp applyCertResp
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Code != 404 {
			t.Fatalf("body.code %d, want 404: %s", resp.Code, w.Body.String())
		}
	})

	t.Run("缺参 400", func(t *testing.T) {
		f := newApplyCertFixture(t, "example.com")
		var resp applyCertResp
		if w := postApplyCert(f, `{"cert_domain":"example.com"}`); json.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.Code != 400 {
			t.Fatalf("缺 site_id: %s", w.Body.String())
		}
		if w := postApplyCert(f, fmt.Sprintf(`{"site_id":%d}`, f.old.ID)); json.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.Code != 400 {
			t.Fatalf("缺 cert_domain: %s", w.Body.String())
		}
	})

	t.Run("force_https=true 生成强制跳转块", func(t *testing.T) {
		f := newApplyCertFixture(t, "example.com")
		putCert(t, f, "example.com", certPEM, keyPEM)
		w := postApplyCert(f, fmt.Sprintf(`{"site_id":%d,"cert_domain":"example.com","force_https":true}`, f.old.ID))
		var resp applyCertResp
		if json.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.Code != 0 {
			t.Fatalf("body.code %d: %s", resp.Code, w.Body.String())
		}
		if !strings.Contains(f.running, "return 301 https://") {
			t.Fatalf("conf 缺强制跳转块: %s", f.running)
		}
		var s Site
		if err := f.m.db.First(&s, f.old.ID).Error; err != nil || !s.ForceHTTPS {
			t.Fatalf("DB force_https 未更新: %v", s.ForceHTTPS)
		}
	})

	t.Run("force_https 未传保持站点现值", func(t *testing.T) {
		f := newApplyCertFixture(t, "example.com")
		putCert(t, f, "example.com", certPEM, keyPEM)
		// 预置站点现值 ForceHTTPS=true（字段赋值 + Save，绕开列名映射差异）
		var s Site
		if err := f.m.db.First(&s, f.old.ID).Error; err != nil {
			t.Fatal(err)
		}
		s.ForceHTTPS = true
		if err := f.m.db.Save(&s).Error; err != nil {
			t.Fatal(err)
		}
		if w := postApplyCert(f, fmt.Sprintf(`{"site_id":%d,"cert_domain":"example.com"}`, f.old.ID)); w.Code != http.StatusOK {
			t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
		}
		var got Site
		if err := f.m.db.First(&got, f.old.ID).Error; err != nil || !got.ForceHTTPS {
			t.Fatalf("未传 force_https 时现值被改: %v", got.ForceHTTPS)
		}
	})
}