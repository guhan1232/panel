//go:build windows

// Package main —— 寒语馨面板 Windows 桌面客户端（hanyuxin-desktop）。
//
// 定位：与 Android APP 平行的原生 Windows 工具，单 exe 分发。
// 内嵌 WebView2 浏览器：本地管理页维护面板（服务器）列表，点击打开后
// 在同一窗口内访问面板登录页并像浏览器一样管理全部机器（网站/数据库/
// Docker/终端/节点管理等全功能，由面板 Web 端提供）。
//
// 安全与体验设计：
//   - 凭据用 Windows DPAPI（CurrentUser）加密落盘，不存明文
//   - WebView2 用户数据目录独立于系统 Edge，登录会话跨启动保留
//   - 面板默认自签 HTTPS：通过 WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS
//     放行证书错误（仅影响本进程）
//   - 保存过账密的面板，打开时自动填充登录表单（不自动提交，留 TOTP 余地）
package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
)

//go:embed manager.html
var managerHTML []byte

const appVersion = "1.0.0"

// clearPasswordMark srvSave 的清除密码哨兵值。
const clearPasswordMark = "\x00clear"

func main() {
	dataDir := dataDir()
	mustMkdir(dataDir)

	// 面板默认自签 10 年证书：放行证书错误（仅本进程生效，不影响系统浏览器）
	os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--ignore-certificate-errors")

	st := loadStore(dataDir)

	// 本地管理页：仅监听 127.0.0.1 随机端口，页面由 go:embed 内嵌
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(managerHTML)
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	go func() { _ = http.Serve(ln, mux) }()
	mgrOrigin := fmt.Sprintf("http://127.0.0.1:%d", ln.Addr().(*net.TCPAddr).Port)

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		DataPath:  profileDir(dataDir), // 独立用户数据目录：登录会话持久化
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title: "寒语馨面板", Width: 1280, Height: 840, Center: true,
		},
	})
	if w == nil {
		log.Fatal("WebView2 初始化失败：请安装 Microsoft Edge WebView2 运行时（Windows 10/11 一般已内置）")
	}
	defer w.Destroy()

	setActive := func(name string) {
		title := "寒语馨面板"
		if name != "" {
			title = "寒语馨面板 · " + name
		}
		w.SetTitle(title)
	}

	// 悬浮「管理」按钮：注入到每个文档，非管理页显示，点击返回服务器列表
	w.Init(fmt.Sprintf(homePillScript, mgrOrigin))

	// ---- JS 绑定（Bind 注入到每个文档，返回值 JSON 序列化为 Promise 结果）----

	_ = w.Bind("appInfo", func() map[string]interface{} {
		return map[string]interface{}{
			"version":    appVersion,
			"data_dir":   dataDir,
			"mgr_origin": mgrOrigin,
		}
	})

	_ = w.Bind("srvList", func() []*serverView { return st.listRedacted() })

	// srvSave 新增/更新面板。password 语义：新增时原样保存；更新时
	// 空串=保持不变，clearPasswordMark=清除，其余=替换。
	_ = w.Bind("srvSave", func(id, name, host, entrance, username, password string, clearPass bool) map[string]interface{} {
		host, entrance = normalizePanelInput(strings.TrimSpace(host), strings.TrimSpace(entrance))
		if host == "" {
			return map[string]interface{}{"ok": false, "msg": "面板地址无效：需要 http(s)://IP:端口 或完整面板地址"}
		}
		if entrance == "" {
			return map[string]interface{}{"ok": false, "msg": "安全入口不能为空（面板 config.yaml 的 entrance，或 Web 端二维码中的 entrance 参数）"}
		}
		if strings.TrimSpace(name) == "" {
			name = hostDisplay(host)
		}
		sv := st.upsert(id, name, host, entrance, strings.TrimSpace(username))
		if sv == nil {
			return map[string]interface{}{"ok": false, "msg": "面板不存在或已被删除"}
		}
		switch {
		case clearPass:
			sv.setPassword("")
		case password != "":
			if err := sv.setPassword(password); err != nil {
				return map[string]interface{}{"ok": false, "msg": "凭据加密保存失败：" + err.Error()}
			}
		}
		st.save()
		return map[string]interface{}{"ok": true, "id": sv.ID}
	})

	_ = w.Bind("srvDelete", func(id string) bool { return st.remove(id) })

	// srvImport 解析「绑定 APP」二维码内容（hanyuxin://login?...）或完整面板地址。
	_ = w.Bind("srvImport", func(text string) map[string]interface{} {
		host, entrance := parseBindText(text)
		if host == "" {
			return map[string]interface{}{"ok": false, "msg": "无法识别：需要 hanyuxin://login?... 二维码内容或 http(s) 面板地址"}
		}
		return map[string]interface{}{"ok": true, "host": host, "entrance": entrance}
	})

	// srvOpen 在内置浏览器中打开面板（入口串 /s/<entrance> 写入入口 Cookie）。
	_ = w.Bind("srvOpen", func(id string) string {
		sv := st.get(id)
		if sv == nil {
			return "not found"
		}
		// 保存过账密：注入登录表单自动填充脚本（每个文档创建时执行，按 origin 匹配）
		if sv.Username != "" && sv.Password != "" {
			if u, p, err := sv.credentials(); err == nil {
				w.Init(autoFillScript(sv.Host, u, p))
			}
		}
		st.touchOpen(id)
		setActive(sv.Name)
		w.Navigate(panelURL(sv.Host, sv.Entrance))
		return "ok"
	})

	// srvProbe 异步探测面板可达性（网络调用放 goroutine，避免卡 UI 线程）。
	_ = w.Bind("srvProbe", func(host, entrance string) string {
		host, entrance = normalizePanelInput(strings.TrimSpace(host), strings.TrimSpace(entrance))
		go func() {
			res := probePanel(host, entrance, 8*time.Second)
			b, _ := json.Marshal(res)
			w.Dispatch(func() {
				w.Eval("window.__probeResult && window.__probeResult(" + string(b) + ");")
			})
		}()
		return "started"
	})

	_ = w.Bind("appHome", func() string {
		setActive("")
		w.Navigate(mgrOrigin)
		return "ok"
	})

	// appOpenExternal 在系统默认浏览器打开（仅允许 http/https）。
	_ = w.Bind("appOpenExternal", func(raw string) string {
		u := strings.TrimSpace(raw)
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			return "blocked"
		}
		go shellOpen(u)
		return "ok"
	})

	w.Navigate(mgrOrigin)
	w.Run()
}

