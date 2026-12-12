// Package node 多节点管理：Agent 经 WebSocket 反连注册（token 鉴权），
// 指标入库（3 天保留），支持节点列表/历史查询/远程命令执行。
package node

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/modules/term"
)

const (
	metricsRetention = 3 * 24 * time.Hour
	readIdleTimeout  = 60 * time.Second // 依赖 agent 心跳保活（新版 agent 15s 指标 + 20s ping）
	agentWriteTimeout = 10 * time.Second // 面板写 agent 单帧期限：对端卡住不拖死整个发送方
)

// Node 节点注册信息。
type Node struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Name      string    `gorm:"uniqueIndex;size:64" json:"name"`
	Hostname  string    `gorm:"size:128" json:"hostname"`
	OS        string    `gorm:"size:64" json:"os"`
	Arch      string    `gorm:"size:32" json:"arch"`
	IP        string    `gorm:"size:64" json:"ip"`
	Version   string    `gorm:"size:32" json:"version"`
	LastSeen  time.Time `json:"last_seen"`
	CreatedAt time.Time `json:"created_at"`
}

// NodeMetricHourly 节点小时聚合指标（长期保留，月级视图）。
type NodeMetricHourly struct {
	ID       uint      `gorm:"primaryKey" json:"id"`
	NodeID   uint      `gorm:"index" json:"node_id"`
	Hour     time.Time `gorm:"index" json:"hour"` // 整点
	AvgCPU   float64   `json:"avg_cpu"`
	MaxCPU   float64   `json:"max_cpu"`
	AvgMem   float64   `json:"avg_mem"`
	MaxMem   float64   `json:"max_mem"`
	MaxLoad1 float64   `json:"max_load1"`
	Samples  int       `json:"samples"`
}

// NodeMetric 节点采样指标。
type NodeMetric struct {
	ID       uint      `gorm:"primaryKey" json:"id"`
	NodeID   uint      `gorm:"index" json:"node_id"`
	Time     time.Time `gorm:"index" json:"time"`
	CPU      float64   `json:"cpu"`
	MemPct   float64   `json:"mem_pct"`
	MemUsed  uint64    `json:"mem_used"`
	MemTotal uint64    `json:"mem_total"`
	Recv     uint64    `json:"recv"`
	Sent     uint64    `json:"sent"`
	Load1    float64   `json:"load1"`
}

// ---- Agent 连接 Hub ----

type agentConn struct {
	nodeID uint
	name   string
	conn   *websocket.Conn
	wmu    sync.Mutex
}

func (a *agentConn) send(v any) error {
	a.wmu.Lock()
	defer a.wmu.Unlock()
	// NET-OPT P0-2（A1）：写期限防对端 TCP 卡住后 send 永久阻塞——
	// 一旦阻塞，wmu 上的所有后续下发（exec/文件/终端）全部挂起。
	_ = a.conn.SetWriteDeadline(time.Now().Add(agentWriteTimeout))
	if err := a.conn.WriteJSON(v); err != nil {
		// 写失败即关闭连接：读循环退出并触发断开清理（等待中的调用立即失败）
		_ = a.conn.Close()
		return err
	}
	return nil
}

type execResult struct {
	Output string
	Exit   int
	Err    string
}

type Hub struct {
	mu          sync.Mutex
	conns       map[uint]*agentConn
	pending     map[string]*pendingExec
	pendingFile map[string]*pendingFileCall
	terms       map[string]*termBridge // termID → 浏览器 WS 桥
	termSeq     atomic.Uint64
	execSeq     atomic.Uint64
}

// pendingExec/pendingFileCall/termBridge 记录发起节点的身份（DATA-05）：
// 响应与终端输出仅回给发起节点——已持接入凭据的节点伪造其他节点的请求 ID
// 不再污染其命令/终端结果。
type pendingExec struct {
	ch     chan execResult
	nodeID uint
}

type pendingFileCall struct {
	ch     chan fileResult
	nodeID uint
	chunks []byte // NET-OPT P0-5：分片读取的原始字节累积（仅在 HandleAgent 读循环内访问）
}

type termBridge struct {
	ws     *websocket.Conn
	wmu    sync.Mutex
	nodeID uint
}

// writeOutput 串行写终端输出并带写期限（NET-OPT P0-6/A4，与 term 包 wsWriter 同一做法）：
// 输出统一走二进制帧——PTY 原始字节按文本帧发时多字节 UTF-8 字符可能被帧边界切断，
// 每帧单独看都是非法 UTF-8（表现为中文乱码，部分浏览器直接断开）。浏览器端用
// TextDecoder 流式解码跨帧拼接。
// 浏览器卡住时无期限写会阻塞 agent 读循环，把该节点的指标入库、命令结果全部堵死；
// 写失败即关闭浏览器连接，让桥的收尾流程退出。
func (b *termBridge) writeOutput(payload []byte) {
	b.wmu.Lock()
	defer b.wmu.Unlock()
	_ = b.ws.SetWriteDeadline(time.Now().Add(agentWriteTimeout))
	if err := b.ws.WriteMessage(websocket.BinaryMessage, payload); err != nil {
		_ = b.ws.Close()
	}
}

