package traffic

import (
	"testing"
	"time"
)

func TestParseCombined(t *testing.T) {
	line := `203.0.113.9 - - [01/Dec/2026:10:21:38 +0800] "GET /index.html HTTP/1.1" 200 612 "-" "Mozilla/5.0"`
	ll, ok := parseCombined(line)
	if !ok {
		t.Fatal("标准 combined 行应解析成功")
	}
	if ll.ip != "203.0.113.9" {
		t.Fatalf("IP 不符: %q", ll.ip)
	}
	if ll.bytes != 612 {
		t.Fatalf("字节数不符: %d", ll.bytes)
	}
	if ll.day != "2026-12-01" {
		t.Fatalf("日期不符: %q", ll.day)
	}
	want := time.Date(2026, 12, 1, 10, 21, 38, 0, ll.at.Location())
	if !ll.at.Equal(want) {
		t.Fatalf("时间不符: %v", ll.at)
	}
}

func TestParseHanyuxinFormat(t *testing.T) {
	// CDN 回源：remote_addr 为 CDN 节点，xff 最左侧公网 IP 才是真实访客
	line := `104.16.1.1 - - [01/Dec/2026:12:00:00 +0800] "GET /a HTTP/1.1" 200 512 "https://ref.example" "Mozilla/5.0" xff="23.22.33.44, 10.0.0.1"`
	ll, ok := parseCombined(line)
	if !ok {
		t.Fatal("hanyuxin 格式行应解析成功")
	}
	if ll.ip != "23.22.33.44" {
		t.Fatalf("应取 XFF 首个公网 IP: %q", ll.ip)
	}
	// 直连：无 xff 字段（旧 combined）→ remote_addr
	ll, ok = parseCombined(`8.8.8.8 - - [01/Dec/2026:12:00:00 +0800] "GET / HTTP/1.1" 200 10 "-" "curl/8"`)
	if !ok || ll.ip != "8.8.8.8" {
		t.Fatalf("旧格式应回落 remote_addr: ok=%v ip=%q", ok, ll.ip)
	}
	// xff="-" → remote_addr
	ll, _ = parseCombined(`8.8.4.4 - - [01/Dec/2026:12:00:00 +0800] "GET / HTTP/1.1" 200 10 "-" "curl/8" xff="-"`)
	if ll.ip != "8.8.4.4" {
		t.Fatalf("xff=- 应回落 remote_addr: %q", ll.ip)
	}
}

func TestRealIP(t *testing.T) {
	cases := []struct {
		remote, xff, want string
	}{
		{"1.1.1.1", "-", "1.1.1.1"},
		{"1.1.1.1", "", "1.1.1.1"},
		{"104.16.1.1", "23.22.33.44", "23.22.33.44"},
		{"104.16.1.1", "10.0.0.5, 23.22.33.44", "23.22.33.44"}, // 内网链头跳过
		{"104.16.1.1", "192.168.1.1, 127.0.0.1, 8.8.8.8", "8.8.8.8"},
		{"104.16.1.1", "10.0.0.1, 192.168.0.2", "104.16.1.1"},       // 全内网 → 回落
		{"104.16.1.1", "23.22.33.44:5678, 10.0.0.1", "23.22.33.44"}, // 带端口容错
		{"104.16.1.1", "2001:db8::9, 10.0.0.1", "2001:db8::9"},      // IPv6
		{"104.16.1.1", "junk, 8.8.8.8", "8.8.8.8"},                  // 非法片段跳过
		{"", "8.8.8.8", "8.8.8.8"},
	}
	for _, c := range cases {
		if got := realIP(c.remote, c.xff); got != c.want {
			t.Fatalf("realIP(%q, %q) = %q, want %q", c.remote, c.xff, got, c.want)
		}
	}
}

func TestParseCombinedVariants(t *testing.T) {
	cases := []struct {
		line  string
		ip    string
		bytes int64
	}{
		{`2001:db8::1 - - [01/Dec/2026:00:00:00 +0000] "POST /api HTTP/2.0" 404 - "-" "curl/8"`, "2001:db8::1", 0},
		{`198.51.100.7 - alice [30/Nov/2026:23:59:59 -0500] "GET /a/b?q=1 HTTP/1.1" 304 0 "-" "-"`, "198.51.100.7", 0},
		{`192.0.2.1 - - [01/Dec/2026:08:00:00 +0800] "HEAD / HTTP/1.1" 200 0 "-" "Mozilla/5.0 (X11; Linux)"`, "192.0.2.1", 0},
	}
	for _, c := range cases {
		ll, ok := parseCombined(c.line)
		if !ok {
			t.Fatalf("应解析成功: %s", c.line)
		}
		if ll.ip != c.ip || ll.bytes != c.bytes {
			t.Fatalf("不符: %+v want ip=%s bytes=%d", ll, c.ip, c.bytes)
		}
	}
}

func TestParseCombinedRejects(t *testing.T) {
	for _, line := range []string{
		"",
		"not a log line",
		`1.2.3.4 - - [bad-time] "GET / HTTP/1.1" 200 1 "-" "-"`,
		`1.2.3.4 - - [01/Dec/2026:08:00:00 +0800] "GET / HTTP/1.1" abc 1 "-" "-"`,
	} {
		if _, ok := parseCombined(line); ok {
			t.Fatalf("应拒绝: %q", line)
		}
	}
}

func TestRotated(t *testing.T) {
	if !rotated(TrafficOffset{Offset: 100, Inode: 7}, 50, 7) {
		t.Fatal("size 回退应判定轮转")
	}
	if !rotated(TrafficOffset{Offset: 100, Inode: 7}, 500, 9) {
		t.Fatal("inode 变化应判定轮转")
	}
	if rotated(TrafficOffset{Offset: 100, Inode: 7}, 500, 7) {
		t.Fatal("正常增长不应判定轮转")
	}
	if rotated(TrafficOffset{Offset: 100, Inode: 0}, 500, 0) {
		t.Fatal("inode 不可用（0）时应退化为 size 判定")
	}
}

func TestIngestCompleteLinesOnly(t *testing.T) {
	m := &Module{}
	line := `203.0.113.9 - - [01/Dec/2026:10:21:38 +0800] "GET / HTTP/1.1" 200 100 "-" "curl"`
	if got := m.ingest("site", []byte(line+"\n"+line+"\r\n"+line)); got != 2 {
		t.Fatalf("完整行数 = %d, want 2", got)
	}
	v := m.buf[aggKey{site: "site", ip: "203.0.113.9", day: "2026-12-01"}]
	if v == nil || v.pv != 2 || v.bytes != 200 {
		t.Fatalf("聚合不符: %+v", v)
	}
}