// shellOpen 调 ShellExecuteW 用系统默认程序打开链接。
func shellOpen(u string) {
	act, _ := syscall.UTF16PtrFromString("open")
	tgt, _ := syscall.UTF16PtrFromString(u)
	_, _, _ = procShellExecuteW.Call(0, uintptr(unsafe.Pointer(act)),
		uintptr(unsafe.Pointer(tgt)), 0, 0, 1)
}

// homePillScript 悬浮返回按钮：管理页自身隐藏，面板页常驻左下角。
var homePillScript = `(function(){
  if (window.__hxyHomeInit) return; window.__hxyHomeInit = 1;
  var MGR = %q;
  function ensure(){
    if (!document.body) return;
    var old = document.getElementById('__hxy_pill');
    if (location.origin === MGR) { if (old) old.remove(); return; }
    if (old) return;
    var b = document.createElement('div');
    b.id = '__hxy_pill';
    b.textContent = '⌂ 服务器管理';
    b.title = '返回寒语馨面板客户端服务器列表';
    b.style.cssText = 'position:fixed;left:14px;bottom:16px;z-index:2147483000;padding:5px 14px;'
      + 'border-radius:999px;background:rgba(15,23,42,.78);color:#fff;cursor:pointer;'
      + 'font:12px/24px -apple-system,system-ui,Segoe UI,Microsoft YaHei,sans-serif;'
      + 'box-shadow:0 4px 14px rgba(0,0,0,.28);opacity:.72;transition:opacity .15s;';
    b.onmouseenter = function(){ b.style.opacity = '1'; };
    b.onmouseleave = function(){ b.style.opacity = '.72'; };
    b.onclick = function(){ if (window.appHome) window.appHome(); };
    document.body.appendChild(b);
  }
  setInterval(ensure, 1000);
})();`

// autoFillScript 面板登录表单自动填充（web/src/views/Login.vue 的
// autocomplete=username / current-password 选择器；不自动提交，留 TOTP 余地）。
func autoFillScript(origin, user, pass string) string {
	u, _ := json.Marshal(user)
	p, _ := json.Marshal(pass)
	o, _ := json.Marshal(origin)
	return fmt.Sprintf(autoFillTmpl, o, u, p)
}

const autoFillTmpl = `(function(){
  if (location.origin !== %s) return;
  if (window.__hxyAutofill) return; window.__hxyAutofill = 1;
  var USER = %s, PASS = %s, tries = 0;
  function fill(el, v){
    var d = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value');
    d.set.call(el, v);
    el.dispatchEvent(new Event('input', {bubbles: true}));
    el.dispatchEvent(new Event('change', {bubbles: true}));
  }
  var t = setInterval(function(){
    tries++;
    var ui = document.querySelector('input[autocomplete="username"]');
    var pi = document.querySelector('input[autocomplete="current-password"]');
    if (ui && pi) { clearInterval(t); fill(ui, USER); fill(pi, PASS); }
    else if (tries > 40) { clearInterval(t); }
  }, 500);
})();`
