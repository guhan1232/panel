package traffic

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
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
	scanInterval = time.Minute
	maxBackfill  = 10 << 20 // 首次开启最多回读 10MB，起点半行丢弃
	collectBatch = 64 << 10 // 只在完整行边界提交（单条长日志可超过此值）
	locBatch     = 8
	locParallel  = 4
	ipRetention  = 90 * 24 * time.Hour
)

// aggKey 显式日桶：同一 IP 跨天不能合并到最后一天。
type aggKey struct {
	site, ip, day string
}

type aggVal struct {
	pv, bytes   int64
	first, last time.Time
}

func (m *Module) loop() {
	ticker := time.NewTicker(scanInterval)
	defer ticker.Stop()
	m.collectAll()
	for {
		select {
		case <-m.stop:
			return
		case <-ticker.C:
			m.collectAll()
		}
	}
}

func (m *Module) collectAll() {
	if !m.running.CompareAndSwap(false, true) {
		return
	}
	defer m.running.Store(false)
	if !m.Enabled() {
		return
	}
	// 先提交上次失败的批次，即使该站点已停用/删除或日志已轮转也不丢弃。
	if err := m.flush(); err != nil {
		slog.Warn("traffic: 重试统计落库失败", "err", err)
		return
	}
	var sites []siteRef
	if err := m.db.Table("sites").Select("name").
		Where("enabled = 1 AND (system = 0 OR system IS NULL)").Find(&sites).Error; err != nil {
		slog.Warn("traffic: 读取站点列表失败", "err", err)
		return
	}
	ok := true
	for _, s := range sites {
		if _, err := m.collectSite(s.Name); err != nil && !os.IsNotExist(err) {
			ok = false
			slog.Warn("traffic: 采集站点日志失败", "site", s.Name, "err", err)
		}
	}
	if ok {
		m.lastScan.Store(time.Now().Unix())
	}
}

func (m *Module) collectSite(site string) (int, error) {
	return m.collectPath(site, fmt.Sprintf("/var/log/nginx/hanyuxin_%s.access.log", site))
}

// collectPath 固定已打开的文件和大小快照。只消费以换行结束的行；末尾半行
// 不记统计、不推进 offset，下轮从其起点重读。rename/inode 变化、截短或
// offset 前指纹变化均从新文件头开始，绝不把旧半行拼到新文件。
// 不追踪轮转归档：扫描前已被移走且尚未读过的内容、copytruncate 在两次扫描
// 之间被覆盖且指纹恰好相同的内容无法恢复；应保证采集周期内保留当前日志。
func (m *Module) collectPath(site, path string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.flushLocked(); err != nil {
		return 0, err
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if st.IsDir() {
		return 0, fmt.Errorf("%s 是目录", path)
	}
	var off TrafficOffset
	err = m.db.First(&off, "path = ?", path).Error
	first := errors.Is(err, gorm.ErrRecordNotFound)
	if err != nil && !first {
		return 0, err // 查询失败不能当作首次采集，否则会重复统计
	}
	inode := fileInode(st)
	start := off.Offset
	if first {
		start = max(int64(0), st.Size()-maxBackfill)
	} else if rotated(off, st.Size(), inode) {
		start = 0
	} else if off.Anchor != "" {
		anchor, err := offsetAnchor(f, start)
		if err != nil {
			return 0, err
		}
		if anchor != off.Anchor {
			start = 0 // copytruncate 后已重新增长，或无 inode 平台的文件替换
		}
	}
	reader := bufio.NewReader(io.NewSectionReader(f, start, st.Size()-start))
	pos := start
	// 回读窗口可能从行中间开始；若前一字节已是换行则不能丢掉完整首行。
	if first && start > 0 {
		var prev [1]byte
		if _, err := f.ReadAt(prev[:], start-1); err != nil {
			return 0, err
		}
		if prev[0] != '\n' {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				if err == io.EOF {
					return 0, nil
				}
				return 0, err
			}
			pos += int64(len(line))
		}
	}
	parsed := 0
	var batch []byte
	commit := func() error {
		if pos == start && len(batch) == 0 {
			return nil
		}
		anchor, err := offsetAnchor(f, pos)
		if err != nil {
			return err
		}
		parsed += m.ingestLocked(site, batch)
		if m.offsets == nil {
			m.offsets = make(map[string]TrafficOffset)
		}
		m.offsets[path] = TrafficOffset{Path: path, Offset: pos, Inode: inode, Anchor: anchor, Updated: time.Now()}
		if err := m.flushLocked(); err != nil {
			return err // buffer 与 offset 留在内存，下次先重试，不能重复读入
		}
		batch = batch[:0]
		start = pos
		return nil
	}
	for {
		line, readErr := reader.ReadBytes('\n')
		if readErr != nil {
			// ReadBytes 的 EOF 返回的是半行，即使 parseCombined 能匹配也不能计入。
			if err := commit(); err != nil {
				return parsed, err
			}
			if readErr == io.EOF {
				return parsed, nil
			}
			return parsed, readErr
		}
		batch = append(batch, line...)
		pos += int64(len(line))
		if len(batch) >= collectBatch {
			if err := commit(); err != nil {
				return parsed, err
			}
		}
	}
}

