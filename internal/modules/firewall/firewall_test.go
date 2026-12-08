package firewall

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestFirewalldRejectsOutboundBeforeCommands(t *testing.T) {
	old := runFirewall
	t.Cleanup(func() { runFirewall = old })
	calls := 0
	runFirewall = func(string, time.Duration, string, ...string) (string, int, error) { calls++; return "", 0, nil }
	for _, action := range []string{"accept", "deny"} {
		for _, source := range []string{"", "192.0.2.1", "2001:db8::/32"} {
			r := &FirewallRule{Protocol: "tcp", Ports: "80,443,1000-1010", Source: source, Action: action, Direction: "out"}
			args, rm, err := firewalldRuleArgs(r, "80")
			if err == nil || len(args) != 0 || len(rm) != 0 {
				t.Fatalf("generated inbound arguments for out: %v %v %v", args, rm, err)
			}
			cmds, err := applyRule(r, "firewalld")
			if err == nil || !strings.Contains(err.Error(), "out") || len(cmds) != 0 {
				t.Fatalf("apply: %v %v", cmds, err)
			}
		}
	}
	if calls != 0 {
		t.Fatalf("outbound rejection executed %d commands", calls)
	}
}

func TestSupportedFirewallDirections(t *testing.T) {
	old := runFirewall
	t.Cleanup(func() { runFirewall = old })
	var calls [][]string
	runFirewall = func(_ string, _ time.Duration, name string, args ...string) (string, int, error) {
		calls = append(calls, append([]string{name}, args...))
		return "", 0, nil
	}
	r := &FirewallRule{Protocol: "tcp", Ports: "443", Action: "deny", Direction: "out"}
	if _, err := applyRule(r, "ufw"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, [][]string{{"ufw", "deny", "out", "443/tcp"}}) {
		t.Fatalf("ufw out: %v", calls)
	}
	calls = nil
	r.Direction, r.Action = "in", "accept"
	if _, err := applyRule(r, "firewalld"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"firewall-cmd", "--permanent", "--add-port=443/tcp"}, {"firewall-cmd", "--reload"}}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("firewalld in: %v", calls)
	}
}