func (h *Hub) add(id uint, a *agentConn) {
	h.mu.Lock()
	old := h.conns[id]
	h.conns[id] = a
	h.mu.Unlock()
	if old != nil && old != a {
		// DATA-05：同名节点替换连接时关闭旧连接——旧读循环退出、旧任务随连接终止，
		// 旧连接不再与新连接并存。
		_ = old.conn.Close()
	}
}

// dropNode 节点连接断开收尾（NET-OPT P0-4/A3/A4）：
//  1. 移除连接登记；
//  2. 立即失败该节点所有等待中的 exec/文件调用（原先要等各自超时，exec 最长 TimeoutSec+10s）；
//  3. 关闭该节点全部终端桥——浏览器侧读循环退出、页面立即显示断开，
//     不再留下只会等超时的僵尸会话。
func (h *Hub) dropNode(id uint, a *agentConn) {
	h.mu.Lock()
	if h.conns[id] == a {
		delete(h.conns, id)
	}
	var browserWS []*websocket.Conn
	for tid, b := range h.terms {
		if b.nodeID == id {
			browserWS = append(browserWS, b.ws)
			delete(h.terms, tid)
		}
	}
	for eid, pc := range h.pending {
		if pc.nodeID == id {
			delete(h.pending, eid)
			pc.ch <- execResult{Err: "节点连接已断开"}
		}
	}
	for fid, pf := range h.pendingFile {
		if pf.nodeID == id {
			delete(h.pendingFile, fid)
			pf.ch <- fileResult{Err: "节点连接已断开"}
		}
	}
	h.mu.Unlock()
	for _, ws := range browserWS {
		_ = ws.Close()
	}
}
func (h *Hub) get(id uint) *agentConn {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.conns[id]
}

// ---- 模块 ----

type Module struct {
	db       *gorm.DB
	hub      Hub
	upgrader websocket.Upgrader
	// NET-OPT P1-3（A7）：指标入库移出 agent 读循环——先入带缓冲 channel，
	// 由独立 goroutine 批量写库，读循环不再被任何慢查询拖住；
	// 最新指标同时维护内存快照（A11）：节点列表/告警回调直接读内存，不再逐节点查询。
	metricCh chan NodeMetric
	latestMu sync.Mutex
	latest   map[uint]NodeMetric
}

// metricFlushInterval 指标批量入库冲刷周期（测试可覆盖）。
var metricFlushInterval = 2 * time.Second

// metricSeenInterval last_seen 落库降频间隔：由每条指标一次改为每节点至多 60s 一次。
const metricSeenInterval = 60 * time.Second

func New(db *gorm.DB) *Module {
	return &Module{
		db:       db,
		hub:      Hub{conns: map[uint]*agentConn{}, pending: map[string]*pendingExec{}, pendingFile: map[string]*pendingFileCall{}, terms: map[string]*termBridge{}},
		metricCh: make(chan NodeMetric, 256),
		latest:   map[uint]NodeMetric{},
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true }, // agent 无浏览器 Origin
		},
	}
}

// ingestMetric 更新内存快照并把采样排入异步入库队列。
// 队列满时丢弃本条（channel 缓冲 256 ≈ 8 节点 × 8 分钟），绝不阻塞读循环。
func (m *Module) ingestMetric(nm NodeMetric) {
	m.latestMu.Lock()
	m.latest[nm.NodeID] = nm
	m.latestMu.Unlock()
	select {
	case m.metricCh <- nm:
	default:
	}
}

// LatestMetric 节点最新指标内存快照（告警引擎等模块消费，免逐节点查库）。
func (m *Module) LatestMetric(nodeID uint) (NodeMetric, bool) {
	m.latestMu.Lock()
	defer m.latestMu.Unlock()
	nm, ok := m.latest[nodeID]
	return nm, ok
}

