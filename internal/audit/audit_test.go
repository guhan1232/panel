package audit

import (
	"strings"
	"testing"
)

// B1：审计脱敏——敏感键（含嵌套 SSH 私钥/口令）必须打码，非 JSON/超限只记摘要。
func TestSanitizeBody(t *testing.T) {
	cases := []struct {
		name   string
		in     string
		want   string // 期望包含的片段
		notWant string // 期望不包含的片段
	}{
		{
			name:     "顶层 password",
			in:       `{"username":"a","password":"p@ss"}`,
			want:     `"password":"******"`,
			notWant:  "p@ss",
		},
		{
			name:     "嵌套 private_key/passphrase（SSH 安装请求体）",
			in:       `{"host":"1.2.3.4","auth":{"private_key":"-----BEGIN OPENSSH PRIVATE KEY-----","passphrase":"secret!"}}`,
			want:     `"auth":"******"`,
			notWant:  "BEGIN OPENSSH",
		},
		{
			name:     "api_key / token / credential 等补充关键字",
			in:       `{"api_key":"k1","token":"t1","credential":"c1"}`,
			want:     `"token":"******"`,
			notWant:  `"t1"`,
		},
		{
			name:     "非 JSON 只记长度与摘要",
			in:       "raw plain text body",
			want:     "<body 未落盘",
			notWant:  "plain text body",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := sanitizeBody([]byte(tc.in))
			if !strings.Contains(out, tc.want) {
				t.Fatalf("期望包含 %q，实际 %q", tc.want, out)
			}
			if tc.notWant != "" && strings.Contains(out, tc.notWant) {
				t.Fatalf("不应包含敏感原文 %q，实际 %q", tc.notWant, out)
			}
		})
	}
}

// 超过 8KB 的 JSON 请求体不落原文。
func TestSanitizeBodyOversized(t *testing.T) {
	big := `{"password":"x","pad":"` + strings.Repeat("a", maxBodyCapture+10) + `"}`
	out := sanitizeBody([]byte(big))
	if strings.Contains(out, strings.Repeat("a", 100)) {
		t.Fatalf("超限请求体不应落原文，实际前 200 字节: %.200q", out)
	}
	if !strings.Contains(out, "<body 未落盘") {
		t.Fatalf("超限应记摘要，实际 %.100q", out)
	}
}

// 敏感键递归匹配应覆盖 SSH 安装的实际字段名。
func TestSensitiveKeys(t *testing.T) {
	for _, k := range []string{"password", "PASSPHRASE", "private_key", "privateKey", "secret", "token", "api-key", "apiKey", "credential", "auth"} {
		if !sensitiveKeys.MatchString(k) {
			t.Fatalf("键 %q 应被识别为敏感", k)
		}
	}
	for _, k := range []string{"username", "host", "port", "mode"} {
		if sensitiveKeys.MatchString(k) {
			t.Fatalf("键 %q 不应被误判为敏感", k)
		}
	}
}
