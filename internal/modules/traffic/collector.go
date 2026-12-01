package traffic

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"cnb.cool/hanyuxin/panel/internal/ipinfo"
)

const (
	scanInterval = time.Minute  // 采集周期
	maxBackfill  = 10 << 20     // 首次开启最多回读 10MB，避免历史大日志拖慢
	bufMax       = 250000       // 聚合缓冲上限（极端扫描场景中途落库）
	locBatch     = 8            // 归属地每轮批量查询数（每 2s 一轮 ≈ 240/分钟上限）
	locParallel  = 4            // 归属地查询并发
	ipRetention  = 90 * 24 * time.Hour // IP 明细保留时长
)

// aggKey 聚合缓冲键：站点 × IP。
type aggKey struct {
	site string
	ip   string
}

// aggVal 缓冲值。
type aggVal struct {
	pv    int64
	bytes int64
	last  time.Time
	day   string // last 所在天（YYYY-MM-DD）
}

// loop 主循环：每分钟采集一轮并落库。
func (m *Module) loop() {
	ticker := time.NewTicker(scanInterval)
	defer ticker.Stop()
	m.collectAll() // 启动即采一次
	for {
		select {
		case <-m.stop:
			return
		case <-ticker.C:
			m.collectAll()
		}
	}
}

// collectAll 采集全部启用站点的日志并 flush（防重入；开关关闭时空转）。
func (m *Module) collectAll() {
	if !m.running.CompareAndSwap(false, true) {
		return
	}
	defer m.running.Store(false)
	if !m.Enabled() {
		return
	}
	var sites []siteRef
	if err := m.db.Table("sites").
		Select("name").
		Where("enabled = 1 AND (system = 0 OR system IS NULL)").
		Find(&sites).Error; err != nil {
		slog.Warn("traffic: 读取站点列表失败", "err", err)
		return
	}
	for _, s := range sites {
		if _, err := m.collectSite(s.Name); err != nil {
			slog.Debug("traffic: 解析站点日志失败", "site", s.Name, "err", err)
		}
	}
	m.flush()
	m.lastScan.Store(time.Now().Unix())
}

// collectSite 增量解析单个站点日志并写入聚合缓冲；返回本次解析行数。
func (m *Module) collectSite(site string) (int, error) {
	path := fmt.Sprintf("/var/log/nginx/hanyuxin_%s.access.log", site)
	st, err := os.Stat(path)
	if err != nil {
		return 0, err // 站点无日志（Nginx 未启用或尚无访问）
	}
	if st.IsDir() {
		return 0, fmt.Errorf("%s 是目录", path)
	}

	var off TrafficOffset
	first := true
	if err := m.db.First(&off, "path = ?", path).Error; err == nil {
		first = false
	}
	inode := fileInode(st)
	newOff := off.Offset
	if first {
		newOff = st.Size() - maxBackfill
		if newOff < 0 {
			newOff = 0
		}
	} else if rotated(off, st.Size(), inode) {
		newOff = 0 // 日志轮转（截断/新文件）：从头重读
	}
	if st.Size() == newOff {
		return 0, nil
	}
	if st.Size() < newOff {
		newOff = 0
	}

	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	const chunk = 64 << 10
	parsed, consumed := 0, newOff
	buf := make([]byte, chunk)
	var pending []byte // 跨 chunk 的半行
	for consumed < st.Size() {
		n := int64(chunk)
		if remain := st.Size() - consumed; remain < n {
			n = remain
		}
		if _, err := f.ReadAt(buf[:n], consumed); err != nil && err != io.EOF {
			return parsed, err
		}
		data := append(pending, buf[:n]...)
		consumed += n
		// 末尾若是半行，保留到下一 chunk
		if consumed < st.Size() {
			if i := lastNewline(data); i >= 0 {
				pending = append([]byte(nil), data[i+1:]...)
				data = data[:i]
			} else {
				pending = append([]byte(nil), data...)
				continue
			}
		} else {
			pending = nil
		}
		parsed += m.ingest(site, data)
		if m.buffered() >= bufMax {
			m.flush() // 极端场景中途落库防内存膨胀
		}
	}
	if consumed > newOff {
		if err := m.saveOffset(path, consumed, inode); err != nil {
			slog.Warn("traffic: 保存解析进度失败", "path", path, "err", err)
		}
	}
	return parsed, nil
}