// metricWriter 批量入库：CreateInBatches 每 2s 冲刷一次；
// last_seen 每节点至多 60s 落库一次（降频）。
func (m *Module) metricWriter() {
	ticker := time.NewTicker(metricFlushInterval)
	defer ticker.Stop()
	batch := make([]NodeMetric, 0, 128)
	pendingSeen := map[uint]time.Time{}
	lastDBSeen := map[uint]time.Time{}
	flush := func() {
		if len(batch) > 0 {
			m.db.CreateInBatches(batch, 100)
			batch = batch[:0]
		}
		now := time.Now()
		for id, t := range pendingSeen {
			if last, ok := lastDBSeen[id]; !ok || now.Sub(last) >= metricSeenInterval {
				m.db.Model(&Node{}).Where("id = ?", id).Update("last_seen", t)
				lastDBSeen[id] = now
			}
			delete(pendingSeen, id)
		}
	}
	for {
		select {
		case nm := <-m.metricCh:
			batch = append(batch, nm)
			pendingSeen[nm.NodeID] = nm.Time
		case <-ticker.C:
			flush()
		}
	}
}

func (m *Module) Start() error {
	if err := m.db.AutoMigrate(&Node{}, &NodeMetric{}, &NodeMetricHourly{}); err != nil {
		return err
	}
	// 首次生成节点接入 token
	if core.GetSetting(m.db, core.KNodeToken) == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		if err := core.SetSetting(m.db, core.KNodeToken, hex.EncodeToString(b)); err != nil {
			return err
		}
	}
	// 指标批量入库 goroutine
	go m.metricWriter()
	// 每小时清理 3 天前的指标
	go func() {
		for {
			m.prune()
			time.Sleep(time.Hour)
		}
	}()
	return nil
}

func (m *Module) prune() {
	res := m.db.Where("time < ?", time.Now().Add(-metricsRetention)).Delete(&NodeMetric{})
	m.aggregateHourly()
	if res.Error == nil && res.RowsAffected > 0 {
		slog.Info("已清理过期节点指标", "rows", res.RowsAffected)
	}
}

// Register 注册节点 API。all=只读组, rw=operator+ 组, admin=admin 组。
func (m *Module) Register(all gin.IRouter, rw gin.IRouter, admin gin.IRouter) {
	all.GET("/nodes", m.list)
	all.GET("/nodes/:id/metrics", m.metrics)
	rw.POST("/nodes/:id/exec", m.exec)
	admin.GET("/nodes/token", m.getToken)
	admin.POST("/nodes/token/regenerate", m.regenToken)
	admin.POST("/nodes/ssh-install", m.sshInstall)
	admin.DELETE("/nodes/:id", m.remove)
	all.GET("/nodes/:id/metrics/hourly", m.metricsHourly)
}

// ---- Agent WS 接入（token 鉴权，不走面板会话/入口） ----

