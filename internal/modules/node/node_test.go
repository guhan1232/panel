package node

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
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

// NET-OPT P1-3（A7/A11）：指标入库移出 agent 读循环——ingestMetric 先更新内存快照并
// 排入异步队列，metricWriter 批量落库；last_seen 降频（每节点 ≥60s 一次）；
// 节点列表直接读内存快照，不再逐节点查 node_metrics。
func TestMetricIngestSnapshotAndFlush(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := nodeTestDB(t)
	m := New(db)
	if err := db.AutoMigrate(&Node{}, &NodeMetric{}); err != nil {
		t.Fatal(err)
	}
	n := Node{Name: "metric-node", Hostname: "h", IP: "10.0.0.9"}
	if err := db.Create(&n).Error; err != nil {
		t.Fatal(err)
	}

	old := metricFlushInterval
	metricFlushInterval = 30 * time.Millisecond
	defer func() { metricFlushInterval = old }()
	go m.metricWriter()

	now := time.Now()
	m.ingestMetric(NodeMetric{NodeID: n.ID, Time: now, CPU: 11, MemPct: 22, MemUsed: 1, MemTotal: 4, Recv: 3, Sent: 4, Load1: 0.5})

	// 内存快照立即可读（告警回调/节点列表不依赖落库时机）
	lm, ok := m.LatestMetric(n.ID)
	if !ok || lm.CPU != 11 || lm.MemPct != 22 || lm.Load1 != 0.5 {
		t.Fatalf("内存快照不符: ok=%v lm=%+v", ok, lm)
	}

	// 异步批量落库
	deadline := time.Now().Add(2 * time.Second)
	var cnt int64
	for {
		if err := db.Model(&NodeMetric{}).Where("node_id = ?", n.ID).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("指标未异步落库: cnt=%d", cnt)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// last_seen 随首个指标落库更新
	var got Node
	if err := db.First(&got, n.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.LastSeen.IsZero() {
		t.Fatal("last_seen 未随指标落库更新")
	}

	// 列表读内存快照：latest 来自内存、last_seen 用实时值覆盖库里的降频值
	r := gin.New()
	r.GET("/api/nodes", func(c *gin.Context) { m.list(c) })
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/nodes", nil))
	var resp struct {
		Code int `json:"code"`
		Data []struct {
			Node   Node       `json:"node"`
			Online bool       `json:"online"`
			Latest NodeMetric `json:"latest"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v %s", err, w.Body.String())
	}
	if resp.Code != 0 || len(resp.Data) != 1 {
		t.Fatalf("列表应返回 1 个节点: code=%d body=%s", resp.Code, w.Body.String())
	}
	item := resp.Data[0]
	if item.Latest.CPU != 11 || item.Latest.MemPct != 22 {
		t.Fatalf("列表 latest 应来自内存快照: %+v", item.Latest)
	}
	if item.Node.LastSeen.IsZero() {
		t.Fatal("列表节点 last_seen 应被内存快照覆盖")
	}
}

// NET-OPT P0-4（A3）：Agent 连接断开时，等待中的 exec 调用必须立即失败，
// 而不是等到各自超时（exec 最长 TimeoutSec+10s）。
func TestAgentDisconnectFailsPendingExec(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const agentToken = "synthetic-agent-token-0123456789abcdef"
	db := nodeTestDB(t)
	if err := core.SetSetting(db, core.KNodeToken, agentToken); err != nil {
		t.Fatal(err)
	}
	m := New(db)
	if err := db.AutoMigrate(&Node{}); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.GET("/api/ws/agent", m.HandleAgent)
	srv := httptest.NewServer(r)
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/ws/agent"
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.WriteJSON(map[string]any{
		"type": "hello", "token": agentToken, "name": "drop-node",
		"hostname": "h", "os": "linux", "arch": "amd64", "version": "test",
	}); err != nil {
		t.Fatal(err)
	}

	// 等待节点注册进 hub
	var nodeID uint
	deadline := time.Now().Add(5 * time.Second)
	for {
		var n Node
		if err := db.Where("name = ?", "drop-node").First(&n).Error; err == nil {
			nodeID = n.ID
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("节点未注册")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for time.Now().Before(deadline) && m.hub.get(nodeID) == nil {
		time.Sleep(10 * time.Millisecond)
	}
	if m.hub.get(nodeID) == nil {
		t.Fatal("节点连接未进入 hub")
	}

	// 发起长时 exec（不设取消），随后立即断开 Agent 连接
	errCh := make(chan error, 1)
	go func() {
		_, _, err := m.ExecOnNode(context.Background(), nodeID, "echo long", 60)
		errCh <- err
	}()
	time.Sleep(100 * time.Millisecond)
	_ = ws.Close()

	select {
	case err := <-errCh:
		if err == nil || !strings.Contains(err.Error(), "节点连接已断开") {
			t.Fatalf("断开后 exec 应立即报节点断开，实际: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("断开后 exec 未立即失败（仍在等待超时）")
	}
}