func TestFirewalldHandlersPreflightOutbound(t *testing.T) {
	for _, operation := range []string{"add", "import", "sync", "delete"} {
		t.Run(operation, func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			sqlDB.SetMaxOpenConns(1)
			t.Cleanup(func() { _ = sqlDB.Close() })
			if err := db.AutoMigrate(&FirewallRule{}); err != nil {
				t.Fatal(err)
			}
			oldDB, oldRunner := dbh, runFirewall
			dbh = db
			t.Cleanup(func() { dbh, runFirewall = oldDB, oldRunner; resetDetect() })
			writes := 0
			runFirewall = func(_ string, _ time.Duration, name string, args ...string) (string, int, error) {
				if reflect.DeepEqual(args, []string{"--version"}) {
					if name == "ufw" {
						return "", 1, fmt.Errorf("not installed")
					}
					return "1.0", 0, nil
				}
				writes++
				return "", 0, nil
			}
			router := gin.New()
			method, path, body := http.MethodPost, "/rule", `{"protocol":"tcp","ports":"443","action":"deny","direction":"out"}`
			var before int64
			switch operation {
			case "add":
				router.POST(path, addRule)
			case "import":
				path = "/import"
				body = `{"rules":[{"protocol":"tcp","ports":"80","action":"accept","direction":"in"},{"protocol":"tcp","ports":"443","action":"deny","direction":" OUT "}]}`
				router.POST(path, importRules)
			case "sync", "delete":
				rows := []FirewallRule{{Protocol: "tcp", Ports: "80", Direction: "in", Action: "accept"}, {Protocol: "tcp", Ports: "443", Direction: "out", Action: "deny"}}
				if err := db.Create(&rows).Error; err != nil {
					t.Fatal(err)
				}
				before = 2
				if operation == "sync" {
					path = "/sync"
					router.POST(path, syncRules)
				} else {
					method, path = http.MethodDelete, fmt.Sprintf("/rule/%d", rows[1].ID)
					router.DELETE("/rule/:id", delRule)
				}
			}
			w := httptest.NewRecorder()
			req := httptest.NewRequest(method, path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(w, req)
			var response struct {
				Code int    `json:"code"`
				Msg  string `json:"msg"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if w.Code != http.StatusOK || response.Code != 400 || !strings.Contains(response.Msg, "out") {
				t.Fatalf("response: %d %s", w.Code, w.Body.String())
			}
			if writes != 0 {
				t.Fatalf("preflight executed %d rule commands", writes)
			}
			var after int64
			db.Model(&FirewallRule{}).Count(&after)
			if after != before {
				t.Fatalf("database changed: before=%d after=%d", before, after)
			}
		})
	}
}

// B2：来源地址严格解析——带斜杠的畸形输入一律拒绝。
func TestValidateSource(t *testing.T) {
	valid := []string{"", "10.0.0.1", "192.168.1.0/24", "::1", "fe80::/10"}
	for _, s := range valid {
		if err := validateSource(s); err != nil {
			t.Fatalf("合法来源 %q 不应报错: %v", s, err)
		}
	}
	invalid := []string{
		"a/b",                  // 注入 payload（斜杠 + 非 CIDR）
		"1.2.3.4/99/;reboot",   // 命令注入
		"'; firewall-cmd x'",   // 引号闭合注入
		"1.2.3.4/",             // 残缺 CIDR
		"999.1.1.1",            // 非法 IP
		"10.0.0.0/33",          // 非法掩码
		"10.0.0.1  ; rm -rf /", // 空格注入
	}
	for _, s := range invalid {
		if err := validateSource(s); err == nil {
			t.Fatalf("非法来源 %q 应被拒绝", s)
		}
	}
}

// firewalld 参数数组不包含 shell 引号拼接痕迹（防注入回归）。
func TestFirewalldRuleArgsNoShell(t *testing.T) {
	r := &FirewallRule{Protocol: "tcp", Ports: "80", Source: "10.0.0.0/8", Action: "accept", Direction: "in"}
	args, rm, err := firewalldRuleArgs(r, "80")
	if err != nil || len(args) == 0 || len(rm) == 0 {
		t.Fatal("应生成添加与删除参数")
	}
	for _, a := range append(args, rm...) {
		if containsAny(a, "\"", "'", ";", "`") {
			t.Fatalf("参数不应包含 shell 元字符: %q", a)
		}
	}
}

func containsAny(s string, chars ...string) bool {
	for _, c := range chars {
		if stringContains(s, c) {
			return true
		}
	}
	return false
}

func stringContains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// detect 探测结果应缓存：重复调用不再执行 --version 探测命令；resetDetect 后重新探测。
func TestDetectCacheAndReset(t *testing.T) {
	oldRunner := runFirewall
	t.Cleanup(func() { runFirewall = oldRunner; resetDetect() })
	resetDetect()
	probes := 0
	runFirewall = func(_ string, _ time.Duration, name string, args ...string) (string, int, error) {
		if strings.Join(args, " ") == "--version" {
			probes++
			if name == "ufw" {
				return "ufw 0.36", 0, nil
			}
		}
		return "", 0, nil
	}
	for i := 0; i < 3; i++ {
		tool, err := detect()
		if err != nil || tool != "ufw" {
			t.Fatalf("detect %d: %s %v", i, tool, err)
		}
	}
	if probes != 1 {
		t.Fatalf("缓存未生效：探测命令执行了 %d 次", probes)
	}
	resetDetect()
	if _, err := detect(); err != nil {
		t.Fatal(err)
	}
	if probes != 2 {
		t.Fatalf("resetDetect 未清除缓存：探测命令执行了 %d 次", probes)
	}
}

// 双工具都探测失败时，错误结果同样缓存，避免每次操作都白跑两条探测命令。
func TestDetectCacheCachesFailure(t *testing.T) {
	oldRunner := runFirewall
	t.Cleanup(func() { runFirewall = oldRunner; resetDetect() })
	resetDetect()
	probes := 0
	runFirewall = func(_ string, _ time.Duration, name string, args ...string) (string, int, error) {
		if strings.Join(args, " ") == "--version" {
			probes++
		}
		return "", 1, fmt.Errorf("not installed")
	}
	for i := 0; i < 3; i++ {
		tool, err := detect()
		if err == nil || tool != "" || !strings.Contains(err.Error(), "未检测到") {
			t.Fatalf("detect %d: %s %v", i, tool, err)
		}
	}
	if probes != 2 {
		t.Fatalf("失败结果未缓存：探测命令执行了 %d 次（期望 2：ufw+firewall-cmd 各一次）", probes)
	}
}

// firewalld 开关启用：防自锁端口须一次性批量放行（一条 --permanent 多 --add-port）+ 单次 reload，
// 不再逐端口串行起进程。
func TestSwitchFwFirewalldBatchAllow(t *testing.T) {
	oldRunner, oldPanel := runFirewall, panelListen
	t.Cleanup(func() { runFirewall, panelListen = oldRunner, oldPanel; resetDetect() })
	panelListen = ":27958"
	resetDetect()
	var calls [][]string
	runFirewall = func(_ string, _ time.Duration, name string, args ...string) (string, int, error) {
		joined := strings.Join(args, " ")
		switch {
		case name == "ufw" && joined == "--version":
			return "", 1, fmt.Errorf("not installed")
		case name == "firewall-cmd" && joined == "--version":
			return "firewalld 1.2", 0, nil
		case name == "sh" && (strings.Contains(joined, "ss -tlnp") || strings.Contains(joined, "sshd_config")):
			return "", 0, nil // 探测不到 SSH 端口 → 回退 22
		}
		calls = append(calls, append([]string{name}, args...))
		return "", 0, nil
	}
	router := gin.New()
	router.POST("/switch", switchFw)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/switch", strings.NewReader(`{"enabled":true}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	var resp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || resp.Code != 0 {
		t.Fatalf("启用失败: %d %s", w.Code, w.Body.String())
	}
	want := [][]string{
		{"sh", "-c", "systemctl enable --now firewalld"},
		{"firewall-cmd", "--permanent", "--add-port=22/tcp", "--add-port=27958/tcp"},
		{"firewall-cmd", "--reload"},
	}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("调用序列不符（应为批量放行）:\n got: %v\nwant: %v", calls, want)
	}
}
// OBS-11：ufw 放行失败必须中止启用——enable 不得出现在命令序列中。
func TestSwitchFwUfwAllowFailAbortsEnable(t *testing.T) {
	oldRunner, oldPanel := runFirewall, panelListen
	t.Cleanup(func() { runFirewall, panelListen = oldRunner, oldPanel; resetDetect() })
	panelListen = ":27958"
	resetDetect()
	runFirewall = func(_ string, _ time.Duration, name string, args ...string) (string, int, error) {
		joined := strings.Join(args, " ")
		switch {
		case name == "firewall-cmd" && joined == "--version":
			return "", 1, fmt.Errorf("not installed")
		case name == "ufw" && joined == "--version":
			return "ufw 0.36", 0, nil
		case name == "sh" && (strings.Contains(joined, "ss -tlnp") || strings.Contains(joined, "sshd_config")):
			return "", 0, nil // SSH 端口探测回退 22
		case name == "ufw" && joined == "allow 22/tcp":
			return "error: bad rule", 1, nil // 防自锁放行失败
		}
		t.Errorf("放行失败后不应继续执行: %s %s", name, joined)
		return "", 0, nil
	}
	router := gin.New()
	router.POST("/switch", switchFw)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/switch", strings.NewReader(`{"enabled":true}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	var resp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Code == 0 {
		t.Fatalf("放行失败必须报错而非启用成功: %s", w.Body.String())
	}
	if !strings.Contains(resp.Msg, "自锁") {
		t.Fatalf("错误信息应说明防自锁中止原因: %q", resp.Msg)
	}
}

