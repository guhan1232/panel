package website

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
)

// TestGenConfRealIP 纯函数：RealIPHeader/RealIPFrom 决定 realip 指令块的输出。
func TestGenConfRealIP(t *testing.T) {
	// 1) header + 空网段：默认信任所有来源（IPv4+IPv6）+ recursive on
	base := Site{Name: "s", Type: "static", Root: "/www/wwwroot/s", Domains: "a.com", RealIPHeader: "X-Forwarded-For"}
	conf := genConf(&base)
	for _, want := range []string{
		"set_real_ip_from 0.0.0.0/0;",
		"set_real_ip_from ::/0;",
		"real_ip_header X-Forwarded-For;",
		"real_ip_recursive on;",
	} {
		if !strings.Contains(conf, want) {
			t.Fatalf("realip conf 缺 %q:\n%s", want, conf)
		}
	}
	if !strings.Contains(conf, "    real_ip_header") {
		t.Fatalf("realip 指令应位于 server 块内（4 空格缩进）:\n%s", conf)
	}

	// 2) 自定义信任网段：逐项输出，且不再输出默认全信任段
	withFrom := base
	withFrom.RealIPFrom = "10.0.0.0/8, 192.168.1.1"
	conf = genConf(&withFrom)
	if !strings.Contains(conf, "set_real_ip_from 10.0.0.0/8;") || !strings.Contains(conf, "set_real_ip_from 192.168.1.1;") {
		t.Fatalf("自定义信任网段未输出:\n%s", conf)
	}
	if strings.Contains(conf, "0.0.0.0/0") {
		t.Fatalf("已配置信任网段时不应输出默认全信任段:\n%s", conf)
	}

	// 3) header 为空 = 功能关闭：配置了网段也不输出任何 realip 指令
	off := withFrom
	off.RealIPHeader = ""
	conf = genConf(&off)
	if strings.Contains(conf, "real_ip") || strings.Contains(conf, "set_real_ip_from") {
		t.Fatalf("header 为空时不应输出 realip 指令:\n%s", conf)
	}

	// 4) proxy 类型同样生效（server 级 realip 先于 location 求值，透传给上游的 IP 为真实值）
	proxy := Site{Name: "p", Type: "proxy", Upstream: "http://127.0.0.1:8080", Domains: "p.com", RealIPHeader: "CF-Connecting-IP"}
	if conf := genConf(&proxy); !strings.Contains(conf, "real_ip_header CF-Connecting-IP;") {
		t.Fatalf("proxy 站点 conf 未注入 realip:\n%s", conf)
	}
}

// TestRealIPValidate validate 校验：header 名 token 白名单 + 信任网段逐项 IP/CIDR。
func TestRealIPValidate(t *testing.T) {
	// static 分支只做 filepath.IsAbs 校验；Windows 下 /www/... 非绝对路径，按平台取根目录
	root := "/www/wwwroot/s1t"
	if runtime.GOOS == "windows" {
		root = `C:\www\wwwroot\s1t`
	}
	valid := Site{Name: "s1t", Type: "static", Root: root, Domains: "a.com"}
	if err := (&Module{}).validate(&valid); err != nil {
		t.Fatalf("基线站点应通过校验: %v", err)
	}
	// 非法 header（拒绝类：空格 / 非字母开头 / 特殊字符）
	for _, header := range []string{"X Forwarded", "9AB-Header", "X-Forwarded$", "-XFF", "头-Name"} {
		s := valid
		s.RealIPHeader = header
		if err := (&Module{}).validate(&s); err == nil {
			t.Fatalf("header %q 应被拒绝", header)
		}
	}
	// 合法 header（大小写、下划线）
	for _, header := range []string{"X-Forwarded-For", "cf-connecting-ip", "X_Real_IP"} {
		s := valid
		s.RealIPHeader = header
		if err := (&Module{}).validate(&s); err != nil {
			t.Fatalf("header %q 应通过: %v", header, err)
		}
	}
	// 非法网段（拒绝类：掩码溢出 / 非 IP / 域名 / 多斜杠）
	s := valid
	s.RealIPHeader = "X-Forwarded-For"
	for _, from := range []string{"10.0.0.0/99", "10.0.0", "example.com", "10.0.0.0/8/16", "2400:cb00::/129"} {
		s.RealIPFrom = from
		if err := (&Module{}).validate(&s); err == nil {
			t.Fatalf("网段 %q 应被拒绝", from)
		}
	}
	// 合法网段（CIDR、IPv6 CIDR、裸 IPv4/IPv6、多段混合分隔）
	for _, from := range []string{"173.245.48.0/20", "2400:cb00::/32", "1.2.3.4", "::1", "10.0.0.0/8 192.168.1.1,2400:cb00::/32"} {
		s.RealIPFrom = from
		if err := (&Module{}).validate(&s); err != nil {
			t.Fatalf("网段 %q 应通过: %v", from, err)
		}
	}
	// 空网段 + header：合法（genConf 落到默认全信任段）
	s.RealIPFrom = ""
	if err := (&Module{}).validate(&s); err != nil {
		t.Fatalf("空网段应通过: %v", err)
	}
}

