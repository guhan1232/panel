//go:build windows

// probe.go —— 面板可达性探测（在后台 goroutine 中执行，避免阻塞 UI 线程）。
package main

import (
	"crypto/tls"
	"net/http"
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
	client := &http.Client{
		Timeout: timeout,
		// 面板默认自签证书：探测侧直接放行校验
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
	}
	resp, err := client.Get(target)
	if err != nil {
		return probeResult{OK: false, Msg: "连接失败：" + err.Error()}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 400:
		return probeResult{OK: true, Msg: "连接成功（HTTP " + strconv.Itoa(resp.StatusCode) + "）→ " + target}
	case resp.StatusCode == 404:
		return probeResult{OK: false, Msg: "可达但返回 404：安全入口可能不正确 → " + target}
	default:
		return probeResult{OK: false, Msg: "可达但返回异常状态 HTTP " + strconv.Itoa(resp.StatusCode) + " → " + target}
	}
}
