// pricing_test.go 官方价格同步与售价加价（售价 = 官方价 + 10 元）、
// 邀请码兑换与购买拦截的全流程测试（内存 sqlite + 本地假上游服务器）。
package paidcert

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/xinssl"
)


// newTestModule 内存 sqlite + 全部业务表 + 指向本地假上游服务器的账户配置。
func newTestModule(t *testing.T, handler http.HandlerFunc) (*Module, *gorm.DB) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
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
	if err := db.AutoMigrate(&PaidOrder{}, &PaidProductPrice{}, &InviteCode{}, &InviteRedemption{}, &core.Setting{}); err != nil {
		t.Fatal(err)
	}
	initCrypt(t.TempDir())
	raw, _ := json.Marshal(xinsslCfg{APIKey: "xssl_test_key", BaseURL: srv.URL})
	if err := core.SetSetting(db, KXinSSLCfg, encryptString(string(raw))); err != nil {
		t.Fatal(err)
	}
	return &Module{db: db}, db
}

// ginJSON 发起测试请求并解析统一响应包 {code, msg, data}。
func ginJSON(t *testing.T, r *gin.Engine, method, path string, payload any) map[string]any {
	t.Helper()
	var body io.Reader
	if payload != nil {
		raw, _ := json.Marshal(payload)
		body = bytes.NewReader(raw)
	} else {
		body = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("bad response %s: %v", w.Body.String(), err)
	}
	return out
}

func authAs(uid uint) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set("uid", uid)
		c.Set("user", "tester")
		c.Set("role", "operator")
		c.Next()
	}
}

// mustClient 按测试配置构建上游客户端（base_url 指向本地假上游服务器）。
func mustClient(t *testing.T, m *Module) *xinssl.Client {
	t.Helper()
	cl, err := m.client()
	if err != nil {
		t.Fatal(err)
	}
	return cl
}

func TestSalePriceOf(t *testing.T) {
	cases := []struct {
		official string
		want     string
	}{
		{"30", "40"}, {"30.00", "40"}, {"12.5", "22.5"}, {"0", "10"},
		{"99.99", "109.99"}, {" 28.5 ", "38.5"}, {"1e3", "1010"}, // ParseFloat 接受科学计数法
		{"", ""}, {"abc", ""}, {"-1", ""},
	}
	for _, tc := range cases {
		if got := salePriceOf(tc.official); got != tc.want {
			t.Errorf("salePriceOf(%q) = %q, want %q", tc.official, got, tc.want)
		}
	}
}

func TestTrimAmount(t *testing.T) {
	cases := map[string]float64{"40": 40, "22.5": 22.5, "109.99": 109.99, "0": 0}
	for want, f := range cases {
		if got := trimAmount(f); got != want {
			t.Errorf("trimAmount(%v) = %q, want %q", f, got, want)
		}
	}
}

func TestSyncOfficialPrices(t *testing.T) {
	m, db := newTestModule(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/open/v1/paid/products" {
			t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL)
		}
		if r.URL.Query().Get("page") == "1" {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": []any{
				map[string]any{"id": 1, "name": "DV 单域名", "brand": "Sectigo", "audit_type": "DV", "price": "30"},
				map[string]any{"id": 2, "name": "OV 企业版", "brand": "Sectigo", "audit_type": "OV", "price": "120.5"},
			}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": []any{}})
	})
	n, err := m.syncOfficialPrices(mustClient(t, m))
	if err != nil || n != 2 {
		t.Fatalf("sync: n=%d err=%v", n, err)
	}
	var row PaidProductPrice
	if err := db.Where("product_id = ?", 1).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.OfficialPrice != "30" || row.SalePrice != "40" {
		t.Fatalf("price row: %+v", row)
	}
	row = PaidProductPrice{} // 重置：避免上一次 First 回填的主键泄漏进下一次查询条件
	if err := db.Where("product_id = ?", 2).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.OfficialPrice != "120.5" || row.SalePrice != "130.5" {
		t.Fatalf("price row 2: %+v", row)
	}
	// 再次同步：幂等 upsert，不产生重复行
	if n, err := m.syncOfficialPrices(mustClient(t, m)); err != nil || n != 2 {
		t.Fatalf("re-sync: n=%d err=%v", n, err)
	}
	var count int64
	db.Model(&PaidProductPrice{}).Count(&count)
	if count != 2 {
		t.Fatalf("duplicated rows: %d", count)
	}
}

// ---- 邀请码兑换 + 购买拦截（gin 全流程）----

