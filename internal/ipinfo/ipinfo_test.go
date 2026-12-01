package ipinfo

import "testing"

func TestLocalInfo(t *testing.T) {
	cases := []struct {
		ip   string
		want string
		ok   bool
	}{
		{"127.0.0.1", "本机", true},
		{"::1", "本机", true},
		{"192.168.1.10", "内网", true},
		{"10.0.0.5", "内网", true},
		{"172.16.3.4", "内网", true},
		{"fe80::1", "内网", true},
		{"0.0.0.0", "未知", true},
		{"not-an-ip", "未知", true},
		{"8.8.8.8", "", false},
		{"2606:4700::1111", "", false},
	}
	for _, c := range cases {
		info, ok := localInfo(c.ip)
		if ok != c.ok || info.Country != c.want {
			t.Errorf("localInfo(%q) = (%q,%v), want (%q,%v)", c.ip, info.Country, ok, c.want, c.ok)
		}
	}
}

func TestLookupLocalCache(t *testing.T) {
	if got := Lookup("192.168.1.1").Display(); got != "内网" {
		t.Errorf("Lookup 内网 = %q, want 内网", got)
	}
	if got := Lookup("").Country; got != "" {
		t.Errorf("Lookup 空串 = %q, want 空", got)
	}
	// 无效 IP 不应远程查询，直接返回"未知"并缓存
	if got := Lookup("bad-ip").Display(); got != "未知" {
		t.Errorf("Lookup 无效 = %q, want 未知", got)
	}
}

func TestDisplay(t *testing.T) {
	i := Info{Country: "美国", Province: "加利福尼亚州", City: "山景城", ISP: "Google LLC"}
	if got := i.Display(); got != "美国 加利福尼亚州 山景城" {
		t.Errorf("Display = %q", got)
	}
	if i.empty() {
		t.Error("非空 Info 判定为空")
	}
}
