package firewall

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// writeDMI 在临时 DMI 目录写入属性文件（空值不写，模拟属性缺失）。
func writeDMI(t *testing.T, attrs map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, value := range attrs {
		if value == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// detectCloud 云厂商 DMI 识别表：华为云 chassis_asset_tag=HUAWEICLOUD 是区分
// OpenStack 系云（华为云 sys_vendor 即 OpenStack Foundation）的关键标记；
// 每家用真实镜像的 DMI 取值，物理机/无 DMI 环境应返回空串。
func TestDetectCloudDMI(t *testing.T) {
	old := dmiDir
	t.Cleanup(func() { dmiDir = old })
	cases := []struct {
		name  string
		attrs map[string]string
		want  string
	}{
		{"华为云-asset标记", map[string]string{"sys_vendor": "OpenStack Foundation", "product_name": "OpenStack Compute", "chassis_asset_tag": "HUAWEICLOUD"}, "华为云"},
		{"华为云-鲲鹏母版", map[string]string{"sys_vendor": "Huawei", "product_name": "TaiShan 200"}, "华为云"},
		{"阿里云", map[string]string{"sys_vendor": "Alibaba Cloud", "product_name": "Alibaba Cloud ECS"}, "阿里云"},
		{"腾讯云", map[string]string{"sys_vendor": "Tencent Cloud", "product_name": "CVM"}, "腾讯云"},
		{"AWS", map[string]string{"sys_vendor": "Amazon EC2", "product_name": "t3.micro"}, "AWS"},
		{"Azure", map[string]string{"sys_vendor": "Microsoft Corporation", "product_name": "Virtual Machine"}, "微软 Azure"},
		{"谷歌云", map[string]string{"sys_vendor": "Google", "product_name": "Google Compute Engine"}, "谷歌云"},
		{"甲骨文云", map[string]string{"sys_vendor": "Oracle Cloud", "product_name": "BM.Standard"}, "甲骨文云"},
		{"百度智能云", map[string]string{"sys_vendor": "Baidu Cloud Computing"}, "百度智能云"},
		{"OpenStack系云(非华为)", map[string]string{"sys_vendor": "OpenStack Foundation", "product_name": "OpenStack Compute"}, "OpenStack 系云"},
		{"物理机", map[string]string{"sys_vendor": "ASUSTeK COMPUTER INC.", "product_name": "ProArt X670E"}, ""},
		{"Windows桌面版无DMI", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dmiDir = writeDMI(t, tc.attrs)
			if got := detectCloud(); got != tc.want {
				t.Fatalf("detectCloud() = %q, want %q", got, tc.want)
			}
		})
	}
}

// detectNative 探测替身表：nftables 优先（iptables-nft 共享规则表，避免重复
// 报告），nftables 无规则时 iptables 有 -A 规则行兜底；两者皆空返回未检测到。
func TestDetectNative(t *testing.T) {
	old := runFirewall
	t.Cleanup(func() { runFirewall = old; resetNative() })
	cases := []struct {
		name     string
		nftOut   string
		nftErr   bool
		iptOut   string
		wantTool string
		wantOn   bool
	}{
		{"nftables有规则", "table inet filter {\nchain input {\n}\n}\n", false, "", "nftables", true},
		{"nft空表-iptables有规则", "", false, "-P INPUT ACCEPT\n-A INPUT -p tcp --dport 22 -j ACCEPT", "iptables", true},
		{"nft不可用-iptables有规则", "", true, "-A FORWARD -j DOCKER", "iptables", true},
		{"iptables默认DROP策略", "", false, "-P INPUT DROP\n-P FORWARD ACCEPT\n-P OUTPUT ACCEPT", "iptables", true},
		{"两者皆无规则", "", false, "-P INPUT ACCEPT\n-P FORWARD ACCEPT", "", false},
		{"命令全部失败", "", true, "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetNative()
			// 替身按命令内容分派（probeNative 用 sh -c 包 nft/iptables 命令）
			runFirewall = func(_ string, _ time.Duration, name string, args ...string) (string, int, error) {
				joined := strings.Join(args, " ")
				switch {
				case name == "sh" && strings.Contains(joined, "nft list ruleset"):
					if tc.nftErr {
						return "", 127, fmt.Errorf("nft: not found")
					}
					return tc.nftOut, 0, nil
				case name == "sh" && strings.Contains(joined, "iptables -S"):
					return tc.iptOut, 0, nil
				}
				return "", 0, nil
			}
			tool, on := detectNative()
			if tool != tc.wantTool || on != tc.wantOn {
				t.Fatalf("detectNative() = (%q, %v), want (%q, %v)", tool, on, tc.wantTool, tc.wantOn)
			}
		})
	}
}