type agentMsg struct {
	Type     string `json:"type"` // hello | metric | exec_result
	Hostname string `json:"hostname"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	Version  string `json:"version"`
	ID       string `json:"id"`
	Output   string `json:"output"`
	Exit     int    `json:"exit"`
	Err      string `json:"err"`
	Ok       bool   `json:"ok"`
	Token    string `json:"token,omitempty"` // 新版 agent 在 hello 中携带（不进 URL）
	Name     string `json:"name,omitempty"`
	Sample   *struct {
		CPU      float64 `json:"cpu"`
		MemPct   float64 `json:"mem_pct"`
		MemUsed  uint64  `json:"mem_used"`
		MemTotal uint64  `json:"mem_total"`
		Recv     uint64  `json:"recv"`
		Sent     uint64  `json:"sent"`
		Load1    float64 `json:"load1"`
	} `json:"sample"`
	Data    string      `json:"data,omitempty"`    // file write base64 / term_in
	Force   bool        `json:"force,omitempty"`   // file delete 确认
	Entries []fileEntry `json:"entries,omitempty"` // file ls
	DataB64 bool        `json:"data_b64,omitempty"`
}

// fileEntry 节点文件条目。
type fileEntry struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	IsDir   bool   `json:"is_dir"`
	Mode    string `json:"mode"`
	ModTime string `json:"mod_time"`
}

// fileResult 节点文件操作结果。
type fileResult struct {
	Err     string      `json:"err"`
	Data    string      `json:"data"`
	DataB64 bool        `json:"data_b64"`
	Entries []fileEntry `json:"entries"`
}

func (m *Module) HandleAgent(c *gin.Context) {
	// 兼容两种接入方式：旧版 query 携带 token/name（错误 token 在握手前拒绝）；
	// 新版（v0.42.20+）token/name 在握手后首条 hello 消息中携带，避免
	// 进入反代访问日志与进程参数。部署时先升级面板再升级 agent。
	qToken, qName := c.Query("token"), c.Query("name")
	if qToken != "" && qToken != core.GetSetting(m.db, core.KNodeToken) {
		c.String(http.StatusUnauthorized, "invalid token")
		return
	}
	ws, err := m.upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(4 << 20) // Agent 消息单帧上限 4MB（file 上传/term 输出等）

	// 首条消息必须是 hello
	var hello agentMsg
	ws.SetReadDeadline(time.Now().Add(readIdleTimeout))
	if err := ws.ReadJSON(&hello); err != nil || hello.Type != "hello" {
		return
	}
	token, name := qToken, qName
	if token == "" {
		token = hello.Token
	}
	if name == "" {
		name = hello.Name
	}
	if token == "" || name == "" || token != core.GetSetting(m.db, core.KNodeToken) {
		return
	}
	node, err := m.upsertNode(name, &hello, c.ClientIP())
	if err != nil {
		slog.Warn("节点注册失败", "name", name, "err", err)
		return
	}
	ac := &agentConn{nodeID: node.ID, name: name, conn: ws}
	m.hub.add(node.ID, ac)
	defer m.hub.dropNode(node.ID, ac)
	slog.Info("节点已接入", "name", name, "ip", c.ClientIP(), "version", hello.Version)

	for {
		ws.SetReadDeadline(time.Now().Add(readIdleTimeout))
		mt, data, err := ws.ReadMessage()
		if err != nil {
			slog.Info("节点断开", "name", name, "err", err)
			return
		}
		// NET-OPT B4：新版 agent 的终端输出为二进制帧（termID\npayload），
		// 去掉 base64+JSON 双重封装；旧版 agent 仍走下面的 JSON 文本帧路径
		if mt == websocket.BinaryMessage {
			m.routeTermFrame(node.ID, data)
			continue
		}
		var msg agentMsg
		if err := json.Unmarshal(data, &msg); err != nil {
			slog.Warn("节点消息解析失败", "name", name, "err", err)
			continue
		}
		switch msg.Type {
		case "metric":
			if msg.Sample == nil {
				continue
			}
			// NET-OPT P1-3（A7）：入库移出读循环——内存快照 + 异步批量写，
			// 数据库慢查询不再拖住 agent 读循环
			s := msg.Sample
			m.ingestMetric(NodeMetric{
				NodeID: node.ID, Time: time.Now(),
				CPU: s.CPU, MemPct: s.MemPct, MemUsed: s.MemUsed, MemTotal: s.MemTotal,
				Recv: s.Recv, Sent: s.Sent, Load1: s.Load1,
			})
		case "exec_result":
			m.hub.mu.Lock()
			// DATA-05：仅发起节点本连接的响应被接受（nodeID 比对）
			if pc, ok := m.hub.pending[msg.ID]; ok && pc.nodeID == node.ID {
				delete(m.hub.pending, msg.ID)
				pc.ch <- execResult{Output: msg.Output, Exit: msg.Exit, Err: msg.Err}
			}
			m.hub.mu.Unlock()
		case "file_chunk":
			// NET-OPT P0-5（A6/F2）：文件分片读取。旧版 agent 不发此类型；
			// 分片按 1MB 原始字节（base64 后约 1.37MB）低于面板 4MB 单帧上限，
			// 超大文件不再触发整条连接被读上限关闭。
			m.hub.mu.Lock()
			if pf, ok := m.hub.pendingFile[msg.ID]; ok && pf.nodeID == node.ID {
				if raw, derr := base64.StdEncoding.DecodeString(msg.Data); derr == nil {
					pf.chunks = append(pf.chunks, raw...)
				}
			}
			m.hub.mu.Unlock()
		case "file_result":
			m.hub.mu.Lock()
			// DATA-05：仅发起节点本连接的响应被接受
			if pf, ok := m.hub.pendingFile[msg.ID]; ok && pf.nodeID == node.ID {
				delete(m.hub.pendingFile, msg.ID)
				// 分片读取（新版 agent）：终帧不带 Data，把累积的原始字节编码回 base64
				dataOut := msg.Data
				if dataOut == "" && len(pf.chunks) > 0 {
					dataOut = base64.StdEncoding.EncodeToString(pf.chunks)
				}
				pf.ch <- fileResult{Err: msg.Err, Data: dataOut, DataB64: msg.DataB64, Entries: msg.Entries}
			}
			m.hub.mu.Unlock()
		case "term_out":
			m.hub.mu.Lock()
			b := m.hub.terms[msg.ID]
			m.hub.mu.Unlock()
			// DATA-05：终端输出仅回给发起节点绑定的桥
			if b != nil && b.nodeID == node.ID {
				payload := []byte(msg.Output)
				if msg.DataB64 {
					if dec, err := base64.StdEncoding.DecodeString(msg.Output); err == nil {
						payload = dec
					}
				}
				b.writeOutput(payload)
			}
		}
	}
}

// routeTermFrame 新版 agent 终端输出二进制帧：termID\npayload（NET-OPT B4）。
func (m *Module) routeTermFrame(nodeID uint, data []byte) {
	idx := bytes.IndexByte(data, '\n')
	if idx <= 0 {
		return
	}
	m.hub.mu.Lock()
	b := m.hub.terms[string(data[:idx])]
	m.hub.mu.Unlock()
	if b != nil && b.nodeID == nodeID {
		b.writeOutput(data[idx+1:])
	}
}

func (m *Module) upsertNode(name string, hello *agentMsg, ip string) (*Node, error) {
	var n Node
	err := m.db.Where("name = ?", name).First(&n).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		n = Node{Name: name}
	} else if err != nil {
		return nil, err
	}
	n.Hostname, n.OS, n.Arch, n.Version, n.IP, n.LastSeen =
		hello.Hostname, hello.OS, hello.Arch, hello.Version, ip, time.Now()
	if err := m.db.Save(&n).Error; err != nil {
		return nil, err
	}
	return &n, nil
}

// ---- API ----

func (m *Module) list(c *gin.Context) {
	var nodes []Node
	m.db.Order("name").Find(&nodes)
	// NET-OPT P1-3（A11）：最新指标读内存快照，去掉每节点一次的查询+加锁（N+1）
	m.latestMu.Lock()
	latestCopy := make(map[uint]NodeMetric, len(m.latest))
	for k, v := range m.latest {
		latestCopy[k] = v
	}
	m.latestMu.Unlock()
	items := make([]gin.H, 0, len(nodes))
	for _, n := range nodes {
		online := m.hub.get(n.ID) != nil
		item := gin.H{"node": n, "online": online}
		if lm, ok := latestCopy[n.ID]; ok {
			// 展示用实时 last_seen 覆盖库里的降频值
			n.LastSeen = lm.Time
			item["node"] = n
			item["latest"] = lm
		}
		items = append(items, item)
	}
	core.OK(c, items)
}

func (m *Module) metrics(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "240"))
	if limit < 1 || limit > 2000 {
		limit = 240
	}
	// NET-OPT D3：支持增量（?since=<unix 秒> 只返回之后的点），仪表盘轮询不再每次拉全量
	q := m.db.Where("node_id = ?", id)
	if s := c.Query("since"); s != "" {
		if ts, perr := strconv.ParseInt(s, 10, 64); perr == nil && ts > 0 {
			q = q.Where("time > ?", time.Unix(ts, 0))
		}
	}
	var rows []NodeMetric
	q.Order("time DESC").Limit(limit).Find(&rows)
	// 反转为时间升序
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	core.OK(c, rows)
}

// execCall exec 通道的统一内部实现（NET-OPT A10，原 exec 与 ExecOnNode 两份近似代码）：
// 登记 pending → 下发 → 等待结果。ctx 结束（HTTP 客户端断开 / 计划任务取消）时下发
// exec_cancel 终止远端脚本进程（RUN-11 取消协议）；reconcile 表示调用方还需要对账——
// 有限等待 agent 回传终态（新版 agent 立即回 context canceled，旧版跑完才回），
// HTTP 场景响应已无人接收，直接返回。
// 返回 error 仅表示通道/超时/取消；脚本自身的失败在 result.Err 中。
func (m *Module) execCall(ctx context.Context, ac *agentConn, script string, timeoutSec int, reconcile bool) (execResult, error) {
	if timeoutSec <= 0 || timeoutSec > 1800 {
		timeoutSec = 120
	}
	execID := fmt.Sprintf("e%d", m.hub.execSeq.Add(1))
	ch := make(chan execResult, 1)
	m.hub.mu.Lock()
	m.hub.pending[execID] = &pendingExec{ch: ch, nodeID: ac.nodeID}
	m.hub.mu.Unlock()
	defer func() {
		m.hub.mu.Lock()
		delete(m.hub.pending, execID)
		m.hub.mu.Unlock()
	}()
	if err := ac.send(map[string]any{
		"type": "exec", "id": execID, "script": script, "timeout_sec": timeoutSec,
	}); err != nil {
		return execResult{}, err
	}
	select {
	case r := <-ch:
		return r, nil
	case <-ctx.Done():
		if serr := ac.send(map[string]any{"type": "exec_cancel", "id": execID}); serr != nil {
			if reconcile {
				return execResult{}, fmt.Errorf("已请求停止，但取消指令下发失败（远端脚本可能仍在执行）: %w", ctx.Err())
			}
			return execResult{}, fmt.Errorf("请求方已断开，取消指令下发失败: %w", ctx.Err())
		}
		if !reconcile {
			return execResult{}, ctx.Err()
		}
		select {
		case r := <-ch:
			if r.Err != "" {
				return execResult{Output: r.Output, Exit: r.Exit}, fmt.Errorf("已停止（远端脚本已终止: %s）", r.Err)
			}
			return r, nil
		case <-time.After(15 * time.Second):
			return execResult{}, fmt.Errorf("已停止等待（agent 未响应取消，远端脚本可能仍在执行，agent 版本过旧或连接中断）: %w", ctx.Err())
		}
	case <-time.After(time.Duration(timeoutSec)*time.Second + 10*time.Second):
		return execResult{}, fmt.Errorf("节点执行超时")
	}
}

func (m *Module) exec(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var req struct {
		Script     string `binding:"required"`
		TimeoutSec int    `json:"timeout_sec"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	ac := m.hub.get(uint(id))
	if ac == nil {
		core.Err(c, 400, "节点离线或不存在")
		return
	}
	// NET-OPT A8：绑定请求上下文——浏览器取消/断开时立即下发 exec_cancel，
	// 不再傻等到超时也不通知 agent。
	r, err := m.execCall(c.Request.Context(), ac, req.Script, req.TimeoutSec, false)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"output": r.Output, "exit": r.Exit, "err": r.Err})
}