// offsetAnchor 校验已提交边界前的内容，不读取未完成的下一行。
func offsetAnchor(f *os.File, offset int64) (string, error) {
	data := make([]byte, min(offset, 128))
	if _, err := f.ReadAt(data, offset-int64(len(data))); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func (m *Module) ingest(site string, data []byte) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ingestLocked(site, data)
}

func (m *Module) ingestLocked(site string, data []byte) int {
	if m.buf == nil {
		m.buf = make(map[aggKey]*aggVal)
	}
	count := 0
	for {
		i := bytes.IndexByte(data, '\n') // 正向逐行，绝不使用最后一个换行合并多行
		if i < 0 {
			return count
		}
		line := data[:i]
		data = data[i+1:]
		ll, ok := parseCombined(string(line))
		if !ok {
			continue
		}
		k := aggKey{site: site, ip: ll.ip, day: ll.day}
		v := m.buf[k]
		if v == nil {
			v = &aggVal{first: ll.at, last: ll.at}
			m.buf[k] = v
		}
		v.pv++
		v.bytes += ll.bytes
		if ll.at.Before(v.first) {
			v.first = ll.at
		}
		if ll.at.After(v.last) {
			v.last = ll.at
		}
		count++
	}
}

func rotated(off TrafficOffset, size int64, inode uint64) bool {
	return off.Inode != 0 && inode != 0 && off.Inode != inode || size < off.Offset
}

func (m *Module) flush() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.flushLocked()
}

