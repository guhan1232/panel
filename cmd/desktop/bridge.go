//go:build windows

// bridge.go —— JS↔Go 绑定桥（Bind 注入到壳页面与面板页）+ 系统打开。
package main

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"reflect"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"

	"cnb.cool/hanyuxin/panel/internal/desktop/store"
)

// boundNames 全部 JS 绑定名（供 bindShimScript 重新包装）。
var boundNames = []string{
	"appInfo", "srvList", "srvSave", "srvDelete", "srvImport",
	"srvOpen", "srvProbe", "appHome", "appOpenExternal",
}

// bridge 绑定实现集合。
type bridge struct {
	w         webview2.WebView
	st        *store.Store
	mgrOrigin string
	dataDir   string
	autotest  bool
	bindings  map[string]reflect.Value
}

// register 注册全部绑定。注意绑定在 UI 线程同步执行：网络类操作放
// goroutine + Dispatch 回调（如 srvProbe），其余仅做内存/磁盘快速操作。
func (b *bridge) register() {
	_ = b.bind("appInfo", func() map[string]interface{} {
		return map[string]interface{}{
			"version":    appVersion,
			"data_dir":   b.dataDir,
			"mgr_origin": b.mgrOrigin,
		}
	})

	_ = b.bind("srvList", func() []*store.View { return b.st.ListViews() })

	// srvSave JSON 载荷式新增/更新（含 SSH/FTP 直连配置）。
	// password/bind_key/ssh_password/ssh_key/ftp_password 语义：
	// 空串=保持不变，"\x00clear"=清除；payload.clear=true 全清。
	_ = b.bind("srvSave", func(payload string) map[string]interface{} {
		var p store.SavePayload
		if err := json.Unmarshal([]byte(payload), &p); err != nil {
			return map[string]interface{}{"ok": false, "msg": "参数解析失败：" + err.Error()}
		}
		p.Host, p.Entrance = store.NormalizePanelInput(
			strings.TrimSpace(p.Host), strings.TrimSpace(p.Entrance))
		if p.ID == "" && (p.Host == "" || p.Entrance == "") {
			return map[string]interface{}{"ok": false, "msg": "面板地址与安全入口不能为空（面板 config.yaml 的 entrance，或 Web 端二维码中的 entrance 参数）"}
		}
		p.SSH.HostKey = strings.TrimSpace(p.SSH.HostKey)
		if err := store.ValidateSSHHostKey(p.SSH.HostKey); err != nil {
			return map[string]interface{}{"ok": false, "msg": err.Error()}
		}
		old := b.st.Get(p.ID)
		target := store.Server{Host: p.Host, SSH: p.SSH}
		if target.Host == "" && old != nil {
			target.Host = old.Host
		}
		host, port, _ := target.SSHTarget()
		// 指纹变化或连接目标变化都必须重新确认身份；回填的旧指纹
		// 不因地址变化就自动信任新目标。
		needTrustConfirm := p.SSH.HostKey != "" && old != nil && func() bool {
			if old.SSH.HostKey != p.SSH.HostKey {
				return true
			}
			oh, op, _ := old.SSHTarget()
			return oh != host || op != port
		}()
		if old == nil {
			needTrustConfirm = p.SSH.HostKey != ""
		}
		if needTrustConfirm && !confirmSSHTrust(b.w.Window(), host, port, p.SSH.HostKey) {
			return map[string]interface{}{"ok": false, "msg": "未确认 SSH 主机身份，配置未保存"}
		}
		p.HostKeyConfirmed = needTrustConfirm
		if _, err := b.st.Upsert(p); err != nil {
			return map[string]interface{}{"ok": false, "msg": err.Error()}
		}
		return map[string]interface{}{"ok": true}
	})

	_ = b.bind("srvDelete", func(id string) bool { return b.st.Remove(id) })

	// srvImport 解析「绑定 APP」/扫码登录二维码内容（hanyuxin://bind|login?...）或完整面板地址。
	_ = b.bind("srvImport", func(text string) map[string]interface{} {
		host, entrance, key := store.ParseBindText(text)
		if host == "" {
			return map[string]interface{}{"ok": false, "msg": "无法识别：需要 hanyuxin:// 二维码内容或 http(s) 面板地址"}
		}
		return map[string]interface{}{"ok": true, "host": host, "entrance": entrance,
			"name": store.BindName(text), "key": key}
	})

	// srvOpen 在内置浏览器中打开面板（入口串 /s/<entrance> 写入入口 Cookie）。
	_ = b.bind("srvOpen", func(id string) string {
		sv := b.st.Get(id)
		if sv == nil {
			return "not found"
		}
	// 绑定密钥自动登录：登录页出现时用 key 调 /api/auth/bind/login 换
	// 30 天会话并写入 wm_session Cookie，免账号密码（scripts.go）。
	// DATA-13：凭据注入按版本失效——本轮有凭据注入时先递增版本（一次），
	// 旧注入脚本（换 key/换服务器/清除记录后仍注册在 Init 列表）发现版本不匹配
	// 即放弃，只允许当前仍授权的凭据参与；无凭据时零注入（保持契约）。
	injected := false
	bump := `(function(){ window.__hxyCredVersion = (window.__hxyCredVersion || 0) + 1; })();`
	if key, err := sv.BindCredentials(); err == nil && key != "" {
		if !injected {
			b.w.Init(bump)
			injected = true
		}
		b.w.Init(autoBindScript(sv.Host, key))
	}
		// 保存过账密：注入登录表单自动填充脚本（按 origin 匹配，不自动提交）
		if sv.Username != "" && sv.Password != "" {
			if u, p, err := sv.Credentials(); err == nil {
				if !injected {
					b.w.Init(bump)
					injected = true
				}
				b.w.Init(autoFillScript(sv.Host, u, p))
			}
		}
		b.st.TouchOpen(id)
		b.w.SetTitle("寒语馨面板 · " + sv.Name)
		b.w.Navigate(store.PanelURL(sv.Host, sv.Entrance))
		return "ok"
	})

	// srvProbe 异步探测面板可达性（网络调用放 goroutine，避免卡 UI 线程）。
	_ = b.bind("srvProbe", func(host, entrance string) string {
		host, entrance = store.NormalizePanelInput(strings.TrimSpace(host), strings.TrimSpace(entrance))
		go func() {
			res := probePanel(host, entrance, 8*time.Second)
			b.w.Dispatch(func() {
				b.w.Eval("window.__probeResult && window.__probeResult(" + mustJSON(res) + ");")
			})
		}()
		return "started"
	})

	_ = b.bind("appHome", func() string {
		b.w.SetTitle("寒语馨面板")
		b.w.Navigate(b.mgrOrigin)
		return "ok"
	})

	// appOpenExternal 在系统默认浏览器打开（仅允许 http/https）。
	_ = b.bind("appOpenExternal", func(raw string) string {
		u := strings.TrimSpace(raw)
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			return "blocked"
		}
		go shellOpen(u)
		return "ok"
	})
}