// ingest 解析一批完整日志行，写入聚合缓冲。
func (m *Module) ingest(site string, data []byte) int {
	count := 0
	m.mu.Lock()
	defer m.mu.Unlock()
	for len(data) > 0 {
		var line []byte
		if i := lastNewline(data); i >= 0 {
			line = data[:i]
			data = data[i+1:]
		} else {
			line, data = data, nil
		}
		if len(line) == 0 {
			continue
		}
		ll, ok := parseCombined(string(line))
		if !ok {
			continue
		}
		k := aggKey{site: site, ip: ll.ip}
		v := m.buf[k]
		if v == nil {
			v = &aggVal{}
			m.buf[k] = v
		}
		v.pv++
		v.bytes += ll.bytes
		if ll.at.After(v.last) {
			v.last = ll.at
			v.day = ll.day
		}
		count++
	}
	return count
}

// lastNewline 返回 data 中最后一个 \n 下标（-1 无）。
func lastNewline(data []byte) int {
	for i := len(data) - 1; i >= 0; i-- {
		if data[i] == '\n' {
			return i
		}
	}
	return -1
}

// rotated 是否发生日志轮转：inode 变化（Linux），或文件大小回退到 offset 之前（截断/新文件）。
func rotated(off TrafficOffset, size int64, inode uint64) bool {
	if off.Inode != 0 && inode != 0 && off.Inode != inode {
		return true
	}
	return size < off.Offset
}

func (m *Module) saveOffset(path string, offset int64, inode uint64) error {
	return m.db.Save(&TrafficOffset{Path: path, Offset: offset, Inode: inode, Updated: time.Now()}).Error
}

func (m *Module) buffered() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.buf)
}

// flush 把聚合缓冲落库：IP 明细批量 upsert + 日汇总 upsert + UV 重算 + 新 IP 入归属地队列。
func (m *Module) flush() {
	m.mu.Lock()
	if len(m.buf) == 0 {
		m.mu.Unlock()
		return
	}
	buf := m.buf
	m.buf = map[aggKey]*aggVal{}
	m.mu.Unlock()

	now := time.Now()
	ipRows := make([]SiteTrafficIP, 0, len(buf))
	type dayKey struct{ site, day string }
	dayRows := map[dayKey]*SiteTrafficDaily{}
	for k, v := range buf {
		day := v.day
		if day == "" {
			day = v.last.Format("2006-01-02")
		}
		ipRows = append(ipRows, SiteTrafficIP{
			Site: k.site, IP: k.ip,
			Hits: v.pv, BytesSent: v.bytes,
			FirstAt: v.last, LastAt: v.last, LastDay: day,
			UpdatedAt: now,
		})
		dk := dayKey{k.site, day}
		dr, ok := dayRows[dk]
		if !ok {
			dr = &SiteTrafficDaily{Site: k.site, Day: day, UpdatedAt: now}
			dayRows[dk] = dr
		}
		dr.PV += v.pv
		dr.BytesSent += v.bytes
	}

	// IP 明细：存在则累加次数/流量并刷新最近访问，不存在则插入（FirstAt 保留首次）
	if err := m.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "site"}, {Name: "ip"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"hits":       gorm.Expr("hits + excluded.hits"),
			"bytes_sent": gorm.Expr("bytes_sent + excluded.bytes_sent"),
			"last_at":    gorm.Expr("excluded.last_at"),
			"last_day":   gorm.Expr("excluded.last_day"),
			"updated_at": now,
		}),
	}).CreateInBatches(ipRows, 200).Error; err != nil {
		slog.Warn("traffic: 写入 IP 明细失败", "err", err)
	}

	// 日汇总：累加 PV/字节
	daily := make([]SiteTrafficDaily, 0, len(dayRows))
	for _, dr := range dayRows {
		daily = append(daily, *dr)
	}
	if len(daily) > 0 {
		if err := m.db.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "site"}, {Name: "day"}},
			DoUpdates: clause.Assignments(map[string]interface{}{
				"pv":         gorm.Expr("pv + excluded.pv"),
				"bytes_sent": gorm.Expr("bytes_sent + excluded.bytes_sent"),
				"updated_at": now,
			}),
		}).CreateInBatches(daily, 200).Error; err != nil {
			slog.Warn("traffic: 写入日汇总失败", "err", err)
		}
		// UV 重算（只影响本次涉及的天；跨天历史不被回溯改写）
		for _, dr := range daily {
			m.db.Model(&SiteTrafficDaily{}).Where("site = ? AND day = ?", dr.Site, dr.Day).
				Update("uv", m.db.Model(&SiteTrafficIP{}).Select("count(*)").Where("site = ? AND last_day = ?", dr.Site, dr.Day))
		}
		// 新 IP 入归属地补全队列（worker 内部按 LocDone 去重）
		for _, r := range ipRows {
			m.enqueueLoc(r.IP)
		}
	}
}

