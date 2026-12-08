package notify

import (

	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	sqlite "github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1) // :memory: 每个连接独立，必须单连接
	if err := db.AutoMigrate(&core.Setting{}); err != nil {
		t.Fatal(err)
	}
	return db
}

// SEC-12：只读配置不得下发 Webhook URL 原文（Telegram token / push key 属于凭据）。
func TestGetConfigMasksWebhookURL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	const secretURL = "https://api.telegram.org/bot123456:SECRET-TOKEN/sendMessage"
	if err := SaveWebhook(db, WebhookConfig{Enabled: true, Type: "telegram", URL: secretURL, ChatID: "42"}); err != nil {
		t.Fatal(err)
	}
	m := New(db)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/notify/config", nil)
	m.getConfig(c)
	var resp struct {
		Code int `json:"code"`
		Data struct {
			Webhook WebhookConfig `json:"webhook"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Data.Webhook.URL != maskPlaceholder {
		t.Fatalf("webhook.url 应为掩码占位，实际: %q", resp.Data.Webhook.URL)
	}
	if strings.Contains(w.Body.String(), "SECRET-TOKEN") {
		t.Fatal("只读配置响应泄露了完整 token")
	}
	if resp.Data.Webhook.ChatID != "42" {
		t.Fatal("非秘密字段 ChatID 应原样返回")
	}
}

// SEC-12：回传掩码占位保存时保留原 URL，不把 "******" 写库；重新输入则覆盖。
func TestSaveWebhookKeepsSecretOnMask(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	const secretURL = "https://sctapi.tencentqq.com/send/SECRETKEY"
	if err := SaveWebhook(db, WebhookConfig{Enabled: true, Type: "serverchan", URL: secretURL}); err != nil {
		t.Fatal(err)
	}
	m := New(db)
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/notify/webhook", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		m.saveWebhook(c)
		return w
	}
	// 前端未修改 URL，仅改 ChatID 回传掩码占位 → 保留已存凭据
	if w := post(`{"enabled":true,"type":"serverchan","url":"******","chat_id":"x"}`); w.Code != 200 {
		t.Fatalf("保存失败: %d %s", w.Code, w.Body.String())
	}
	got := GetWebhook(db)
	if got.URL != secretURL {
		t.Fatalf("掩码占位保存应保留原 URL，实际: %q", got.URL)
	}
	if got.ChatID != "x" {
		t.Fatal("非秘密字段应正常更新")
	}
	// 显式新值覆盖
	if w := post(`{"enabled":true,"type":"serverchan","url":"https://example.com/hook/NEW"}`); w.Code != 200 {
		t.Fatalf("保存失败: %d %s", w.Code, w.Body.String())
	}
	if GetWebhook(db).URL != "https://example.com/hook/NEW" {
		t.Fatal("重新输入的 URL 应覆盖保存")
	}
}

// SEC-12：发送失败错误文本中的 URL/口令必须打码，不进入日志与 API 响应。
func TestRedactErrHidesSecrets(t *testing.T) {
	const token = "123456:SECRET-TOKEN"
	err := redactErr(
		&httpError{msg: `Post "https://api.telegram.org/bot` + token + `/sendMessage": connection refused`},
		token,
	)
	if strings.Contains(err.Error(), token) {
		t.Fatal("错误文本仍含 token")
	}
	if !strings.Contains(err.Error(), maskPlaceholder) {
		t.Fatal("错误文本应包含掩码占位")
	}
	if redactErr(nil, "x") != nil {
		t.Fatal("nil 错误应保持 nil")
	}
}

type httpError struct{ msg string }

func (e *httpError) Error() string { return e.msg }

// sendWebhook 对不可达地址的失败错误不得包含带凭据 URL 原文（url.Error 会回显完整 URL）。
func TestSendWebhookErrorRedacted(t *testing.T) {
	const secretURL = "https://127.0.0.1:1/hook?key=SECRETKEY"
	err := sendWebhook(WebhookConfig{Type: "generic", URL: secretURL}, "t", "c")
	if err == nil {
		t.Fatal("不可达地址应返回错误")
	}
	if strings.Contains(err.Error(), "SECRETKEY") {
		t.Fatalf("Webhook 失败错误泄露了凭据参数: %v", err)
	}
}