//go:build windows

package main

import "testing"

// 用户提供的第一手样本：Web 端「绑定 APP」二维码复制的文本。
const sampleBind = "hanyuxin://bind?v=1&host=https%3A%2F%2Fpanel.hanyuxin.cn&entrance=0cc665838&key=14797b5a539614c0afeccc57466ea1b9533f80e2b192712bbe92466d2c5efd&name=%E5%AF%92%E8%AF%AD%E9%A6%A8%2Fpanel.hanyuxin.cn"

func TestParseBindText(t *testing.T) {
	host, entrance, key := parseBindText(sampleBind)
	t.Logf("host=%q entrance=%q key=%q", host, entrance, key)
	if host != "https://panel.hanyuxin.cn" || entrance != "0cc665838" {
		t.Fatalf("bind QR parse failed: host=%q entrance=%q", host, entrance)
	}
	if key != "14797b5a539614c0afeccc57466ea1b9533f80e2b192712bbe92466d2c5efd" {
		t.Fatalf("bind key parse failed: %q", key)
	}
	// 完整访问地址形式（无 key）
	host, entrance, key = parseBindText("https://panel.hanyuxin.cn/s/0cc665838")
	if host != "https://panel.hanyuxin.cn" || entrance != "0cc665838" || key != "" {
		t.Fatalf("URL parse failed: host=%q entrance=%q key=%q", host, entrance, key)
	}
	// login 码：key 一次性，不提取
	host, entrance, key = parseBindText("hanyuxin://login?v=1&host=https%3A%2F%2F1.2.3.4%3A8080&entrance=abcd1234&key=xx&v2=0")
	if host != "https://1.2.3.4:8080" || entrance != "abcd1234" || key != "" {
		t.Fatalf("login QR parse failed: host=%q entrance=%q key=%q", host, entrance, key)
	}
	// 首尾空白
	host, entrance, _ = parseBindText("  \n" + sampleBind + "\n ")
	if host != "https://panel.hanyuxin.cn" || entrance != "0cc665838" {
		t.Fatalf("trimmed parse failed: host=%q entrance=%q", host, entrance)
	}
}

func TestBindName(t *testing.T) {
	name := bindName(sampleBind)
	t.Logf("name=%q", name)
	if name != "寒语馨/panel.hanyuxin.cn" {
		t.Fatalf("bind name decode failed: %q", name)
	}
}
