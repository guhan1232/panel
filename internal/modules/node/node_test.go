package node

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	sqlite "github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
)

func nodeTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.AutoMigrate(&core.Setting{}); err != nil {
		t.Fatal(err)
	}
	return db
}

// core.OK 响应外壳（HTTP 恒 200，业务码在 body）。
func bodyCode(t *testing.T, w *httptest.ResponseRecorder) (int, map[string]any) {
	t.Helper()
	var resp struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v %s", err, w.Body.String())
	}
	return resp.Code, resp.Data
}

// SEC-15：只读 Token（任意 scope）经 GET /api/nodes/token 不得领取 Agent 接入凭据
// 明文——该凭据可换取另一认证通道的写入能力（登记节点/写指标）；
// 真正管理员会话不受影响仍可部署节点。
func TestGetTokenRejectsReadOnlyToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const agentToken = "synthetic-agent-token-0123456789abcdef"
	db := nodeTestDB(t)
	if err := core.SetSetting(db, core.KNodeToken, agentToken); err != nil {
		t.Fatal(err)
	}
	m := New(db)
	r := gin.New()
	r.GET("/api/nodes/token", func(c *gin.Context) {
		// 模拟鉴权中间件注入的 Token 只读标记（真实链路 c.Set("token_readonly", rec.ReadOnly)）
		if c.Query("ro") == "1" {
			c.Set("token_readonly", true)
			c.Set("role", "admin")
			c.Set("user", "api")
		} else {
			c.Set("token_readonly", false)
			c.Set("role", "admin")
			c.Set("user", "root")
		}
		m.getToken(c)
	})
	call := func(ro string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/nodes/token?ro="+ro, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 只读 Token：不返回明文，仅掩码状态（configured=true, token=""）
	w := call("1")
	code, data := bodyCode(t, w)
	if code != 0 {
		t.Fatalf("只读 Token 应 200+掩码而非报错: %d %s", code, w.Body.String())
	}
	if got, _ := data["token"].(string); got != "" {
		t.Fatalf("只读 Token 不得领取接入凭据明文，实际返回: %q", got)
	}
	if conf, _ := data["configured"].(bool); !conf {
		t.Fatal("掩码状态应显示 configured=true")
	}

	if containsStr(w.Body.String(), agentToken) {
		t.Fatal("只读 Token 响应体泄露了 Agent 接入凭据")
	}

	// 真正管理员会话：仍可领取（部署节点能力不受影响）
	w = call("0")
	_, data = bodyCode(t, w)
	if got, _ := data["token"].(string); got != agentToken {
		t.Fatalf("管理员会话应可领取接入凭据, 实际: %q", got)
	}
}

func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && indexOf(s, sub) >= 0
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// NET-OPT P0-1（C1）：小时聚合此前误用 MySQL date_format（SQLite 无此函数）且错误
// 被静默吞掉——原始指标 3 天清理后小时表始终为空，等于数据丢失。本用例写入同一
// 节点同一小时的若干采样，调用 aggregateHourly 后必须落一行聚合，且均值/峰值正确。
func TestAggregateHourly(t *testing.T) {
	db := nodeTestDB(t)
	m := New(db)
	if err := db.AutoMigrate(&Node{}, &NodeMetric{}, &NodeMetricHourly{}); err != nil {
		t.Fatal(err)
	}
	node := Node{Name: "agg-node", Hostname: "h", IP: "10.0.0.1"}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	// 同一小时内的 2 条采样：CPU 20%/40% → 均值 30 峰值 40；内存 50%/70% → 均值 60 峰值 70
	base := time.Now().Add(-2 * time.Minute)
	samples := []NodeMetric{
		{NodeID: node.ID, Time: base, CPU: 20, MemPct: 50, MemUsed: 1, MemTotal: 2, Load1: 1.5},
		{NodeID: node.ID, Time: base.Add(time.Minute), CPU: 40, MemPct: 70, MemUsed: 1, MemTotal: 2, Load1: 2.5},
	}
	if err := db.Create(&samples).Error; err != nil {
		t.Fatal(err)
	}

	m.aggregateHourly()

	var rows []NodeMetricHourly
	if err := db.Where("node_id = ?", node.ID).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("同一小时应聚合为 1 行，实际 %d 行", len(rows))
	}
	r := rows[0]
	if r.AvgCPU != 30 || r.MaxCPU != 40 {
		t.Fatalf("CPU 均值/峰值不符: avg=%v max=%v", r.AvgCPU, r.MaxCPU)
	}
	if r.AvgMem != 60 || r.MaxMem != 70 {
		t.Fatalf("内存均值/峰值不符: avg=%v max=%v", r.AvgMem, r.MaxMem)
	}
	if r.MaxLoad1 != 2.5 || r.Samples != 2 {
		t.Fatalf("负载峰值/样本数不符: load=%v samples=%d", r.MaxLoad1, r.Samples)
	}
	// 时区口径：聚合桶必须落在采样的本地整点（'localtime'），不能偏到 UTC 桶
	if got, want := r.Hour.In(time.Local).Format("2006-01-02 15"), base.Format("2006-01-02 15"); got != want {
		t.Fatalf("聚合桶时区不符: got=%s want=%s", got, want)
	}
	// 幂等：重复聚合不产生重复行
	m.aggregateHourly()
	var cnt int64
	db.Model(&NodeMetricHourly{}).Where("node_id = ?", node.ID).Count(&cnt)
	if cnt != 1 {
		t.Fatalf("重复聚合应保持 1 行，实际 %d 行", cnt)
	}
}