// OBS-11：firewalld 批量放行失败必须回滚停用（disable），reload 不再执行。
func TestSwitchFwFirewalldAllowFailRollsBack(t *testing.T) {
	oldRunner, oldPanel := runFirewall, panelListen
	t.Cleanup(func() { runFirewall, panelListen = oldRunner, oldPanel; resetDetect() })
	panelListen = ":27958"
	resetDetect()
	rolledBack := false
	runFirewall = func(_ string, _ time.Duration, name string, args ...string) (string, int, error) {
		joined := strings.Join(args, " ")
		switch {
		case name == "ufw" && joined == "--version":
			return "", 1, fmt.Errorf("not installed")
		case name == "firewall-cmd" && joined == "--version":
			return "firewalld 1.2", 0, nil
		case name == "sh" && strings.Contains(joined, "systemctl enable --now firewalld"):
			return "", 0, nil
		case name == "sh" && strings.Contains(joined, "disable --now firewalld"):
			rolledBack = true
			return "", 0, nil
		case name == "sh" && (strings.Contains(joined, "ss -tlnp") || strings.Contains(joined, "sshd_config")):
			return "", 0, nil
		case name == "firewall-cmd" && strings.Contains(joined, "--add-port"):
			return "", 1, nil // 批量放行失败
		case name == "firewall-cmd" && joined == "--reload":
			t.Fatal("放行失败后不得执行 reload")
			return "", 0, nil
		}
		return "", 0, nil
	}
	router := gin.New()
	router.POST("/switch", switchFw)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/switch", strings.NewReader(`{"enabled":true}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	var resp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Code == 0 {
		t.Fatalf("放行失败必须报错: %s", w.Body.String())
	}
	if !rolledBack {
		t.Fatal("放行失败后未执行 firewalld 回滚停用")
	}
}
