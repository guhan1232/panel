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
			t.Cleanup(func() { dbh, runFirewall = oldDB, oldRunner })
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