func (m *Module) remove(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	m.db.Delete(&Node{}, id)
	m.db.Where("node_id = ?", id).Delete(&NodeMetric{})
	// D5 后续：删除节点时同时清理小时聚合指标（旧逻辑只清 NodeMetric，残留孤儿数据）
	m.db.Where("node_id = ?", id).Delete(&NodeMetricHourly{})
	core.OK(c, nil)
}

func (m *Module) getToken(c *gin.Context) {
	// SEC-15：节点接入 token 是可复用的写凭据（Agent 换取后可登记节点、写入指标）。
	// 「读取/导出可复用凭据」与「读普通状态」分开——只读 Token（任意 scope）不可
	// 领取明文，仅真正管理员会话可获取；只读主体返回掩码状态而非一刀切隐藏端点。
	t := core.GetSetting(m.db, core.KNodeToken)
	if c.GetBool("token_readonly") {
		core.OK(c, gin.H{"configured": t != "", "token": ""})
		return
	}
	if t == "" {
		core.Err(c, 500, "token 未初始化")
		return
	}
	core.OK(c, gin.H{"token": t})
}

func (m *Module) regenToken(c *gin.Context) {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	t := hex.EncodeToString(b)
	if err := core.SetSetting(m.db, core.KNodeToken, t); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	slog.Info("节点接入 token 已重置", "by", c.GetString("user"))
	core.OK(c, gin.H{"token": t})
}

