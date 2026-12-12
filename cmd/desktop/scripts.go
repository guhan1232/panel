//go:build windows

// scripts.go —— 注入到 WebView2 每个文档的脚本（集中管理）。
// Bind 桥 shim、悬浮返回按钮、面板免密自动登录、登录表单自动填充、autotest 打点。
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// appendAutolog autotest 日志追加。
func appendAutolog(dataDir, line string) {
	f, err := os.OpenFile(filepath.Join(dataDir, "autotest.log"),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err == nil {
		_, _ = f.WriteString(line)
		_ = f.Close()
	}
}

func timeNow() string { return time.Now().Format("15:04:05.000") }

// bindShimScript 重新包装绑定函数：直接走 chrome.webview.postMessage，
// 绕过只读的 window.external；回调存储沿用 window._rpc（与库协议一致）。
var bindShimScript = `(function(){
	var NAMES = ["%s"];
	var RPC = window._rpc = (window._rpc || {nextSeq: 1});
	NAMES.forEach(function(name){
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

// homePillScript 悬浮返回按钮：壳页面自身隐藏，面板页常驻左下角。
var homePillScript = `(function(){
  if (window.__cluHomeInit) return; window.__cluHomeInit = 1;
  var MGR = %q;
  function ensure(){
    if (!document.body) return;
    var old = document.getElementById('__clu_pill');
    if (location.origin === MGR) { if (old) old.remove(); return; }
    if (old) return;
    var b = document.createElement('div');
    b.id = '__clu_pill';
    b.textContent = '⌂ 服务器管理';
    b.title = '返回云枢面板客户端服务器列表';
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

// autoBindScript 绑定密钥免密自动登录（探测式，v1.0.5 语义）：
//   - 文档创建即探测登录态：GET /api/auth/bind/status
//     code=0 → 已登录，重置重试计数；401 → bind/login（set_cookie:true）→ reload
//   - srvOpen 累积注册的脚本只让「最新 key」生效
//   - sessionStorage 有界重试（10 分钟内最多 3 次）防密钥失效循环刷新
//   - 触发时页面顶部短暂显示「🔑 密钥自动登录中…」
func autoBindScript(origin, key string) string {
	o, _ := json.Marshal(origin)
	k, _ := json.Marshal(key)
	return fmt.Sprintf(autoBindTmpl, o, k)
}

const autoBindTmpl = `(function(){
  if (location.origin !== %s) return;
  var MYKEY = %s;
  var VER = window.__cluCredVersion || 0; /* DATA-13：注册时的凭据版本快照 */
  window.__cluBindKeys = window.__cluBindKeys || [];
  window.__cluBindKeys.push(MYKEY);
  if (window.__cluBindStarted) return;
  window.__cluBindStarted = 1;
  setTimeout(function(){
    if (window.__cluBindKeys[window.__cluBindKeys.length - 1] !== MYKEY) return;
    if (window.__cluCredVersion !== VER) return; /* 已被新凭据注入取代：旧脚本放弃，不再用旧 key 登录 */
    var KEY = MYKEY;
    var STATE = 'hxyBindState';
    function st(){ try { return JSON.parse(sessionStorage.getItem(STATE) || '{"n":0,"t":0}'); } catch(e){ return {n:0,t:0}; } }
    function save(s){ try { sessionStorage.setItem(STATE, JSON.stringify(s)); } catch(e){} }
    function toast(){
      try {
        var d = document.createElement('div');
        d.textContent = '🔑 密钥自动登录中…';
        d.style.cssText = 'position:fixed;top:14px;left:50%%;transform:translateX(-50%%);z-index:2147483000;'
          + 'padding:6px 18px;border-radius:999px;background:rgba(15,23,42,.82);color:#fff;'
          + 'font:13px/26px -apple-system,system-ui,Segoe UI,Microsoft YaHei,sans-serif;';
        document.body && document.body.appendChild(d);
        setTimeout(function(){ d.remove(); }, 4000);
      } catch(e){}
    }
    fetch('/api/auth/bind/status', {credentials:'include'})
      .then(function(r){ return r.json(); })
      .then(function(d){
        if (d && d.code === 0) { save({n:0,t:0}); return; } // 已登录：重置计数
        var s = st();
        if (s.n >= 3 && Date.now() - s.t < 600000) return;  // 防循环：10 分钟最多 3 次
        s.n++; s.t = Date.now(); save(s);
        toast();
        return fetch('/api/auth/bind/login', {
          method: 'POST',
          headers: {'Content-Type': 'application/json'},
          credentials: 'include',
          body: JSON.stringify({
            bind_key: KEY, device_name: 'Windows 客户端', device_model: 'clupanel-desktop',
            set_cookie: true  // 面板端 Set-Cookie：可覆盖残留的旧 HttpOnly 会话 Cookie
          })
        }).then(function(r){ return r.json(); }).then(function(d2){
          if (d2 && d2.code === 0 && d2.data && d2.data.token) {
            // 降级兼容：未升级面板不返回 Set-Cookie 时尝试 JS 写入
            document.cookie = 'wm_session=' + d2.data.token + '; Path=/; Max-Age=2592000; SameSite=Lax';
            location.reload();
          }
        });
      }).catch(function(){});
  }, 0);
})();`

// autoFillScript 面板登录表单自动填充（autocomplete=username/current-password
// 选择器；不自动提交，留 TOTP 余地）。
func autoFillScript(origin, user, pass string) string {
	u, _ := json.Marshal(user)
	p, _ := json.Marshal(pass)
	o, _ := json.Marshal(origin)
	return fmt.Sprintf(autoFillTmpl, o, u, p)
}

const autoFillTmpl = `(function(){
  if (location.origin !== %s) return;
  var VER = window.__cluCredVersion || 0; /* DATA-13：注册时凭据版本快照 */
  if (window.__cluAutofill) return; window.__cluAutofill = 1;
  var USER = %s, PASS = %s, tries = 0;
  function fill(el, v){
    var d = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value');
    d.set.call(el, v);
    el.dispatchEvent(new Event('input', {bubbles: true}));
    el.dispatchEvent(new Event('change', {bubbles: true}));
  }
  var t = setInterval(function(){
    if (window.__cluCredVersion !== VER) { clearInterval(t); return; } /* 已被新凭据注入取代 */
    tries++;
    var ui = document.querySelector('input[autocomplete="username"]');
    var pi = document.querySelector('input[autocomplete="current-password"]');
    if (ui && pi) { clearInterval(t); fill(ui, USER); fill(pi, PASS); }
    else if (tries > 40) { clearInterval(t); }
  }, 500);
})();`

// ---- autotest 打点脚本 ----

// docTraceScript 每文档打点：URL + 是否出现登录表单。
func docTraceScript() string {
	return `(function(){
		setTimeout(function(){
			try {
				var f = !!document.querySelector('input[autocomplete="current-password"]');
				window.__testLog('doc: ' + location.href + ' form=' + f +
					' cookie=' + (document.cookie ? 'yes' : 'no'));
			} catch(e){}
		}, 3000);
	})();`
}

// autoOpenScript 管理页自动 srvOpen（sessionStorage 哨兵防每文档重复触发导航）。
func autoOpenScript(mgrOrigin, openID string) string {
	return `(function(){
		if (location.origin !== ` + strconvQuote(mgrOrigin) + `) return;
		if (sessionStorage.getItem('hxyAutoOpened') === '1') return;
		sessionStorage.setItem('hxyAutoOpened', '1');
		setTimeout(function(){
			window.__testLog('autotest srvOpen(' + ` + strconvQuote(openID) + ` + ')');
			if (typeof srvOpen === 'function') srvOpen(` + strconvQuote(openID) + `);
			else window.__testLog('FATAL: srvOpen undefined');
		}, 1500);
	})();`
}

// importProbeScript autotest：验证 srvImport 解析与探针回调。
func importProbeScript() string {
	return `(function(){
		function L(m){ try{ fetch('/__autotest?m=' + encodeURIComponent(String(m))); }catch(e){} }
		window.__probeResult = function(r){ L('probe result: ' + JSON.stringify(r)); };
		var S = "clupanel://bind?v=1&host=https%3A%2F%2Fpanel.example.com&entrance=0cc665838&key=abc&name=%E4%BA%91%E6%9E%A2%E9%9D%A2%E6%9D%BF";
		setTimeout(function(){
			if (typeof srvImport === 'function') {
				srvImport(S).then(function(r){ L('import resolve: ' + JSON.stringify(r)); },
					function(e){ L('import reject: ' + e); });
			}
			if (typeof srvProbe === 'function') { srvProbe('http://127.0.0.1:9', 'x'); }
		}, 1500);
	})();`
}

// strconvQuote JSON 字符串字面量（带引号）。
func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
