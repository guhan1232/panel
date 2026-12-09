package cert

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/config"
	dnsm "cnb.cool/hanyuxin/panel/internal/modules/dns"
)

// 引用制 DNS-01（SSL 证书页手动签发）：issue 接口支持 dns_account_id 直接引用
// 「域名解析」模块账户凭据——与建站 issue-account 同链路（dnsCfgFromAccount），
// meta 记录 DnsAccountID，账户轮换密钥后自动续期仍运行时取当前凭据，无需在
// 证书侧重新配置。凭据经 AES-GCM 解密后仅注入签发过程，不落盘不回传。
func TestDNSCfgFromDnsAccount(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	dm := dnsm.New(db, t.TempDir())
	if err := dm.Start(); err != nil {
		t.Fatal(err)
	}
	// 空 Secret → 落临时目录 .dns.key，走真实加密链路
	dm.InitCrypt(&config.Config{DataDir: t.TempDir()})
	r := gin.New()
	dm.Register(r)
	// 华为云账户不带 region：应与解析模块一致缺省补 cn-north-4（lego 必填）
	body := `{"name":"hw","provider":"huaweicloud","fields":{"access_key":"AK","secret_key":"SK"}}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/dns/accounts", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("创建 DNS 账户失败: %d %s", w.Code, w.Body.String())
	}
	var resp struct {
		Code int `json:"code"`
		Data struct {
			ID uint `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Data.ID == 0 {
		t.Fatalf("账户创建未返回 ID: %s", w.Body.String())
	}

	m := New(db, t.TempDir())
	cfg, err := m.dnsCfgFromAccount(resp.Data.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider != "huaweicloud" {
		t.Fatalf("Provider = %s, want huaweicloud", cfg.Provider)
	}
	if cfg.AccountID != resp.Data.ID {
		t.Fatalf("AccountID = %d, want %d（引用制续期依赖该回填）", cfg.AccountID, resp.Data.ID)
	}
	if cfg.Fields["access_key"] != "AK" || cfg.Fields["secret_key"] != "SK" {
		t.Fatalf("凭据解密映射不符: %v", cfg.Fields)
	}
	if cfg.Fields["region"] != "cn-north-4" {
		t.Fatalf("region 缺省应补 cn-north-4, got %q", cfg.Fields["region"])
	}

	// 不存在的账户：显式报错而非静默退化
	if _, err := m.dnsCfgFromAccount(99999); err == nil {
		t.Fatal("不存在的 DNS 账户应报错")
	} else if !strings.Contains(err.Error(), "读取 DNS 账户失败") {
		t.Fatalf("错误信息应指明账户读取失败, got: %v", err)
	}
}