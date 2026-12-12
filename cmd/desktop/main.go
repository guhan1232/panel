//go:build windows

// Package main —— 云枢面板（CluPanel）Windows 桌面客户端（clupanel-desktop）装配层。
//
// 架构（v2 重构后）：
//
//	cmd/desktop               装配：WebView2 窗口 + JS 桥（bridge.go）+ 注入脚本（scripts.go）
//	internal/desktop/store    数据层：服务器配置持久化 + DPAPI 凭据加密 + 地址/二维码解析
//	internal/desktop/remote   远端层：SSH 拨号（终端）、SFTP/FTP 统一文件系统（remoteFS）
//	internal/desktop/local    本地服务：壳页面路由、文件操作端点、SSH 终端 WebSocket 桥
//	internal/desktop/ui       界面资产：app.html（服务器/终端/文件一体）+ xterm.js
//
// 定位：与 Android APP 平行的原生 Windows 多机管理工具，单 exe 分发。
// 内置 WebView2 浏览器登录面板管理全部机器；SSH 终端/SFTP/FTP 为原生直连。
//
// 安全设计：凭据 DPAPI（CurrentUser）加密落盘；本地服务仅绑定 127.0.0.1 随机端口；
// 密文类字段不进程外回传（视图只回 has_* 布尔）。
package main

import (
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/jchv/go-webview2"

	"cnb.cool/hanyuxin/panel/internal/desktop/local"
	"cnb.cool/hanyuxin/panel/internal/desktop/store"
)

const appVersion = "2.0.0"

func main() {
	dataDir := store.DataDir()
	_ = os.MkdirAll(dataDir, 0o700)

	// WebView2 使用正常的系统 CA 校验；自签证书须由用户通过可信流程安装 CA。
	// 不设置全局忽略证书错误的浏览器参数，也不自动信任证书错误。

	autotest := hasFlag("--autotest")
	st := store.Load(dataDir)

	// 本地服务：仅监听 127.0.0.1 随机端口；启动生成随机令牌（B8：/fs/*、/ws/ssh/*
	// 要求携带，配合 Host/Origin 校验防恶意网页跨站借用本地服务）
	localToken := randomToken32()
	srv := &local.Server{
		Store:       st,
		Autotest:    autotest,
		AutologPath: filepath.Join(dataDir, "autotest.log"),
		Token:       localToken,
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	srv.Port = ln.Addr().(*net.TCPAddr).Port
	go func() { _ = http.Serve(ln, srv.Handler()) }()
	mgrOrigin := fmt.Sprintf("http://127.0.0.1:%d", srv.Port)

	// WebView2：独立用户数据目录（登录会话持久化）
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		DataPath:  store.ProfileDir(dataDir),
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title: "云枢面板", Width: 1280, Height: 840, Center: true,
		},
	})
	if w == nil {
		log.Fatal("WebView2 初始化失败：请安装 Microsoft Edge WebView2 运行时（Windows 10/11 一般已内置）")
	}
	defer w.Destroy()

	b := &bridge{w: w, st: st, mgrOrigin: mgrOrigin, dataDir: dataDir, autotest: autotest}
	b.register()
	sourceGuard, err := installSourceBridge(w, b.receive)
	if err != nil {
		log.Fatal("无法安装 WebView 宿主来源校验，拒绝启动：", err)
	}
	defer sourceGuard.close()

	// 兼容性修复：新版 WebView2 运行时中 window.external 是只读宿主对象，
	// go-webview2 内置 Bind stub（window.external.invoke）静默失效导致所有
	// 绑定调用抛 TypeError。注入 shim 重新包装绑定函数，直接走
	// window.chrome.webview.postMessage；_rpc 序号/JSON 协议与库一致，Go 侧无感。
	shimNames := append([]string{}, boundNames...)
	if autotest {
		shimNames = append(shimNames, "__testLog")
	}
	w.Init(fmt.Sprintf(bindShimScript, strings.Join(shimNames, `","`)))

	// --autotest：无头冒烟诊断。结果写数据目录 autotest.log（双通道：
	// __testLog 绑定 + /__autotest fetch 端点），验证桥与页面链路。
	if autotest {
		b.registerTestLog()
		w.Init(docTraceScript())
		if openID := flagValue("--autotest-open"); openID != "" {
			w.Init(autoOpenScript(mgrOrigin, openID))
		} else {
			w.Init(importProbeScript())
		}
	}

	// 悬浮「服务器管理」按钮：面板页常驻，返回壳页面
	w.Init(fmt.Sprintf(homePillScript, mgrOrigin))

	w.Navigate(mgrOrigin)
	w.Run()
}

func hasFlag(name string) bool {
	for i, a := range os.Args[1:] {
		if a == name {
			return true
		}
		_ = i
	}
	return false
}

// randomToken32 生成 64 位 hex 随机令牌（本地服务鉴权用）。
func randomToken32() string {
	b := make([]byte, 32)
	if _, err := crand.Read(b); err != nil {
		log.Fatal("生成本地令牌失败: ", err)
	}
	return hex.EncodeToString(b)
}

// flagValue 取 "--name value" 形式的旗标值（无则空串）。
func flagValue(name string) string {
	for i, a := range os.Args[1:] {
		if a == name && i+1 < len(os.Args)-1 {
			return os.Args[i+2]
		}
	}
	return ""
}

var _ = json.Marshal // 保留（bridge.go 也用）
