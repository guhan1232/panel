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
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
)

//go:embed manager.html
var managerHTML []byte

const appVersion = "1.0.4"

// clearPasswordMark srvSave 的清除密码哨兵值。
const clearPasswordMark = "\x00clear"

func main() {
	dataDir := dataDir()
	mustMkdir(dataDir)

	// 面板默认自签 10 年证书：放行证书错误（仅本进程生效，不影响系统浏览器）
	os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--ignore-certificate-errors")

	st := loadStore(dataDir)
	autotest := hasFlag("--autotest")

	// 本地管理页：仅监听 127.0.0.1 随机端口，页面由 go:embed 内嵌
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(managerHTML)
	})
	autologPath := filepath.Join(dataDir, "autotest.log")
	mux.HandleFunc("/__autotest", func(w http.ResponseWriter, r *http.Request) {
		if autotest {
			f, err := os.OpenFile(autologPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if err == nil {
				fmt.Fprintf(f, "%s %s\n", time.Now().Format("15:04:05.000"), r.URL.Query().Get("m"))
				f.Close()
			}
		}
		w.WriteHeader(http.StatusNoContent)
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

	// srvSave 新增/更新面板。password/bindKey 语义：新增时原样保存；更新时
	// 空串=保持不变，clearPasswordMark=清除，其余=替换。
	_ = w.Bind("srvSave", func(id, name, host, entrance, username, password, bindKey string, clear bool) map[string]interface{} {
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
		case clear:
			sv.setPassword("")
			sv.setBindKey("")
		case password != "":
			if err := sv.setPassword(password); err != nil {
				return map[string]interface{}{"ok": false, "msg": "凭据加密保存失败：" + err.Error()}
			}
		}
		switch {
		case clear:
			// 上面已清
		case bindKey != "":
			if err := sv.setBindKey(bindKey); err != nil {
				return map[string]interface{}{"ok": false, "msg": "绑定密钥加密保存失败：" + err.Error()}
			}
		}
		st.save()
		return map[string]interface{}{"ok": true, "id": sv.ID}
	})

	_ = w.Bind("srvDelete", func(id string) bool { return st.remove(id) })

	// srvImport 解析「绑定 APP」/扫码登录二维码内容（hanyuxin://bind|login?...）或完整面板地址。
	_ = w.Bind("srvImport", func(text string) map[string]interface{} {
		host, entrance, key := parseBindText(text)
		if host == "" {
			return map[string]interface{}{"ok": false, "msg": "无法识别：需要 hanyuxin:// 二维码内容或 http(s) 面板地址"}
		}
		return map[string]interface{}{"ok": true, "host": host, "entrance": entrance, "name": bindName(text), "key": key}
	})

	// srvOpen 在内置浏览器中打开面板（入口串 /s/<entrance> 写入入口 Cookie）。
	_ = w.Bind("srvOpen", func(id string) string {
		sv := st.get(id)
		if sv == nil {
			return "not found"
		}
		// 绑定密钥自动登录：登录页出现时用 key 调 /api/auth/bind/login 换
		// 30 天会话并写入 wm_session Cookie，免账号密码。
		if key, err := sv.bindCredentials(); err == nil && key != "" {
			w.Init(autoBindScript(sv.Host, key))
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

	// --autotest：无头冒烟诊断（CI/排查用）。结果写入数据目录 autotest.log：
	// fetch 通道（不依赖绑定桥）+ 绑定桥双通道，定位桥断在哪一层。
	if autotest {
		_ = w.Bind("__testLog", func(msg string) string {
			f, err := os.OpenFile(autologPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if err == nil {
				fmt.Fprintf(f, "%s [BIND] %s\n", time.Now().Format("15:04:05.000"), msg)
				f.Close()
			}
			return "ok"
		})
		w.Init(`(function(){
			function L(m){ try{ fetch('/__autotest?m=' + encodeURIComponent(String(m))); }catch(e){} }
			L('script start external=' + typeof window.external +
				' chrome=' + typeof window.chrome +
				' webview=' + (window.chrome && typeof window.chrome.webview) +
				' testLog=' + typeof window.__testLog +
				' srvImport=' + typeof window.srvImport);
			window.__probeResult = function(r){ L('probe result: ' + JSON.stringify(r)); };
			var S = "hanyuxin://bind?v=1&host=https%3A%2F%2Fpanel.hanyuxin.cn&entrance=0cc665838&key=abc&name=%E5%AF%92%E8%AF%AD%E9%A6%A8";
			setTimeout(function(){
				L('timeout fired');
				try {
					window.chrome.webview.postMessage(JSON.stringify({id: 9001, method: '__testLog', params: ['raw postMessage ok']}));
					L('raw postMessage sent');
				} catch (e) { L('raw postMessage err: ' + e); }
				if (typeof window.__testLog === 'function') {
					try { window.__testLog('direct testLog called'); } catch (e) { L('testLog threw: ' + e); }
				}
				if (typeof srvImport === 'function') {
					srvImport(S).then(function(r){ L('import resolve: ' + JSON.stringify(r)); },
						function(e){ L('import reject: ' + e); });
				} else { L('srvImport still undefined'); }
				if (typeof srvProbe === 'function') { srvProbe('http://127.0.0.1:9', 'x'); }
			}, 1500);
		})()`)
	}

	// 兼容性修复：新版 WebView2 运行时中 window.external 是只读宿主对象，
	// jchv/go-webview2 的 Bind stub（window.external.invoke 赋值）会静默失效，
	// 导致所有绑定调用抛 TypeError（表面现象：管理页按钮「没反应」）。
	// 这里重新包装绑定函数，直接走 window.chrome.webview.postMessage，
	// _rpc 序号/JSON 协议与库默认实现完全一致，Go 侧无感。
	w.Init(fmt.Sprintf(bindShimScript, strings.Join(boundNames, `","`)))

	w.Navigate(mgrOrigin)
	w.Run()
}

func hasFlag(name string) bool {
	for _, a := range os.Args[1:] {
		if a == name {
			return true
		}
	}
	return false
}

// shellOpen 调 ShellExecuteW 用系统默认程序打开链接。
func shellOpen(u string) {
	act, _ := syscall.UTF16PtrFromString("open")
	tgt, _ := syscall.UTF16PtrFromString(u)
	_, _, _ = procShellExecuteW.Call(0, uintptr(unsafe.Pointer(act)),
		uintptr(unsafe.Pointer(tgt)), 0, 0, 1)
}

// boundNames 全部 JS 绑定名（供 bindShimScript 重新包装）。
var boundNames = []string{
	"appInfo", "srvList", "srvSave", "srvDelete", "srvImport",
	"srvOpen", "srvProbe", "appHome", "appOpenExternal",
}

// bindShimScript 重新包装绑定函数：直接走 chrome.webview.postMessage，
// 绕过只读的 window.external；回调存储沿用 window._rpc（与库协议一致）。
var bindShimScript = `(function(){
	var NAMES = ["%s"];
	var RPC = window._rpc = (window._rpc || {nextSeq: 1});
	NAMES.forEach(function(name){
		if (typeof window[name] !== 'function') return;
		window[name] = function(){
			var seq = RPC.nextSeq++;
			var promise = new Promise(function(resolve, reject){
				RPC[seq] = { resolve: resolve, reject: reject };
			});
			window.chrome.webview.postMessage(JSON.stringify({
				id: seq, method: name, params: Array.prototype.slice.call(arguments),
			}));
			return promise;
		};
	});
})();`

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

// autoBindScript 绑定密钥免密自动登录：
//   - 仅在面板 origin 且出现登录表单（未登录）时触发
//   - fetch /api/auth/bind/login（入口 Cookie 由浏览器自动携带）换 token
//   - token 写入 wm_session Cookie（服务端只校验值）后刷新
//   - sessionStorage 哨兵防重试循环；失败则停留在登录页走账密登录
//
// 注意：bind/login 会顶替面板已绑定的 APP 设备会话（一对一绑定设计）。
func autoBindScript(origin, key string) string {
	o, _ := json.Marshal(origin)
	k, _ := json.Marshal(key)
	return fmt.Sprintf(autoBindTmpl, o, k)
}

const autoBindTmpl = `(function(){
  if (location.origin !== %s) return;
  if (window.__hxyBindInit) return; window.__hxyBindInit = 1;
  var KEY = %s, tries = 0;
  var t = setInterval(function(){
    tries++;
    var pi = document.querySelector('input[autocomplete="current-password"]');
    if (!pi) { // 已登录或非登录页：无需绑定登录
      if (tries > 60) clearInterval(t);
      return;
    }
    clearInterval(t);
    if (sessionStorage.getItem('hxyBindTried') === '1') return;
    sessionStorage.setItem('hxyBindTried', '1');
    fetch('/api/auth/bind/login', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      credentials: 'include',
      body: JSON.stringify({
        bind_key: KEY, device_name: 'Windows 客户端', device_model: 'hanyuxin-desktop',
        set_cookie: true   // 面板端直接 Set-Cookie：可覆盖残留的旧 HttpOnly 会话 Cookie
      })
    }).then(function(r){ return r.json(); }).then(function(d){
      if (d && d.code === 0 && d.data && d.data.token) {
        // 降级兼容：未升级的面板不会 Set-Cookie，尝试 JS 写入
        // （无残留 HttpOnly Cookie 时有效）
        document.cookie = 'wm_session=' + d.data.token + '; Path=/; Max-Age=2592000; SameSite=Lax';
        location.reload();
      }
    }).catch(function(){});
  }, 600);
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