// ExecOnNode 在指定在线节点执行脚本，供计划任务等模块复用 agent 通道。
// RUN-11 取消协议：ctx 取消时向 agent 下发 exec_cancel 终止远端脚本进程，
// 并有限等待其回传终态（对账）；agent 版本过旧不响应时如实报告远端可能
// 仍在执行，不伪造"已停止"。
func (m *Module) ExecOnNode(ctx context.Context, nodeID uint, script string, timeoutSec int) (string, int, error) {
	ac := m.hub.get(nodeID)
	if ac == nil {
		return "", -1, fmt.Errorf("节点离线或不存在")
	}
	r, err := m.execCall(ctx, ac, script, timeoutSec, true)
	if err != nil {
		return r.Output, r.Exit, err
	}
	if r.Err != "" {
		return r.Output, r.Exit, fmt.Errorf("%s", r.Err)
	}
	return r.Output, r.Exit, nil
}

// aggregateHourly 将聚合水位之后的小时指标汇总入 NodeMetricHourly（幂等，按 node+hour 去重）。
// NET-OPT C1：聚合 SQL 必须用 SQLite 的 strftime（此前误用 MySQL 的 date_format，
// 查询恒报错且被静默吞掉，小时表永远为空，3 天后原始指标清理即数据丢失）。
// 水位查询同样修复：空表时 MAX(hour) 为 NULL，此前直接 Scan time.Time 报错提前返回，
// 首次聚合永远不会执行。
// node_metrics.time 由驱动按 UTC 存储，桶边界按本地时区取整（'localtime'），
// 与前端月视图的本地时间口径一致。
func (m *Module) aggregateHourly() {
	// 水位直接在 SQL 内取整点文本（本地时区），不依赖驱动的时间存储格式
	var wmStr sql.NullString
	if err := m.db.Model(&NodeMetricHourly{}).
		Select("strftime('%Y-%m-%d %H:00:00', MAX(hour), 'localtime')").Row().Scan(&wmStr); err != nil {
		slog.Warn("节点小时聚合水位查询失败", "err", err)
		return
	}
	var lastHour time.Time
	if wmStr.Valid && wmStr.String != "" {
		var perr error
		lastHour, perr = time.ParseInLocation("2006-01-02 15:04:05", wmStr.String, time.Local)
		if perr != nil {
			slog.Warn("节点小时聚合水位解析失败", "wm", wmStr.String, "err", perr)
			return
		}
	} else {
		lastHour = time.Now().AddDate(0, 0, -1)
	}
	rows2, rerr := m.db.Raw(`SELECT node_id,`+
		" strftime('%Y-%m-%d %H:00:00', time, 'localtime') AS hr,"+
		" AVG(cpu) AS avg_cpu, MAX(cpu) AS max_cpu, AVG(mem_pct) AS avg_mem, MAX(mem_pct) AS max_mem,"+
		" MAX(load1) AS max_load1, COUNT(*) AS samples "+
		"FROM node_metrics WHERE time > ? GROUP BY node_id, hr HAVING COUNT(*) >= 2", lastHour).Rows()
	if rerr != nil {
		slog.Warn("节点小时聚合查询失败", "err", rerr)
		return
	}
	// 先收集全部聚合行并关闭游标再写库：连接池只有 1 条写连接，
	// 在 Rows 迭代期间嵌套 Count/Create 会互相等待造成死锁
	type hourAgg struct {
		nodeID                          uint
		hr                              time.Time
		avgCPU, maxCPU, avgMem, maxMem  float64
		maxLoad                         float64
		samples                         int
	}
	var aggs []hourAgg
	for rows2.Next() {
		var a hourAgg
		var hrStr string
		if rows2.Scan(&a.nodeID, &hrStr, &a.avgCPU, &a.maxCPU, &a.avgMem, &a.maxMem, &a.maxLoad, &a.samples) != nil {
			continue
		}
		// strftime 返回的是文本时间（本地时区），驱动不会自动转为 time.Time，这里显式解析
		hr, perr := time.ParseInLocation("2006-01-02 15:04:05", hrStr, time.Local)
		if perr != nil {
			slog.Warn("节点小时聚合时间解析失败", "hr", hrStr, "err", perr)
			continue
		}
		a.hr = hr
		aggs = append(aggs, a)
	}
	rows2.Close()
	for _, a := range aggs {
		var cnt int64
		m.db.Model(&NodeMetricHourly{}).Where("node_id = ? AND hour = ?", a.nodeID, a.hr).Count(&cnt)
		if cnt == 0 {
			m.db.Create(&NodeMetricHourly{NodeID: a.nodeID, Hour: a.hr, AvgCPU: a.avgCPU, MaxCPU: a.maxCPU, AvgMem: a.avgMem, MaxMem: a.maxMem, MaxLoad1: a.maxLoad, Samples: a.samples})
		}
	}
}

