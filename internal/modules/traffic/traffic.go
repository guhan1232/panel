// Package traffic 网站访问流量统计。
// 数据源：面板托管的 Nginx 站点访问日志（/var/log/nginx/hanyuxin_<site>.access.log，
// 默认 combined 格式），每分钟增量解析；按「站点×天」与「站点×IP」聚合落库；
// IP 归属地复用 internal/ipinfo（在线 API，自带缓存），后台限量补全。
// 入口：系统设置 → 网站流量（默认开启，Setting key: traffic_enabled）。
package traffic

import (
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// KEnabled 流量统计开关的 Setting 键（"1"=开启（默认）/"0"=关闭）。
const KEnabled = "traffic_enabled"

// SiteTrafficDaily 站点按天流量汇总（趋势图与总量；永久保留，体量 = 站点数 × 天数）。
type SiteTrafficDaily struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Site      string    `gorm:"size:64;uniqueIndex:idx_traffic_day_site" json:"site"`
	Day       string    `gorm:"size:10;uniqueIndex:idx_traffic_day_site" json:"day"` // YYYY-MM-DD（按日志时间所在天）
	PV        int64     `json:"pv"`
	UV        int64     `json:"uv"` // 当日活跃 IP 数（按独立日访客集合去重）
	BytesSent int64     `json:"bytes_sent"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SiteTrafficIP 站点×IP 滚动累计（访问次数/归属地；90 天未访问自动清理）。
type SiteTrafficIP struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Site      string    `gorm:"size:64;uniqueIndex:idx_traffic_ip_site" json:"site"`
	IP        string    `gorm:"size:64;uniqueIndex:idx_traffic_ip_site" json:"ip"`
	Hits      int64     `json:"hits"`
	BytesSent int64     `json:"bytes_sent"`
	FirstAt   time.Time `json:"first_at"`
	LastAt    time.Time `gorm:"index:idx_traffic_ip_last" json:"last_at"`
	LastDay   string    `gorm:"size:10;index" json:"last_day"` // 最近访问所在天（不用于计算 UV）
	Country   string    `gorm:"size:64" json:"country"`
	Province  string    `gorm:"size:64" json:"province"`
	City      string    `gorm:"size:64" json:"city"`
	District  string    `gorm:"size:64" json:"district"`
	ISP       string    `gorm:"size:128" json:"isp"`
	LocDone   bool      `json:"-"` // 归属地已至少查询过一次（成败均计，避免失败 IP 反复重查）
	UpdatedAt time.Time `json:"updated_at"`
}

// SiteTrafficVisitor 每日 UV 的持久去重集合，与滚动 IP 明细独立保留。
// 旧版本已丢失的历史日访客集合无法反推，迁移只补可确定的 last_day。
// OBS-02 封存语义：最近 visitorLateDays 天为活跃窗口（集合保留、去重精确）；
// 窗口外的天已封存——UV 已在日汇总定稿，集合行由清理任务分批回收，
// 封存天的新到日志只累计 PV/字节，不再插入去重行（见 collector.flushLocked）。
type SiteTrafficVisitor struct {
	Site string `gorm:"primaryKey;size:64"`
	Day  string `gorm:"primaryKey;size:10;index:idx_traffic_visitor_day"` // 清理按 day 范围扫描（主键 site 前导无法服务该查询）
	IP   string `gorm:"primaryKey;size:64"`
}

// TrafficOffset 日志增量解析进度，与统计在同一事务内提交。
type TrafficOffset struct {
	Path    string    `gorm:"primaryKey;size:256" json:"path"`
	Offset  int64     `json:"offset"`
	Inode   uint64    `json:"inode"`            // Linux 下校验文件轮转（Windows 恒 0，退化为 size 判断）
	Anchor  string    `gorm:"size:64" json:"-"` // offset 前 128 字节的指纹，辅助识别截断后快速增长
	Updated time.Time `json:"updated"`
}

// siteRef sites 表的轻量只读映射（只取需要的列，避免 import website 模块）。
type siteRef struct {
	Name string `gorm:"column:name"`
}

// Module 流量统计模块。
type Module struct {
	db   *gorm.DB
	stop chan struct{}

	running  atomic.Bool  // collectAll 防重入（ticker 与手动刷新并发）
	lastScan atomic.Int64 // 最近一次完整解析的 unix 时间

	mu      sync.Mutex
	buf     map[aggKey]*aggVal       // 待提交统计，失败后保留重试
	offsets map[string]TrafficOffset // 与 buf 对应的完整行进度

	locQueue chan string // 待补全归属地的 IP（非阻塞入队，满了丢弃）
}

// New 创建流量统计模块。
func New(db *gorm.DB) *Module {
	return &Module{db: db, stop: make(chan struct{})}
}

// Start 迁移数据表并启动采集循环（默认开启）。
func (m *Module) Start() error {
	if err := m.migrate(); err != nil {
		return err
	}
	if core.GetSetting(m.db, KEnabled) == "" {
		if err := core.SetSetting(m.db, KEnabled, "1"); err != nil {
			return err
		}
	}
	m.mu.Lock()
	m.buf = map[aggKey]*aggVal{}
	m.mu.Unlock()
	m.locQueue = make(chan string, 4096)
	go m.loop()
	go m.locWorker()
	go m.cleanLoop()
	return nil
}

func (m *Module) migrate() error {
	return m.db.Transaction(func(tx *gorm.DB) error {
		newVisitors := !tx.Migrator().HasTable(&SiteTrafficVisitor{})
		if err := tx.AutoMigrate(&SiteTrafficDaily{}, &SiteTrafficIP{}, &SiteTrafficVisitor{}, &TrafficOffset{}); err != nil {
			return err
		}
		if newVisitors {
			// 只补旧版仍可证明的日访客，不伪造已经丢失的历史集合，也不清零原汇总。
			return tx.Exec(`INSERT INTO site_traffic_visitors (site, day, ip)
				SELECT site, last_day, ip FROM site_traffic_ips WHERE last_day <> ''`).Error
		}
		return nil
	})
}

// Enabled 统计是否开启（默认开）。
func (m *Module) Enabled() bool { return core.GetSetting(m.db, KEnabled) != "0" }

// ---- API 路由 ----

func (m *Module) Register(api gin.IRouter) {
	g := api.Group("/traffic")
	g.GET("/summary", m.summary)
	g.GET("/ips", m.ips)
	g.GET("/status", m.status)
}

// RegisterWrite 写操作路由（需读写权限组）。
func (m *Module) RegisterWrite(api gin.IRouter) {
	g := api.Group("/traffic")
	g.POST("/enabled", m.setEnabled)
	g.POST("/refresh", m.refresh)
}

// ---- Handlers ----

// daySeries 一天的汇总值（多站点合并）。
type daySeries struct {
	PV    int64 `json:"pv"`
	UV    int64 `json:"uv"`
	Bytes int64 `json:"bytes"`
}

// summary GET /traffic/summary?site=<all|name>&days=14
// 返回趋势序列 + 今日 + 累计总量（累计 UV 取 IP 表独立 IP 数，不受跨天重复影响）。
func (m *Module) summary(c *gin.Context) {
	site := c.DefaultQuery("site", "all")
	days, _ := strconv.Atoi(c.DefaultQuery("days", "14"))
	if days < 1 || days > 90 {
		days = 14
	}
	now := time.Now()
	startDay := now.AddDate(0, 0, -(days - 1)).Format("2006-01-02")

	q := m.db.Model(&SiteTrafficDaily{}).Where("day >= ?", startDay)
	if site != "all" {
		q = q.Where("site = ?", site)
	}
	var rows []SiteTrafficDaily
	if err := q.Find(&rows).Error; err != nil {
		core.Err(c, 500, "查询汇总失败")
		return
	}
	byDay := map[string]*daySeries{}
	for i := range rows {
		s, ok := byDay[rows[i].Day]
		if !ok {
			s = &daySeries{}
			byDay[rows[i].Day] = s
		}
		s.PV += rows[i].PV
		s.UV += rows[i].UV
		s.Bytes += rows[i].BytesSent
	}
	series := make([]daySeries, 0, days)
	dayList := make([]string, 0, days)
	for i := days - 1; i >= 0; i-- {
		d := now.AddDate(0, 0, -i).Format("2006-01-02")
		dayList = append(dayList, d)
		if s, ok := byDay[d]; ok {
			series = append(series, *s)
		} else {
			series = append(series, daySeries{})
		}
	}

	tq := m.db.Model(&SiteTrafficDaily{}).Where("day = ?", now.Format("2006-01-02"))
	pq := m.db.Model(&SiteTrafficDaily{})
	if site != "all" {
		tq = tq.Where("site = ?", site)
		pq = pq.Where("site = ?", site)
	}
	var today daySeries
	if err := tq.Select("COALESCE(SUM(pv),0) as pv, COALESCE(SUM(uv),0) as uv, COALESCE(SUM(bytes_sent),0) as bytes").Scan(&today).Error; err != nil {
		core.Err(c, 500, "查询今日汇总失败")
		return
	}
	var totalPV, totalBytes int64
	if err := pq.Select("COALESCE(SUM(pv),0), COALESCE(SUM(bytes_sent),0)").Row().Scan(&totalPV, &totalBytes); err != nil {
		core.Err(c, 500, "查询累计失败")
		return
	}
	ipq := m.db.Model(&SiteTrafficIP{})
	if site != "all" {
		ipq = ipq.Where("site = ?", site)
	}
	var totalIPs int64
	_ = ipq.Count(&totalIPs).Error

	// 有过流量的站点列表（前端选择器）
	var siteNames []string
	_ = m.db.Model(&SiteTrafficDaily{}).Distinct().Pluck("site", &siteNames)

	core.OK(c, gin.H{
		"enabled":   m.Enabled(),
		"days":      dayList,
		"series":    series,
		"today":     today,
		"total":     gin.H{"pv": totalPV, "bytes": totalBytes, "ips": totalIPs},
		"sites":     siteNames,
		"last_scan": m.lastScanTime(),
	})
}

// ips GET /traffic/ips?site=<all|name>&page=1&size=20&sort=<hits|last_at|bytes>&q=<IP 模糊>
func (m *Module) ips(c *gin.Context) {
	site := c.DefaultQuery("site", "all")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}
	sortBy := c.DefaultQuery("sort", "hits")
	if sortBy != "hits" && sortBy != "last_at" && sortBy != "bytes" {
		sortBy = "hits"
	}
	q := m.db.Model(&SiteTrafficIP{})
	if site != "all" {
		q = q.Where("site = ?", site)
	}
	if kw := c.Query("q"); kw != "" {
		q = q.Where("ip LIKE ?", "%"+kw+"%")
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		core.Err(c, 500, "查询失败")
		return
	}
	order := map[string]string{"hits": "hits DESC", "bytes": "bytes_sent DESC", "last_at": "last_at DESC"}[sortBy]
	var rows []SiteTrafficIP
	if err := q.Order(order).Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		core.Err(c, 500, "查询失败")
		return
	}
	items := make([]gin.H, 0, len(rows))
	for i := range rows {
		// 归属地未就绪的行异步补全（不阻塞响应）
		if !rows[i].LocDone {
			m.enqueueLoc(rows[i].IP)
		}
		items = append(items, gin.H{
			"site":       rows[i].Site,
			"ip":         rows[i].IP,
			"hits":       rows[i].Hits,
			"bytes_sent": rows[i].BytesSent,
			"first_at":   rows[i].FirstAt.Format("2006-01-02 15:04:05"),
			"last_at":    rows[i].LastAt.Format("2006-01-02 15:04:05"),
			"ip_location": gin.H{
				"country":  rows[i].Country,
				"province": rows[i].Province,
				"city":     rows[i].City,
				"district": rows[i].District,
				"isp":      rows[i].ISP,
			},
		})
	}
	core.OK(c, gin.H{"total": total, "items": items})
}

// status GET /traffic/status —— 开关/最近解析时间/待补全数量。
func (m *Module) status(c *gin.Context) {
	var ipCount int64
	_ = m.db.Model(&SiteTrafficIP{}).Count(&ipCount).Error
	core.OK(c, gin.H{
		"enabled":     m.Enabled(),
		"last_scan":   m.lastScanTime(),
		"ips":         ipCount,
		"pending_loc": len(m.locQueue),
	})
}

// setEnabled POST /traffic/enabled {"enabled": bool}
func (m *Module) setEnabled(c *gin.Context) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Enabled == nil {
		core.BindErr(c, err)
		return
	}
	v := "0"
	if *body.Enabled {
		v = "1"
	}
	if err := core.SetSetting(m.db, KEnabled, v); err != nil {
		core.Err(c, 500, "保存失败")
		return
	}
	core.OK(c, gin.H{"enabled": *body.Enabled})
}

// refresh POST /traffic/refresh —— 立即解析一轮（正在解析时直接返回最近时间）。
func (m *Module) refresh(c *gin.Context) {
	m.collectAll()
	core.OK(c, gin.H{"last_scan": m.lastScanTime()})
}

// lastScanTime 最近一次解析时间（ISO 串；未解析返回空）。
func (m *Module) lastScanTime() string {
	ts := m.lastScan.Load()
	if ts == 0 {
		return ""
	}
	return time.Unix(ts, 0).Format("2006-01-02 15:04:05")
}