// detectNative 结果缓存：重复调用不再执行探测命令，resetNative 后重新探测。
func TestDetectNativeCache(t *testing.T) {
	old := runFirewall
	t.Cleanup(func() { runFirewall = old; resetNative() })
	resetNative()
	probes := 0
	runFirewall = func(_ string, _ time.Duration, name string, args ...string) (string, int, error) {
		joined := strings.Join(args, " ")
		if name == "sh" && strings.Contains(joined, "nft list ruleset") {
			probes++
			return "table inet filter {\n}\n", 0, nil
		}
		return "", 0, nil
	}
	for i := 0; i < 3; i++ {
		if tool, on := detectNative(); tool != "nftables" || !on {
			t.Fatalf("detectNative %d: (%q, %v)", i, tool, on)
		}
	}
	if probes != 1 {
		t.Fatalf("缓存未生效：nft 探测执行了 %d 次", probes)
	}
	resetNative()
	_, _ = detectNative()
	if probes != 2 {
		t.Fatalf("resetNative 未清除缓存：探测执行了 %d 次", probes)
	}
}

// status 在 tool=none 时须如实上报云厂商与原生防火墙（云机探测不到
// ufw/firewalld 是常态，不应误判成"服务器没有防火墙"）。
func TestStatusNoneReportsCloudAndNative(t *testing.T) {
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
	oldDB, oldRunner, oldDMI := dbh, runFirewall, dmiDir
	t.Cleanup(func() { dbh, runFirewall, dmiDir = oldDB, oldRunner, oldDMI; resetDetect(); resetNative() })
	dbh = db
	dmiDir = writeDMI(t, map[string]string{"sys_vendor": "OpenStack Foundation", "product_name": "OpenStack Compute", "chassis_asset_tag": "HUAWEICLOUD"})
	resetDetect()
	resetNative()
	runFirewall = func(_ string, _ time.Duration, name string, args ...string) (string, int, error) {
		joined := strings.Join(args, " ")
		switch {
		case joined == "--version":
			return "", 1, fmt.Errorf("not installed") // ufw 与 firewall-cmd 均未安装
		case strings.Contains(joined, "nft list ruleset"):
			return "table inet docker {\n}\n", 0, nil // 系统层有 nftables 规则在生效
		}
		return "", 0, nil
	}
	router := gin.New()
	router.GET("/status", status)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/status", nil))
	var resp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Tool         string `json:"tool"`
			Cloud        string `json:"cloud"`
			NativeTool   string `json:"native_tool"`
			NativeActive bool   `json:"native_active"`
			DirectOpen   bool   `json:"direct_open"`
			Message      string `json:"message"`
			AntiScan     bool   `json:"anti_scan"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Code != 0 || resp.Data.Tool != "none" {
		t.Fatalf("响应异常: %s", w.Body.String())
	}
	if resp.Data.Cloud != "华为云" {
		t.Fatalf("云厂商识别错误: %q", resp.Data.Cloud)
	}
	if resp.Data.NativeTool != "nftables" || !resp.Data.NativeActive {
		t.Fatalf("原生防火墙探测错误: %q %v", resp.Data.NativeTool, resp.Data.NativeActive)
	}
	if resp.Data.DirectOpen {
		t.Fatal("nftables 规则在生效时不应判定端口直通")
	}
	if resp.Data.Message == "" || !strings.Contains(resp.Data.Message, "安全组") {
		t.Fatalf("message 未提示云安全组: %q", resp.Data.Message)
	}
}

// 本机无任何生效防火墙规则（nftables/iptables 均空）→ 端口层面直接放行，
// direct_open=true——未装防火墙云机的常态，前端据此展示正常态而非红色警示。
func TestStatusNoneDirectOpen(t *testing.T) {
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
	oldDB, oldRunner, oldDMI := dbh, runFirewall, dmiDir
	t.Cleanup(func() { dbh, runFirewall, dmiDir = oldDB, oldRunner, oldDMI; resetDetect(); resetNative() })
	dbh = db
	dmiDir = writeDMI(t, map[string]string{"sys_vendor": "Alibaba Cloud"})
	resetDetect()
	resetNative()
	runFirewall = func(_ string, _ time.Duration, name string, args ...string) (string, int, error) {
		joined := strings.Join(args, " ")
		switch {
		case joined == "--version":
			return "", 1, fmt.Errorf("not installed")
		case strings.Contains(joined, "nft list ruleset"), strings.Contains(joined, "iptables -S"):
			return "", 0, nil // 无任何规则 → 端口直通
		}
		return "", 0, nil
	}
	router := gin.New()
	router.GET("/status", status)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/status", nil))
	var resp struct {
		Code int `json:"code"`
		Data struct {
			Tool       string `json:"tool"`
			Cloud      string `json:"cloud"`
			DirectOpen bool   `json:"direct_open"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Code != 0 || resp.Data.Tool != "none" {
		t.Fatalf("响应异常: %s", w.Body.String())
	}
	if !resp.Data.DirectOpen {
		t.Fatalf("无防火墙规则时端口应为直通态: %s", w.Body.String())
	}
	if resp.Data.Cloud != "阿里云" {
		t.Fatalf("云厂商识别错误: %q", resp.Data.Cloud)
	}
}