// registerTestLog autotest 诊断绑定（写入数据目录 autotest.log）。
func (b *bridge) registerTestLog() {
	_ = b.bind("__testLog", func(msg string) string {
		appendAutolog(b.dataDir, timeNow()+" [BIND] "+msg+"\n")
		return "ok"
	})
}

// ---- 面板可达性探测 ----

type probeResult struct {
	OK  bool   `json:"ok"`
	Msg string `json:"msg"`
}

// probePanel 探测 https://host/s/<entrance>。
// CookieJar 必须带：面板对未带入口 Cookie 的首页会再次 302 回 /s/<entrance>，
// 无 Cookie 会陷入重定向循环；证书按正常系统 CA 校验。
func probePanel(host, entrance string, timeout time.Duration) probeResult {
	if host == "" {
		return probeResult{OK: false, Msg: "面板地址无效"}
	}
	target := store.PanelURL(host, entrance)
	jar, err := cookiejar.New(nil)
	if err != nil {
		return probeResult{OK: false, Msg: "内部错误：" + err.Error()}
	}
	client := &http.Client{
		Timeout: timeout,
		Jar:     jar,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		},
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
	switch code := resp.StatusCode; {
	case code >= 200 && code < 400:
		return probeResult{OK: true, Msg: "连接成功（HTTP " + fmt.Sprint(code) + "）→ " + final}
	case code == 404:
		return probeResult{OK: false, Msg: "可达但返回 404：安全入口可能不正确（注意：面板重新生成入口后，旧绑定二维码会失效）→ " + target}
	default:
		return probeResult{OK: false, Msg: "可达但返回异常状态 HTTP " + fmt.Sprint(code) + " → " + final}
	}
}

// ---- Win32 ----

var shell32 = syscall.NewLazyDLL("shell32.dll")
var procShellExecuteW = shell32.NewProc("ShellExecuteW")

// confirmSSHTrust 使用宿主原生确认框，默认选“否”；页面不能替用户自动确认。
func confirmSSHTrust(owner unsafe.Pointer, host string, port int, fingerprint string) bool {
	text, _ := syscall.UTF16PtrFromString(fmt.Sprintf("SSH 主机：%s:%d\n指纹：%s\n\n请通过服务器控制台等独立可信渠道核对指纹。\n指纹变化可能意味着中间人攻击，不要仅依据连接错误提示替换。\n\n已核对并信任此主机？", host, port, fingerprint))
	title, _ := syscall.UTF16PtrFromString("确认 SSH 主机身份")
	result, _, _ := syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(
		uintptr(owner), uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 0x4|0x30|0x100)
	return result == 6 // IDYES (MB_YESNO | MB_ICONWARNING | MB_DEFBUTTON2)
}

// shellOpen 调 ShellExecuteW 用系统默认程序打开链接。
func shellOpen(u string) {
	act, _ := syscall.UTF16PtrFromString("open")
	tgt, _ := syscall.UTF16PtrFromString(u)
	_, _, _ = procShellExecuteW.Call(0, uintptr(unsafe.Pointer(act)),
		uintptr(unsafe.Pointer(tgt)), 0, 0, 1)
}

// mustJSON 序列化（Eval 回调用，失败返回 null）。
func mustJSON(v interface{}) string {
	b, _ := json.Marshal(v)
	return string(b)
}