// TestRealIPSetHandler 独立端点：设置→DB+conf 持久化；清空→关闭；非法输入拒绝且无副作用。
func TestRealIPSetHandler(t *testing.T) {
	f := newSiteFixture(t, true)
	f.router.POST("/sites/:id/realip", f.m.realipSet)

	post := func(header, from string) *httptest.ResponseRecorder {
		data, _ := json.Marshal(map[string]string{"header": header, "from": from})
		req := httptest.NewRequest("POST", fmt.Sprintf("/sites/%d/realip", f.old.ID), strings.NewReader(string(data)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, req)
		return w
	}
	// 1) 设置 header + 网段：响应、DB、conf 文件、reload 运行态四处一致
	w := post("X-Forwarded-For", "10.0.0.0/8")
	if !siteResponseOK(w) {
		t.Fatalf("设置失败: %s", w.Body.String())
	}
	var row Site
	if err := f.m.db.First(&row, f.old.ID).Error; err != nil {
		t.Fatal(err)
	}
	if row.RealIPHeader != "X-Forwarded-For" || row.RealIPFrom != "10.0.0.0/8" {
		t.Fatalf("DB 未持久化: %+v", row)
	}
	conf, err := os.ReadFile(f.active)
	if err != nil || !strings.Contains(string(conf), "real_ip_header X-Forwarded-For;") ||
		!strings.Contains(string(conf), "set_real_ip_from 10.0.0.0/8;") {
		t.Fatalf("conf 未注入 realip: %s, %v", conf, err)
	}
	if !strings.Contains(f.running, "real_ip_recursive on;") {
		t.Fatalf("reload 后运行态 conf 缺 recursive:\n%s", f.running)
	}

	// 2) header 清空 = 关闭：DB 与 conf 均回到无 realip 状态
	w = post("", "")
	if !siteResponseOK(w) {
		t.Fatalf("关闭失败: %s", w.Body.String())
	}
	if err := f.m.db.First(&row, f.old.ID).Error; err != nil {
		t.Fatal(err)
	}
	if row.RealIPHeader != "" || row.RealIPFrom != "" {
		t.Fatalf("关闭后 DB 应清空: %+v", row)
	}
	conf, err = os.ReadFile(f.active)
	if err != nil || strings.Contains(string(conf), "real_ip") {
		t.Fatalf("关闭后 conf 仍有 realip 指令: %s, %v", conf, err)
	}

	// 3) 非法 header：业务 code 400（HTTP 200 + code!=0 契约）且 DB/conf 不变
	w = post("bad header!", "10.0.0.0/8")
	var errBody struct {
		Code int `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &errBody)
	if w.Code != 200 || errBody.Code != 400 {
		t.Fatalf("非法 header 应返回 code 400: http=%d body=%s", w.Code, w.Body.String())
	}
	if err := f.m.db.First(&row, f.old.ID).Error; err != nil {
		t.Fatal(err)
	}
	if row.RealIPHeader != "" || row.RealIPFrom != "" {
		t.Fatalf("非法输入不应改动 DB: %+v", row)
	}
	conf, err = os.ReadFile(f.active)
	if err != nil || strings.Contains(string(conf), "real_ip") {
		t.Fatalf("非法输入不应改动 conf: %s, %v", conf, err)
	}
}