// enqueueLoc 非阻塞入队待补全 IP（队满丢弃，后续访问会再次入队）。
func (m *Module) enqueueLoc(ip string) {
	if ip == "" || m.locQueue == nil {
		return
	}
	select {
	case m.locQueue <- ip:
	default:
	}
}

// drainLoc 非阻塞取出至多 n 个待查 IP（同轮去重）。
func (m *Module) drainLoc(n int) []string {
	out := make([]string, 0, n)
	seen := map[string]bool{}
	for len(out) < n {
		select {
		case ip := <-m.locQueue:
			if !seen[ip] {
				seen[ip] = true
				out = append(out, ip)
			}
		default:
			return out
		}
	}
	return out
}

// locWorker 后台限量查询 IP 归属地（复用 ipinfo 在线 API 与其缓存/负缓存/并发合并）。
func (m *Module) locWorker() {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-ticker.C:
			batch := m.drainLoc(locBatch)
			if len(batch) == 0 {
				continue
			}
			var wg sync.WaitGroup
			sem := make(chan struct{}, locParallel)
			for _, ip := range batch {
				wg.Add(1)
				go func(ip string) {
					defer wg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					m.resolveLoc(ip)
				}(ip)
			}
			wg.Wait()
		}
	}
}

// resolveLoc 查询单个 IP 归属地并写库；无论成败标记 LocDone，避免失败 IP 反复重查。
func (m *Module) resolveLoc(ip string) {
	var row SiteTrafficIP
	if err := m.db.Where("ip = ? AND loc_done = 0", ip).First(&row).Error; err != nil {
		return // 已处理过或记录被清理
	}
	info := ipinfo.Lookup(ip)
	updates := map[string]interface{}{
		"country":  info.Country,
		"province": info.Province,
		"city":     info.City,
		"district": info.District,
		"isp":      info.ISP,
		"loc_done": true,
	}
	if err := m.db.Model(&SiteTrafficIP{}).Where("ip = ?", ip).Updates(updates).Error; err != nil {
		slog.Warn("traffic: 写入归属地失败", "ip", ip, "err", err)
	}
}

// cleanLoop 每日清理 90 天未访问的 IP 明细（日汇总体量小，永久保留）。
func (m *Module) cleanLoop() {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	m.cleanOnce()
	for {
		select {
		case <-m.stop:
			return
		case <-ticker.C:
			m.cleanOnce()
		}
	}
}

func (m *Module) cleanOnce() {
	cut := time.Now().Add(-ipRetention)
	if err := m.db.Where("last_at < ?", cut).Delete(&SiteTrafficIP{}).Error; err != nil {
		slog.Warn("traffic: 清理过期 IP 明细失败", "err", err)
	}
	// 回收已删除站点的解析进度（path = /var/log/nginx/hanyuxin_<name>.access.log）
	if err := m.db.Where("path NOT IN (SELECT '/var/log/nginx/hanyuxin_' || name || '.access.log' FROM sites)").
		Delete(&TrafficOffset{}).Error; err != nil {
		slog.Debug("traffic: 回收解析进度失败", "err", err)
	}
}
