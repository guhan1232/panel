package auth

import (
	"encoding/json"

	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// B6：Token 只存哈希——保存后记录中不得出现明文；校验哈希与旧明文记录都应通过。
func TestTokenHashStorage(t *testing.T) {
	plain := "0123456789abcdef0123456789abcdef0123456789abcdef"
	rec := &APITokenRec{Token: plain, Mode: "full"}

	stored := prepareForStore(rec)
	if stored.Token != "" {
		t.Fatalf("存储记录不应包含明文 token，实际 %q", stored.Token)
	}
	if stored.TokenHash == "" || stored.TokenHash == plain {
		t.Fatalf("TokenHash 应为 SHA-256")
	}
	b, _ := json.Marshal(stored)
	if jsonStr := string(b); strings.Contains(jsonStr, plain) {
		t.Fatalf("序列化记录不应包含明文: %s", jsonStr)
	}

	// 新哈希记录校验通过
	if !tokenMatchValue(plain, stored) {
		t.Fatal("正确 token 应匹配哈希记录")
	}
	if tokenMatchValue("wrong-token", stored) {
		t.Fatal("错误 token 不应匹配")
	}

	// 旧明文记录兼容读取
	old := parseTokenRecord(`{"token":"` + plain + `","mode":"custom","scopes":["sites"]}`)
	if old == nil || old.TokenHash == "" {
		t.Fatal("旧明文记录应即时计算哈希")
	}
	if !tokenMatchValue(plain, old) {
		t.Fatal("旧明文记录应可校验通过")
	}
	// 旧格式纯 hex 字符串
	legacy := parseTokenRecord(plain)
	if legacy == nil || !tokenMatchValue(plain, legacy) {
		t.Fatal("旧格式纯 hex 记录应可校验通过")
	}
}

// SEC-14：full/custom × read/write 真值表——full+readonly 保留只读（不再静默放宽）。
func TestBuildPermFullReadOnlyPreserved(t *testing.T) {
	cases := []struct {
		name     string
		mode     string
		scopes   []string
		readonly bool
		wantRO   bool
	}{
		{"full+写", "full", nil, false, false},
		{"full+只读", "full", nil, true, true},
		{"custom+写", "custom", []string{"sites"}, false, false},
		{"custom+只读", "custom", []string{"sites"}, true, true},
	}
	for _, c := range cases {
		rec, err := BuildPerm(&PermInput{Mode: c.mode, Scopes: c.scopes, ReadOnly: c.readonly})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if rec.ReadOnly != c.wantRO {
			t.Errorf("%s: ReadOnly=%v, want %v（不得静默放宽）", c.name, rec.ReadOnly, c.wantRO)
		}
	}
}

// permCtx 构造带指定方法/路径的 gin.Context（tokenPermDenied 直接调用）。
func permCtx(method, path string) *gin.Context {
	w := httptest.NewRecorder()
	g, _ := gin.CreateTestContext(w)
	g.Request = httptest.NewRequest(method, path, nil)
	return g
}

// SEC-14：只读 Token 的方法拦截——MCP JSON-RPC 协议 POST 放行（initialize/
// tools/list 等查询同走 POST，传输层不等于业务写操作），业务写 POST 仍拦；
// WS 执行路径不受影响；写类工具的最终拦截由 execTool 回环二次授权完成。
func TestTokenPermDeniedMCPPost(t *testing.T) {
	ro := &APITokenRec{Mode: "custom", Scopes: []string{"sites", "mcp"}, ReadOnly: true}
	rw := &APITokenRec{Mode: "full"}

	cases := []struct {
		name   string
		rec    *APITokenRec
		method string
		path   string
		want   bool
	}{
		{"只读+MCP POST 放行", ro, "POST", "/api/mcp", false},
		{"只读+业务 POST 拦截", ro, "POST", "/api/sites", true},
		{"只读+DELETE 拦截", ro, "DELETE", "/api/sites/1", true},
		{"只读+GET 放行", ro, "GET", "/api/sites", false},
		{"只读+WS GET 拦截", ro, "GET", "/api/ws/terminal", true},
		{"可写+POST 放行", rw, "POST", "/api/sites", false},
	}
	for _, c := range cases {
		if got := tokenPermDenied(permCtx(c.method, c.path), c.rec); got != c.want {
			t.Errorf("%s: denied=%v, want %v", c.name, got, c.want)
		}
	}
}