// metricsHourly 节点小时聚合查询（月级视图）：GET /nodes/:id/metrics/hourly?days=30
func (m *Module) metricsHourly(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	if days < 1 || days > 180 {
		days = 30
	}
	var rows []NodeMetricHourly
	m.db.Where("node_id = ? AND hour > ?", id, time.Now().AddDate(0, 0, -days)).Order("hour").Find(&rows)
	core.OK(c, rows)
}

// fileOp 向节点下发文件操作并等待结果（ls/read/write/delete）。
func (m *Module) fileOp(nodeID uint, op, path, data string, force bool) (*fileResult, error) {
	ac := m.hub.get(nodeID)
	if ac == nil {
		return nil, fmt.Errorf("节点离线或不存在")
	}
	id := fmt.Sprintf("f%d", m.hub.termSeq.Add(1))
	ch := make(chan fileResult, 1)
	m.hub.mu.Lock()
	m.hub.pendingFile[id] = &pendingFileCall{ch: ch, nodeID: ac.nodeID}
	m.hub.mu.Unlock()
	defer func() {
		m.hub.mu.Lock()
		delete(m.hub.pendingFile, id)
		m.hub.mu.Unlock()
	}()
	if err := ac.send(map[string]any{
		"type": "file", "id": id, "script": op, "path": path, "data": data, "force": force,
	}); err != nil {
		return nil, err
	}
	select {
	case r := <-ch:
		return &r, nil
	case <-time.After(30 * time.Second):
		return nil, fmt.Errorf("节点文件操作超时")
	}
}

// files 列目录：GET /nodes/:id/files?path=
func (m *Module) files(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	path := c.DefaultQuery("path", "/")
	r, err := m.fileOp(uint(id), "ls", path, "", false)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if r.Err != "" {
		core.Err(c, 400, r.Err)
		return
	}
	core.OK(c, gin.H{"path": path, "entries": r.Entries})
}