func TestInviteRedeemAndPurchaseGate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var uid uint = 7
	orderCalls := 0
	m, db := newTestModule(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/open/v1/paid/orders" && r.Method == "POST":
			orderCalls++
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"order_id": "PC100", "status": "pending", "amount": "30"}})
		case r.URL.Path == "/api/open/v1/paid/orders/PC100/challenge":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{
				"dns": []any{map[string]any{"host": "_acme-challenge.example.com", "value": "txt123"}},
			}})
		default:
			t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL)
		}
	})
	r := gin.New()
	r.Use(authAs(uid))
	m.Register(r)

	orderPayload := map[string]any{
		"product_id": 1, "product_name": "DV", "audit_type": "DV",
		"domains": []string{"example.com"}, "validate": "dns", "months": 12,
	}

	// 1. 未兑换邀请码：下单被拦截（4030），且不触达上游
	resp := ginJSON(t, r, "POST", "/paidcert/orders", orderPayload)
	if resp["code"] != float64(4030) {
		t.Fatalf("expected 4030 gate, got %v", resp)
	}
	if orderCalls != 0 {
		t.Fatal("blocked order reached upstream")
	}
	// 资格状态：未兑换
	resp = ginJSON(t, r, "GET", "/paidcert/invite/status", nil)
	if resp["data"].(map[string]any)["eligible"] != false {
		t.Fatalf("expected ineligible, got %v", resp)
	}

	// 2. 兑换一个有效邀请码（带连字符的展示格式输入）
	code := randomInviteCode()
	future := time.Now().Add(24 * time.Hour)
	if err := db.Create(&InviteCode{Code: code, MaxUses: 2, ExpiresAt: &future}).Error; err != nil {
		t.Fatal(err)
	}
	resp = ginJSON(t, r, "POST", "/paidcert/invite/redeem", map[string]any{"code": formatInviteCode(code)})
	if resp["code"] != float64(0) {
		t.Fatalf("redeem failed: %v", resp)
	}
	var ic InviteCode
	db.Where("code = ?", code).First(&ic)
	if ic.UsedCount != 1 {
		t.Fatalf("used_count = %d, want 1", ic.UsedCount)
	}
	resp = ginJSON(t, r, "GET", "/paidcert/invite/status", nil)
	st := resp["data"].(map[string]any)
	if st["eligible"] != true || st["code"] != code {
		t.Fatalf("status after redeem: %v", st)
	}

	// 3. 兑换后下单成功：记录售价（官方 30 → 售价 40）与邀请码
	resp = ginJSON(t, r, "POST", "/paidcert/orders", orderPayload)
	if resp["code"] != float64(0) {
		t.Fatalf("order after redeem failed: %v", resp)
	}
	order := resp["data"].(map[string]any)["order"].(map[string]any)
	if order["sale_amount"] != "40" || order["invite_code"] != code || order["amount"] != "30" {
		t.Fatalf("order sale fields: %v", order)
	}
	if orderCalls != 1 {
		t.Fatalf("order calls = %d, want 1", orderCalls)
	}

	// 4. 幂等兑换：同一用户再次兑换返回既有资格，不再消耗名额
	resp = ginJSON(t, r, "POST", "/paidcert/invite/redeem", map[string]any{"code": code})
	if resp["code"] != float64(0) || resp["data"].(map[string]any)["already"] != true {
		t.Fatalf("idempotent redeem: %v", resp)
	}
	db.Where("code = ?", code).First(&ic)
	if ic.UsedCount != 1 {
		t.Fatalf("idempotent redeem consumed quota: %d", ic.UsedCount)
	}
}

