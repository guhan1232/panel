package firewall

import "testing"

// B2：来源地址严格解析——带斜杠的畸形输入一律拒绝。
func TestValidateSource(t *testing.T) {
	valid := []string{"", "10.0.0.1", "192.168.1.0/24", "::1", "fe80::/10"}
	for _, s := range valid {
		if err := validateSource(s); err != nil {
			t.Fatalf("合法来源 %q 不应报错: %v", s, err)
		}
	}
	invalid := []string{
		"a/b",                      // 注入 payload（斜杠 + 非 CIDR）
		"1.2.3.4/99/;reboot",       // 命令注入
		"'; firewall-cmd x'",       // 引号闭合注入
		"1.2.3.4/",                 // 残缺 CIDR
		"999.1.1.1",                // 非法 IP
		"10.0.0.0/33",              // 非法掩码
		"10.0.0.1  ; rm -rf /",     // 空格注入
	}
	for _, s := range invalid {
		if err := validateSource(s); err == nil {
			t.Fatalf("非法来源 %q 应被拒绝", s)
		}
	}
}

// firewalld 参数数组不包含 shell 引号拼接痕迹（防注入回归）。
func TestFirewalldRuleArgsNoShell(t *testing.T) {
	r := &FirewallRule{Protocol: "tcp", Ports: "80", Source: "10.0.0.0/8", Action: "accept", Direction: "in"}
	args, rm := firewalldRuleArgs(r, "80")
	if len(args) == 0 || len(rm) == 0 {
		t.Fatal("应生成添加与删除参数")
	}
	for _, a := range append(args, rm...) {
		if containsAny(a, "\"", "'", ";", "`") {
			t.Fatalf("参数不应包含 shell 元字符: %q", a)
		}
	}
}

func containsAny(s string, chars ...string) bool {
	for _, c := range chars {
		if stringContains(s, c) {
			return true
		}
	}
	return false
}

func stringContains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
