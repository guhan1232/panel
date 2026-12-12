// Package dashboard 系统监控仪表盘：后台采样器 + 内存环形历史 + REST 查询。
package dashboard

import (
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/modules/node"
)

const (
	interval     = 3 * time.Second
	slowInterval = 10 * time.Second // 进程/磁盘/主机信息慢采样周期（NET-OPT P1-1）
	historyLen   = 600              // ≈ 30 分钟
)

// Sample 一次系统采样。
type Sample struct {
	Time     int64   `json:"time"`
	CPU      float64 `json:"cpu"`       // CPU 占用 %
	MemPct   float64 `json:"mem_pct"`   // 内存占用 %
	MemUsed  uint64  `json:"mem_used"`  // 字节
	MemTotal uint64  `json:"mem_total"` // 字节
	Recv     uint64  `json:"recv"`      // 网络接收 B/s
	Sent     uint64  `json:"sent"`      // 网络发送 B/s
	Load1    float64 `json:"load1"`     // 1 分钟负载
}

type DiskInfo struct {
	Mount   string  `json:"mount"`
	Fs      string  `json:"fs"`
	Total   uint64  `json:"total"`
	Used    uint64  `json:"used"`
	UsedPct float64 `json:"used_pct"`
}

type ProcInfo struct {
	PID    int32   `json:"pid"`
	Name   string  `json:"name"`
	CPU    float64 `json:"cpu"`
	MemPct float32 `json:"mem_pct"`
}

type Module struct {
	mu          sync.Mutex
	history     []Sample
	lastNet     gnet.IOCountersStat
	lastNetTime time.Time
	// NET-OPT P1-1（D1/D2）：慢采样快照——进程枚举/挂载点用量/主机信息后台低频刷新，
	// summary 接口只读内存快照，不再每 3s 全量枚举进程 + 读取全部挂载点
	disks    []DiskInfo
	procs    []ProcInfo
	hostInfo *host.InfoStat
	db       *gorm.DB // 可选：用于远程节点指标查询
}

func New(db *gorm.DB) *Module {
	m := &Module{db: db}
	go m.run()
	go m.runSlow()
	return m
}

func (m *Module) run() {
	for {
		s := m.sample()
		m.mu.Lock()
		m.history = append(m.history, s)
		if len(m.history) > historyLen {
			m.history = m.history[len(m.history)-historyLen:]
		}
		m.mu.Unlock()
		time.Sleep(interval)
	}
}

func (m *Module) runSlow() {
	for {
		m.refreshSlow()
		time.Sleep(slowInterval)
	}
}

func (m *Module) refreshSlow() {
	var disks []DiskInfo
	if parts, err := disk.Partitions(false); err == nil {
		seen := map[string]bool{}
		for _, p := range parts {
			if seen[p.Mountpoint] {
				continue
			}
			seen[p.Mountpoint] = true
			if u, err := disk.Usage(p.Mountpoint); err == nil && u.Total > 0 {
				disks = append(disks, DiskInfo{
					Mount: p.Mountpoint, Fs: p.Fstype,
					Total: u.Total, Used: u.Used, UsedPct: u.UsedPercent,
				})
			}
		}
	}
	procs := m.topProcesses()
	hi, _ := host.Info()
	m.mu.Lock()
	m.disks, m.procs, m.hostInfo = disks, procs, hi
	m.mu.Unlock()
}

func (m *Module) sample() Sample {
	s := Sample{Time: time.Now().Unix()}
	if p, err := cpu.Percent(0, false); err == nil && len(p) > 0 {
		s.CPU = p[0]
	}
	if vm, err := mem.VirtualMemory(); err == nil {
		s.MemPct = vm.UsedPercent
		s.MemUsed = vm.Used
		s.MemTotal = vm.Total
	}
	if n, err := gnet.IOCounters(false); err == nil && len(n) > 0 {
		now := time.Now()
		if !m.lastNetTime.IsZero() {
			if dt := now.Sub(m.lastNetTime).Seconds(); dt > 0 {
				dRecv := int64(n[0].BytesRecv - m.lastNet.BytesRecv)
				dSent := int64(n[0].BytesSent - m.lastNet.BytesSent)
				if dRecv < 0 {
					dRecv = 0
				}
				if dSent < 0 {
					dSent = 0
				}
				s.Recv = uint64(float64(dRecv) / dt)
				s.Sent = uint64(float64(dSent) / dt)
			}
		}
		m.lastNet = n[0]
		m.lastNetTime = now
	}
	if l, err := load.Avg(); err == nil {
		s.Load1 = l.Load1
	}
	return s
}

