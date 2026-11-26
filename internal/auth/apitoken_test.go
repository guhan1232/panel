package auth

import (
	"encoding/json"
	"testing"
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
	if jsonStr := string(b); contains(jsonStr, plain) {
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

func contains(s, sub string) bool {
	return len(s) >= len(sub) && strings_index(s, sub) >= 0
}

func strings_index(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
