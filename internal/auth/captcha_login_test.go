package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/glebarez/sqlite"

	"cnb.cool/hanyuxin/panel/internal/config"
	"cnb.cool/hanyuxin/panel/internal/core"
)

type captchaAPIResp struct {
	Code int            `json:"code"`
	Msg  string         `json:"msg"`
	Data map[string]any `json:"data"`
}

func newCaptchaTestServer(t *testing.T) (*gin.Engine, *Service) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开内存数据库失败: %v", err)
	}
	if err := db.AutoMigrate(&core.User{}, &core.Session{}); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("right-pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt 失败: %v", err)
	}
	if err := db.Create(&core.User{Username: "admin", Password: string(hash), Role: "admin"}).Error; err != nil {
		t.Fatalf("建用户失败: %v", err)
	}
	svc := New(db, &config.Config{DataDir: t.TempDir()})
	r := gin.New()
	svc.Register(r)
	return r, svc
}

func doJSON(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func fetchCaptcha(t *testing.T, r *gin.Engine, svc *Service) (id, code string) {
	t.Helper()
	rec := doJSON(r, http.MethodGet, "/auth/captcha", "")
	var resp captchaAPIResp
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.Code != 0 {
		t.Fatalf("获取验证码失败: code=%d err=%v", resp.Code, err)
	}
	id, _ = resp.Data["id"].(string)
	svg, _ := resp.Data["svg"].(string)
	if id == "" || !strings.HasPrefix(svg, "<svg") {
		t.Fatalf("验证码响应异常: id=%q", id)
	}
	svcCode := ""
	svc.captcha.mu.Lock()
	if e, ok := svc.captcha.m[id]; ok {
		svcCode = e.code
	}
	svc.captcha.mu.Unlock()
	if svcCode == "" {
		t.Fatalf("验证码未落存: id=%q", id)
	}
	return id, svcCode
}

// login 强制图形验证码：缺验 400、APP 客户端豁免、正确验证码 + 大小写不敏感放行、
// 单次有效（失败与成功均消费）。
func TestLoginCaptchaEnforcement(t *testing.T) {
	r, svc := newCaptchaTestServer(t)
	loginBody := func(extra string) string {
		return `{"username":"admin","password":"right-pass"` + extra + `}`
	}

	// 缺验证码 → 400 业务错误
	rec := doJSON(r, http.MethodPost, "/auth/login", loginBody(`}`))
	var resp captchaAPIResp
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Code != 400 || !strings.Contains(resp.Msg, "图形验证码") {
		t.Fatalf("缺验证码应 400：code=%d msg=%q", resp.Code, resp.Msg)
	}

	// APP 客户端（client=app）豁免验证码
	rec = doJSON(r, http.MethodPost, "/auth/login", `{"username":"admin","password":"right-pass","client":"app"}`)
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Code != 0 {
		t.Fatalf("client=app 不应要求验证码：code=%d msg=%q", resp.Code, resp.Msg)
	}

	// 正确验证码（大写输入）→ 登录成功并下发会话 Cookie
	id, code := fetchCaptcha(t, r, svc)
	rec = doJSON(r, http.MethodPost, "/auth/login", loginBody(`,"captcha_id":"`+id+`","captcha_code":"`+strings.ToUpper(code)+`"}`))
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Code != 0 {
		t.Fatalf("正确验证码应登录成功：code=%d msg=%q", resp.Code, resp.Msg)
	}
	cookies := rec.Result().Cookies()
	found := false
	for _, ck := range cookies {
		if ck.Name == CookieSession && ck.Value != "" {
			found = true
		}
	}
	if !found {
		t.Fatal("登录成功应下发会话 Cookie")
	}

	// 单次有效：同一 ID 复用 → 400
	rec = doJSON(r, http.MethodPost, "/auth/login", loginBody(`,"captcha_id":"`+id+`","captcha_code":"`+code+`"}`))
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Code != 400 {
		t.Fatalf("验证码应单次有效：code=%d", resp.Code)
	}

	// 错误验证码 → 400，且消费后同 ID 重试仍 400
	id2, _ := fetchCaptcha(t, r, svc)
	rec = doJSON(r, http.MethodPost, "/auth/login", loginBody(`,"captcha_id":"`+id2+`","captcha_code":"zzzz"}`))
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Code != 400 {
		t.Fatalf("错误验证码应 400：code=%d", resp.Code)
	}
	rec = doJSON(r, http.MethodPost, "/auth/login", loginBody(`,"captcha_id":"`+id2+`","captcha_code":"zzzz"}`))
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Code != 400 {
		t.Fatalf("错误验证码消费后重试应仍 400：code=%d", resp.Code)
	}
}

// need_2fa 回存：首次提交验证码被消费，因缺 TOTP 码返回 need_2fa 后，二次提交沿用同一验证码应通过。
func TestLoginCaptchaRestoreOn2FA(t *testing.T) {
	r, svc := newCaptchaTestServer(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("right-pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := totpGenerate()
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.db.Create(&core.User{Username: "twofa", Password: string(hash), Role: "admin", TOTPSecret: secret}).Error; err != nil {
		t.Fatal(err)
	}

	id, code := fetchCaptcha(t, r, svc)
	rec := doJSON(r, http.MethodPost, "/auth/login",
		`{"username":"twofa","password":"right-pass","captcha_id":"`+id+`","captcha_code":"`+code+`"}`)
	var resp captchaAPIResp
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Code != 0 || resp.Data["need_2fa"] != true {
		t.Fatalf("首次提交应返回 need_2fa：code=%d data=%v", resp.Code, resp.Data)
	}

	// 二次提交：同一验证码 + TOTP 码 → 成功
	totpNow, err := totpCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	rec = doJSON(r, http.MethodPost, "/auth/login",
		`{"username":"twofa","password":"right-pass","code":"`+totpNow+`","captcha_id":"`+id+`","captcha_code":"`+code+`"}`)
	resp = captchaAPIResp{}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Code != 0 || resp.Data["need_2fa"] == true {
		t.Fatalf("回存验证码二次提交应登录成功：code=%d data=%v body=%s", resp.Code, resp.Data, rec.Body.String())
	}
}