// fileRead 读取文件（base64）：GET /nodes/:id/file?path=
func (m *Module) fileRead(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	path := c.Query("path")
	if strings.Contains(path, "..") {
		core.Err(c, 400, "路径不允许包含 ..")
		return
	}
	r, err := m.fileOp(uint(id), "read", path, "", false)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if r.Err != "" {
		core.Err(c, 400, r.Err)
		return
	}
	core.OK(c, gin.H{"path": path, "data": r.Data})
}

// fileWrite 写文件：POST /nodes/:id/file {path, data(base64)}
func (m *Module) fileWrite(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var req struct {
		Path string `binding:"required"`
		Data string `binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if strings.Contains(req.Path, "..") {
		core.Err(c, 400, "路径不允许包含 ..")
		return
	}
	r, err := m.fileOp(uint(id), "write", req.Path, req.Data, false)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if r.Err != "" {
		core.Err(c, 400, r.Err)
		return
	}
	core.OK(c, gin.H{"ok": true})
}

// fileDelete 删除：DELETE /nodes/:id/file?path=&force=1
func (m *Module) fileDelete(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	path := c.Query("path")
	force := c.Query("force") == "1"
	if strings.Contains(path, "..") {
		core.Err(c, 400, "路径不允许包含 ..")
		return
	}
	r, err := m.fileOp(uint(id), "delete", path, "", force)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if r.Err != "" {
		core.Err(c, 400, r.Err)
		return
	}
	core.OK(c, gin.H{"ok": true})
}

// HandleNodeTerm 节点终端 WS 桥：浏览器 ↔ 面板 ↔ agent。
// 路由：GET /api/ws/nodeterm/:id（会话鉴权 + RequireRole 之后）。
// 浏览器输入经 lineRecorder 逐行落 TerminalLog，与本机/SSH/容器终端留痕一致。
func (m *Module) HandleNodeTerm(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	ac := m.hub.get(uint(id))
	if ac == nil {
		c.String(http.StatusServiceUnavailable, "node offline")
		return
	}
	ws, err := m.upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(64 << 10) // 终端单帧输入上限
	cols := uint16(parseIntDefault(c.Query("cols"), 120))
	rows := uint16(parseIntDefault(c.Query("rows"), 32))
	rec := term.NewLineRecorder(c.GetString("user"), m.db)
	termID := fmt.Sprintf("t%d", m.hub.termSeq.Add(1))
	// NET-OPT A5：先注册终端桥再下发 term_open——agent 首批输出可能先于注册到达，
	// 后注册会把这些输出直接丢弃。
	m.hub.mu.Lock()
	m.hub.terms[termID] = &termBridge{ws: ws, nodeID: ac.nodeID}
	m.hub.mu.Unlock()
	// NET-OPT B3：term_open 携带初始窗口尺寸，agent 以 PTY 启动 shell
	if err := ac.send(map[string]any{"type": "term_open", "id": termID, "cols": cols, "rows": rows}); err != nil {
		m.hub.mu.Lock()
		delete(m.hub.terms, termID)
		m.hub.mu.Unlock()
		return
	}
	defer func() {
		_ = ac.send(map[string]any{"type": "term_close", "id": termID})
		m.hub.mu.Lock()
		delete(m.hub.terms, termID)
		m.hub.mu.Unlock()
	}()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			mt, msg, err := ws.ReadMessage()
			if err != nil {
				return
			}
			// 前端 JSON 帧：input（含留痕）/ resize（窗口尺寸转发给 agent PTY）；
			// 其他内容按旧协议裸字符串输入兜底
			var fm struct {
				Type string `json:"type"`
				Data string `json:"data"`
				Cols uint16 `json:"cols"`
				Rows uint16 `json:"rows"`
			}
			if mt == websocket.TextMessage && bytes.HasPrefix(msg, []byte(`{"type":"`)) &&
				json.Unmarshal(msg, &fm) == nil && (fm.Type == "input" || fm.Type == "resize") {
				switch fm.Type {
				case "input":
					_ = ac.send(map[string]any{"type": "term_in", "id": termID, "data": base64.StdEncoding.EncodeToString([]byte(fm.Data))})
					rec.Feed(fm.Data)
				case "resize":
					_ = ac.send(map[string]any{"type": "term_resize", "id": termID, "cols": fm.Cols, "rows": fm.Rows})
				}
				continue
			}
			data := base64.StdEncoding.EncodeToString(msg)
			_ = ac.send(map[string]any{"type": "term_in", "id": termID, "data": data})
			rec.Feed(string(msg))
		}
	}()
	select {
	case <-done:
	case <-time.After(6 * time.Hour):
	}
}

func parseIntDefault(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil && n > 0 && n < 500 {
		return n
	}
	return def
}