// TestInviteSingleUseAndWindow 一次性兑换码（max_uses=1）+ 7 天签发窗口：
// 兑换激活 7 天资格 → 过期失效（eligible=false + expired 标记 + 下单 4030）→
// 同码同用户不可重复兑换 → 新码恢复资格 → 跨用户受一次性限制。
func TestInviteSingleUseAndWindow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	uidA, uidB := uint(21), uint(22)
	m, db := newTestModule(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL)
	})
	rA := gin.New()
	rA.Use(authAs(uidA))
	m.Register(rA)
	rB := gin.New()
	rB.Use(authAs(uidB))
	m.Register(rB)

	orderPayload := map[string]any{
		"product_id": 1, "product_name": "DV", "audit_type": "DV",
		"domains": []string{"example.com"}, "validate": "dns", "months": 12,
	}

	// 1. 兑换一次性码 A（ValidDays=7）→ 激活约 7 天窗口
	codeA := randomInviteCode()
	if err := db.Create(&InviteCode{Code: codeA, MaxUses: 1, ValidDays: 7}).Error; err != nil {
		t.Fatal(err)
	}
	resp := ginJSON(t, rA, "POST", "/paidcert/invite/redeem", map[string]any{"code": codeA})
	if resp["code"] != float64(0) {
		t.Fatalf("redeem A failed: %v", resp)
	}
	data := resp["data"].(map[string]any)
	if data["expires_in_days"] != float64(7) {
		t.Fatalf("expires_in_days = %v, want 7", data["expires_in_days"])
	}
	var rec InviteRedemption
	if err := db.Where("user_id = ?", uidA).First(&rec).Error; err != nil {
		t.Fatal(err)
	}
	if rec.ExpiresAt == nil {
		t.Fatal("expires_at should be set for valid_days=7")
	}
	if remain := time.Until(*rec.ExpiresAt); remain < 6*24*time.Hour || remain > 7*24*time.Hour+time.Minute {
		t.Fatalf("window = %v, want ~7d", remain)
	}

	// 2. 窗口内资格有效
	resp = ginJSON(t, rA, "GET", "/paidcert/invite/status", nil)
	if resp["data"].(map[string]any)["eligible"] != true {
		t.Fatalf("expected eligible in window, got %v", resp)
	}

	// 3. 窗口过期：eligible=false + expired 标记，下单被 4030 拦截
	past := time.Now().Add(-time.Hour)
	if err := db.Model(&InviteRedemption{}).Where("id = ?", rec.ID).Update("expires_at", past).Error; err != nil {
		t.Fatal(err)
	}
	resp = ginJSON(t, rA, "GET", "/paidcert/invite/status", nil)
	st := resp["data"].(map[string]any)
	if st["eligible"] != false || st["expired"] != true {
		t.Fatalf("status after expiry: %v", st)
	}
	resp = ginJSON(t, rA, "POST", "/paidcert/orders", orderPayload)
	if resp["code"] != float64(4030) {
		t.Fatalf("expected 4030 after expiry, got %v", resp)
	}

	// 4. 同一码同一用户（即便过期后）再次兑换 → 拒绝（一码一用户一次）
	resp = ginJSON(t, rA, "POST", "/paidcert/invite/redeem", map[string]any{"code": codeA})
	if resp["code"] == float64(0) {
		t.Fatalf("same user re-redeem same code should fail: %v", resp)
	}

	// 5. 兑换新码 B → 资格恢复（新窗口）
	codeB := randomInviteCode()
	if err := db.Create(&InviteCode{Code: codeB, MaxUses: 1, ValidDays: 7}).Error; err != nil {
		t.Fatal(err)
	}
	resp = ginJSON(t, rA, "POST", "/paidcert/invite/redeem", map[string]any{"code": codeB})
	if resp["code"] != float64(0) {
		t.Fatalf("redeem B failed: %v", resp)
	}
	resp = ginJSON(t, rA, "GET", "/paidcert/invite/status", nil)
	if resp["data"].(map[string]any)["eligible"] != true {
		t.Fatalf("expected eligible after new code, got %v", resp)
	}

	// 6. 码 A 名额已被 uidA 消耗（max_uses=1）→ 其他用户兑换被拒（一次性）
	resp = ginJSON(t, rB, "POST", "/paidcert/invite/redeem", map[string]any{"code": codeA})
	if resp["code"] != float64(400) {
		t.Fatalf("second user redeem used code should 400: %v", resp)
	}
}

func TestInviteRedeemRejects(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var uid uint = 9
	m, db := newTestModule(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL)
	})
	r := gin.New()
	r.Use(authAs(uid))
	m.Register(r)

	past := time.Now().Add(-time.Hour)
	expired := &InviteCode{Code: "EXPIRED00000001", ExpiresAt: &past}
	full := &InviteCode{Code: "FULLCODE00000001", MaxUses: 1, UsedCount: 1}
	disabled := &InviteCode{Code: "DISABLED0000001", Disabled: true}
	for _, ic := range []*InviteCode{expired, full, disabled} {
		if err := db.Create(ic).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		code string
		want string
	}{
		{"WRONGCODE123456", "不存在"},
		{"EXPIRED00000001", "过期"},
		{"FULLCODE00000001", "名额"},
		{"DISABLED0000001", "禁用"},
	} {
		resp := ginJSON(t, r, "POST", "/paidcert/invite/redeem", map[string]any{"code": tc.code})
		if resp["code"] == float64(0) || !strings.Contains(fmt.Sprint(resp["msg"]), tc.want) {
			t.Fatalf("redeem %q: %v, want msg contains %q", tc.code, resp, tc.want)
		}
	}
	// 归一化：带连字符与空白、小写输入应命中同一码（"lower-case-0000-0001 " → LOWERCASE00000001）
	ok := &InviteCode{Code: "LOWERCASE00000001"}
	if err := db.Create(ok).Error; err != nil {
		t.Fatal(err)
	}
	resp := ginJSON(t, r, "POST", "/paidcert/invite/redeem", map[string]any{"code": "lower-case-0000-0001 "})
	if resp["code"] != float64(0) {
		t.Fatalf("normalized redeem failed: %v", resp)
	}
}

func TestQuoteReturnsSaleAmount(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var uid uint = 5
	m, _ := newTestModule(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/open/v1/paid/quote" {
			t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"amount": "56"}})
	})
	r := gin.New()
	r.Use(authAs(uid))
	m.Register(r)
	resp := ginJSON(t, r, "POST", "/paidcert/quote", map[string]any{"product_id": 1, "domains": []string{"example.com"}, "months": 12})
	data := resp["data"].(map[string]any)
	if data["official_amount"] != "56" || data["sale_amount"] != "66" || data["markup"] != float64(PriceMarkup) {
		t.Fatalf("quote fields: %v", data)
	}
}