func (m *Module) Register(api gin.IRouter) {
	api.GET("/dashboard/summary", m.summary)
}

func (m *Module) summary(c *gin.Context) {
	// 远程节点模式：?node=<id> 时从 node_metrics 取最近 120 条（15s 采样 ≈ 30 分钟）
	if nodeID, err := strconv.Atoi(c.Query("node")); err == nil && nodeID > 0 && m.db != nil {
		m.summaryRemote(c, uint(nodeID))
		return
	}
	// NET-OPT P1-1（D3）：增量历史——请求带 since（客户端已有最后一条的 time）时
	// 只返回之后的点，不再每次重复下发全部 120 点（约 18KB）。不带 since 时
	// 保持原行为（最近 120 点），兼容旧客户端/首次加载。
	var since int64
	if s := c.Query("since"); s != "" {
		if ts, err := strconv.ParseInt(s, 10, 64); err == nil && ts > 0 {
			since = ts
		}
	}
	m.mu.Lock()
	h := append([]Sample(nil), m.history...)
	current := lastOf(m.history)
	disks, procs, hi := m.disks, m.procs, m.hostInfo
	m.mu.Unlock()
	if since > 0 {
		filtered := make([]Sample, 0, len(h))
		for _, s := range h {
			if s.Time > since {
				filtered = append(filtered, s)
			}
		}
		h = filtered
	} else if len(h) > 120 {
		h = h[len(h)-120:]
	}

	// NET-OPT P1-1（D2）：内存详情直接取最新采样（快照里有），不再重复读 VirtualMemory
	core.OK(c, gin.H{
		"host":      hi,
		"current":   current,
		"history":   h,
		"disks":     disks,
		"procs":     procs,
		"mem_used":  current.MemUsed,
		"mem_total": current.MemTotal,
	})
}

func lastOf(h []Sample) Sample {
	if len(h) == 0 {
		return Sample{Time: time.Now().Unix()}
	}
	return h[len(h)-1]
}

// Current 暴露最新一次采样指标（供告警引擎等模块消费）：
// 返回 CPU%、内存%、磁盘（/ 挂载点）%、1 分钟负载。
func (m *Module) Current() (cpuPct, memPct, diskPct, load1 float64) {
	m.mu.Lock()
	s := lastOf(m.history)
	m.mu.Unlock()
	cpuPct, memPct, load1 = s.CPU, s.MemPct, s.Load1
	if u, err := disk.Usage("/"); err == nil && u.Total > 0 {
		diskPct = u.UsedPercent
	}
	return
}

func (m *Module) topProcesses() []ProcInfo {
	procs, err := process.Processes()
	if err != nil {
		return nil
	}
	list := make([]ProcInfo, 0, len(procs))
	for _, p := range procs {
		cp, err1 := p.CPUPercent()
		name, _ := p.Name()
		if err1 != nil || (cp == 0 && name == "") {
			continue
		}
		mp, _ := p.MemoryPercent()
		list = append(list, ProcInfo{PID: p.Pid, Name: name, CPU: cp, MemPct: mp})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CPU > list[j].CPU })
	if len(list) > 10 {
		list = list[:10]
	}
	return list
}

// summaryRemote 远程节点仪表盘数据：node_metrics 映射为 Sample 结构（字段名一致）。
// 支持增量：?since=<unix 秒> 时只返回该时刻之后的点（NET-OPT D3）。
func (m *Module) summaryRemote(c *gin.Context, nodeID uint) {
	q := m.db.Where("node_id = ?", nodeID)
	if s := c.Query("since"); s != "" {
		if ts, err := strconv.ParseInt(s, 10, 64); err == nil && ts > 0 {
			q = q.Where("time > ?", time.Unix(ts, 0))
		}
	}
	var rows []node.NodeMetric
	q.Order("time DESC").Limit(120).Find(&rows)
	history := make([]Sample, 0, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		history = append(history, Sample{
			Time:     r.Time.Unix(),
			CPU:      r.CPU,
			MemPct:   r.MemPct,
			MemUsed:  r.MemUsed,
			MemTotal: r.MemTotal,
			Recv:     r.Recv,
			Sent:     r.Sent,
			Load1:    r.Load1,
		})
	}
	var nodeName string
	m.db.Model(&node.Node{}).Select("name").Where("id = ?", nodeID).Scan(&nodeName)
	core.OK(c, gin.H{
		"host":      gin.H{"hostname": nodeName, "remote": true},
		"current":   lastOf(history),
		"history":   history,
		"disks":     []DiskInfo{},
		"procs":     []ProcInfo{},
		"mem_used":  lastOf(history).MemUsed,
		"mem_total": lastOf(history).MemTotal,
	})
}
