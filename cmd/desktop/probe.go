//go:build windows

// probe.go —— 面板可达性探测（在后台 goroutine 中执行，避免阻塞 UI 线程）。
package main

import (
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"strconv"
	"time"
)

// probeResult 探测结果（JSON 回传给管理页 window.__probeResult）。
type probeResult struct {
	OK  bool   `json:"ok"`
	Msg string `json:"msg"`
}

func probePanel(host, entrance string, timeout time.Duration) probeResult {
	if host == "" {
		return probeResult{OK: false, Msg: "面板地址无效"}
	}
	target := panelURL(host, entrance)
	// 入口 Cookie 必须带上：面板对未带入口 Cookie 的首页会再次 302 回 /s/<entrance>，
	// 无 CookieJar 会陷入 302 循环（stopped after 10 redirects）。
	jar, err := cookiejar.New(nil)
	if err != nil {
		return probeResult{OK: false, Msg: "内部错误：" + err.Error()}
	}
	client := &http.Client{
		Timeout: timeout,
		Jar:     jar,
		// 面板默认自签证书：探测侧直接放行校验
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return errors.New("重定向次数过多（疑似入口错误或面板配置异常）")
			}
			return nil
		},
	}
	resp, err := client.Get(target)
	if err != nil {
		return probeResult{OK: false, Msg: "连接失败：" + err.Error()}
	}
	defer resp.Body.Close()
	final := resp.Request.URL.String()
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 400:
		return probeResult{OK: true, Msg: "连接成功（HTTP " + strconv.Itoa(resp.StatusCode) + "）→ " + final}
	case resp.StatusCode == 404:
		return probeResult{OK: false, Msg: "可达但返回 404：安全入口可能不正确（注意：面板重新生成入口后，旧绑定二维码会失效）→ " + target}
	default:
		return probeResult{OK: false, Msg: "可达但返回异常状态 HTTP " + strconv.Itoa(resp.StatusCode) + " → " + final}
	}
}