// flushLocked 一次事务提交统计、每日访客去重和完整行进度。
// 任何语句/提交失败都保留原缓冲；只有成功提交才清空和发送归属地查询。
func (m *Module) flushLocked() error {
	if len(m.buf) == 0 && len(m.offsets) == 0 {
		return nil
	}
	now := time.Now()
	err := trafficTransaction(m.db, func(tx *gorm.DB) error {
		type dayKey struct{ site, day string }
		days := make(map[dayKey]*SiteTrafficDaily)
		for k, v := range m.buf {
			row := SiteTrafficIP{Site: k.site, IP: k.ip, Hits: v.pv, BytesSent: v.bytes,
				FirstAt: v.first, LastAt: v.last, LastDay: k.day, UpdatedAt: now}
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "site"}, {Name: "ip"}},
				DoUpdates: clause.Assignments(map[string]interface{}{
					"hits": gorm.Expr("hits + excluded.hits"), "bytes_sent": gorm.Expr("bytes_sent + excluded.bytes_sent"),
					"first_at": gorm.Expr("MIN(first_at, excluded.first_at)"),
					"last_day": gorm.Expr("CASE WHEN excluded.last_at > last_at THEN excluded.last_day ELSE last_day END"),
					"last_at":  gorm.Expr("MAX(last_at, excluded.last_at)"), "updated_at": now,
				}),
			}).Create(&row).Error; err != nil {
				return err
			}
			visitor := SiteTrafficVisitor{Site: k.site, Day: k.day, IP: k.ip}
			res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&visitor)
			if res.Error != nil {
				return res.Error
			}
			dk := dayKey{k.site, k.day}
			if days[dk] == nil {
				days[dk] = &SiteTrafficDaily{Site: k.site, Day: k.day, UpdatedAt: now}
			}
			days[dk].PV += v.pv
			days[dk].BytesSent += v.bytes
			days[dk].UV += res.RowsAffected // 每日去重，与 IP 的 last_day 无关
		}
		for _, day := range days {
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "site"}, {Name: "day"}},
				DoUpdates: clause.Assignments(map[string]interface{}{
					"pv": gorm.Expr("pv + excluded.pv"), "bytes_sent": gorm.Expr("bytes_sent + excluded.bytes_sent"),
					"uv": gorm.Expr("uv + excluded.uv"), "updated_at": now,
				}),
			}).Create(day).Error; err != nil {
				return err
			}
		}
		for _, off := range m.offsets {
			if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&off).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for k := range m.buf {
		m.enqueueLoc(k.ip)
	}
	m.buf = nil
	m.offsets = nil
	return nil
}

// trafficTransaction 固定 SQLite 连接并显式控制事务。SQLite COMMIT 被延迟
// 约束拒绝后事务仍然存在；database/sql 的 Tx 此时已标记 done，Rollback 不再
// 到达驱动。使用同一连接执行 ROLLBACK，避免失败批次泄漏到后续请求。
func trafficTransaction(db *gorm.DB, fn func(*gorm.DB) error) error {
	return db.Connection(func(conn *gorm.DB) (err error) {
		tx := conn.Session(&gorm.Session{SkipDefaultTransaction: true})
		if err = tx.Exec("BEGIN").Error; err != nil {
			return err
		}
		committed := false
		defer func() {
			if !committed {
				err = errors.Join(err, tx.Exec("ROLLBACK").Error)
			}
		}()
		if err = fn(tx); err != nil {
			return err
		}
		err = tx.Exec("COMMIT").Error
		committed = err == nil
		return err
	})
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

func (m *Module) resolveLoc(ip string) {
	var row SiteTrafficIP
	if err := m.db.Where("ip = ? AND loc_done = 0", ip).First(&row).Error; err != nil {
		return
	}
	info := ipinfo.Lookup(ip)
	// OBS-04：区分成功与可重试失败——Lookup 短暂失败（远端超时/限流）返回空 Info
	// 且内部有短负缓存承担退避；此时不标记 loc_done，保留下次重试机会（恢复后
	// 最终补全）。私有地址由本地分类成功返回，不会反复外呼。
	if info.Empty() {
		return
	}
	updates := map[string]interface{}{
		"country": info.Country, "province": info.Province, "city": info.City,
		"district": info.District, "isp": info.ISP, "loc_done": true,
	}
	if err := m.db.Model(&SiteTrafficIP{}).Where("ip = ?", ip).Updates(updates).Error; err != nil {
		slog.Warn("traffic: 写入归属地失败", "ip", ip, "err", err)
	}
}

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
	m.mu.Lock()
	defer m.mu.Unlock()
	cut := time.Now().Add(-ipRetention)
	if err := m.db.Where("last_at < ?", cut).Delete(&SiteTrafficIP{}).Error; err != nil {
		slog.Warn("traffic: 清理过期 IP 明细失败", "err", err)
	}
	// 日访客去重记录与日汇总一同保留，迟到日志不能因清理而重复增加 UV。
	if err := m.db.Where("path NOT IN (SELECT '/var/log/nginx/hanyuxin_' || name || '.access.log' FROM sites)").
		Delete(&TrafficOffset{}).Error; err != nil {
		slog.Debug("traffic: 回收解析进度失败", "err", err)
	}
}
