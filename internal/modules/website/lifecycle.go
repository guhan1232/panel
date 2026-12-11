package website

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cnb.cool/hanyuxin/panel/internal/execx"
	"cnb.cool/hanyuxin/panel/internal/nginxcoord"
	"gorm.io/gorm"
)

// nginxLifecycleMu 从读取站点开始覆盖整个生命周期，而不是仅锁写文件。
// nginx -t/reload 会读取所有站点，故采用比单站点锁更强的全局串行化；
// 跨 Module 的容器反代入口也必须使用它。不能阻止面板外的配置编辑/服务操作。
// CLOUD-07：锁本体移至 internal/nginxcoord 与证书发布（cert 模块）共享——
// 证书落盘后的 reload 不再绕过站点编辑的候选配置校验窗口。
var nginxLifecycleMu = nginxcoord.LifecycleMu()

// siteRuntime 仅注入 I/O 边界；测试用临时目录和模拟命令，不调用真实 nginx。
// running 为 nginx 服务状态探测（nginxcoord.IsRunning 默认实现），测试注入替身。
// antimapDir 反测绘全局资产根目录（生产为空 = 固定路径 /etc/nginx/conf.d、
// /etc/nginx/snippets、/var/www/antimap 等；测试锚定临时目录）。
type siteRuntime struct {
	dir        string
	run        func(args ...string) error
	write      func(path string, data []byte, mode os.FileMode) error
	running    func() (running, known bool)
	antimapDir string
}

func (m *Module) siteRuntime() siteRuntime {
	r := siteRuntime{dir: confDir, run: runSiteNginx, write: atomicConfigWrite, running: nginxcoord.IsRunning}
	if m.runtime != nil {
		if m.runtime.dir != "" {
			r.dir = m.runtime.dir
		}
		if m.runtime.run != nil {
			r.run = m.runtime.run
		}
		if m.runtime.write != nil {
			r.write = m.runtime.write
		}
		if m.runtime.running != nil {
			r.running = m.runtime.running
		}
	}
	return r
}

func runSiteNginx(args ...string) error {
	out, code, err := execx.Run("website", 30*time.Second, "nginx", args...)
	if err != nil || code != 0 {
		return fmt.Errorf("nginx %s 失败(exit %d): %s (%v)", strings.Join(args, " "), code, strings.TrimSpace(out), err)
	}
	return nil
}

// atomicConfigWrite 先在同目录暂存、关闭并同步，成功后才替换目标；
// 暂存名不匹配 *.conf，不会被 nginx 加载。写入失败不截断旧配置。
func atomicConfigWrite(path string, data []byte, mode os.FileMode) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".site-stage-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	defer f.Close()
	if err = f.Chmod(mode); err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

type configSnapshot struct {
	path   string
	data   []byte
	mode   os.FileMode
	exists bool
}

func snapshotConfig(path string) (configSnapshot, error) {
	s := configSnapshot{path: path, mode: 0o644}
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	// 不悄悄替换软链接或特殊文件；无法可靠恢复的对象在改动前拒绝。
	if !st.Mode().IsRegular() {
		return s, fmt.Errorf("配置不是普通文件: %s", path)
	}
	s.data, err = os.ReadFile(path)
	s.mode, s.exists = st.Mode().Perm(), true
	return s, err
}

func removeConfig(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// applySiteConfig 的调用方必须持有 nginxLifecycleMu，并且在锁内读取站点。
// content=nil 表示删除；否则先用实际 nginx 上下文检查候选，再按 Enabled
// 写入 .conf/.conf.off，reload 成功后才提交 DB。disabled 候选仅在 -t 期间
// 临时占用 .conf，绝不以启用态 reload（普通 -t 不会检查 .off）。
// 这是同步失败补偿，不是跨进程崩溃的分布式事务；补偿失败明确返回待核验错误。
func (m *Module) applySiteConfig(s *Site, content *string, persist func(*gorm.DB) error) error {
	// CLOUD-14：导入站点首次经面板操作时原子接管原配置——原文件移出 conf 目录
	//（备份保留、nginx 不再加载），避免与面板 conf 的重复 server 块，此后停用/
	// 删除/编辑行为与面板站点一致。rename 失败时中止本次操作，原站保持不变。
	// 接管后 SourceFile 指向备份（含 .imported-backup- 标记，不再重复接管）。
	if s.SourceFile != "" && !strings.Contains(filepath.Base(s.SourceFile), ".imported-backup-") {
		if _, err := os.Stat(s.SourceFile); err == nil {
			backup := s.SourceFile + ".imported-backup-" + time.Now().Format("20060102150405")
			if err := os.Rename(s.SourceFile, backup); err != nil {
				return fmt.Errorf("接管原配置失败（%s → %s）: %v——已中止本次操作，原站保持不变", s.SourceFile, backup, err)
			}
			s.SourceFile = backup
			m.db.Model(s).Update("source_file", s.SourceFile)
			slog.Info("导入站点已接管原配置（原文件备份保留）", "site", s.Name, "backup", backup)
		}
	}
	r := m.siteRuntime()
	active := filepath.Join(r.dir, "hanyuxin_"+s.Name+".conf")
	inactive := active + ".off"
	format := filepath.Join(r.dir, logFormatFile)
	var snapshots []configSnapshot
	for _, path := range []string{active, inactive, format} {
		snapshot, err := snapshotConfig(path)
		if err != nil {
			return err
		}
		snapshots = append(snapshots, snapshot)
	}
	changed := make(map[string]bool)
	reloadAttempted := false
	rollback := func(cause error) error {
		var restoreErr error
		for _, snapshot := range snapshots {
			if !changed[snapshot.path] {
				continue
			}
			var err error
			if snapshot.exists {
				err = r.write(snapshot.path, snapshot.data, snapshot.mode)
			} else {
				err = removeConfig(snapshot.path)
			}
			restoreErr = errors.Join(restoreErr, err)
		}
		if restoreErr == nil && reloadAttempted {
			// reload 即使报告失败也可能已经发送信号；恢复旧文件后再次加载旧态。
			if running, known := r.running(); known && !running {
				// nginx 未运行：无运行态可恢复——文件已回到旧态，启动后自动
				// 加载旧配置。跳过补偿 reload（必败且报难懂的 invalid PID），
				// 不升级为"补偿失败需人工核验"。
				slog.Warn("补偿恢复时 nginx 未运行，跳过 reload（启动后自动加载旧配置）")
			} else if err := r.run("-t"); err != nil {
				restoreErr = err
			} else {
				restoreErr = r.run("-s", "reload")
			}
		}
		if restoreErr != nil {
			return errors.Join(cause, fmt.Errorf("补偿失败，数据库保持旧态，磁盘/运行态需人工核验: %w", restoreErr))
		}
		return fmt.Errorf("操作失败，已恢复原配置且未提交数据库: %w", cause)
	}
	write := func(path string, data []byte) error {
		changed[path] = true // 包含写入后才报错的 I/O，仍需补偿
		return r.write(path, data, 0o644)
	}
	remove := func(path string) error {
		changed[path] = true
		return removeConfig(path)
	}
	if content != nil {
		if !snapshots[2].exists {
			if err := write(format, []byte(logFormatContent)); err != nil {
				return rollback(err)
			}
		}
		if err := write(active, []byte(*content)); err != nil {
			return rollback(err)
		}
		if err := r.run("-t"); err != nil {
			return rollback(err)
		}
		if s.Enabled {
			if err := remove(inactive); err != nil {
				return rollback(err)
			}
		} else {
			if err := write(inactive, []byte(*content)); err != nil {
				return rollback(err)
			}
			if err := remove(active); err != nil {
				return rollback(err)
			}
		}
	} else {
		if err := remove(active); err != nil {
			return rollback(err)
		}
		if err := remove(inactive); err != nil {
			return rollback(err)
		}
	}
	// 删除/停用时还要检查最终的 include 集合，而非只检查临时启用候选。
	if content == nil || !s.Enabled {
		if err := r.run("-t"); err != nil {
			return rollback(err)
		}
	}
	// reload 前置探测：nginx 明确未运行时跳过 reload——nginx -s reload 必败
	//（Debian 打包的 nginx -t 还会顺手创建空 /run/nginx.pid，随后报难懂的
	// invalid PID ""），此前会把整个站点操作拖进"补偿失败需人工核验"。配置
	// 文件已落盘且 -t 通过，nginx 启动后自动加载，数据库正常提交。
	// 状态未知（容器/非 systemd）或运行中 → 维持原行为执行 reload。
	if running, known := r.running(); known && !running {
		slog.Warn("nginx 未运行，站点配置已写入（nginx 启动后生效），跳过 reload", "site", s.Name)
	} else {
		reloadAttempted = true
		if err := r.run("-s", "reload"); err != nil {
			return rollback(err)
		}
	}
	if persist != nil {
		if err := siteTransaction(m.db, persist); err != nil {
			return rollback(fmt.Errorf("保存站点失败: %w", err))
		}
	}
	return nil
}

// siteTransaction 显式事务固定在同一 SQLite 连接上：COMMIT 失败（例如延迟
// 外键约束）时 SQLite 仍在事务中，不能依赖已被 database/sql 标记 done 的
// sql.Tx.Rollback；必须真正执行 ROLLBACK 才能保证补偿看到旧数据库。
func siteTransaction(db *gorm.DB, fn func(*gorm.DB) error) error {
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

func (m *Module) saveSite(s *Site, create bool) error {
	content := genConf(s)
	return m.applySiteConfig(s, &content, func(tx *gorm.DB) error {
		if create {
			return tx.Create(s).Error
		}
		// Updates 而不是 Save：记录消失时不得 fallback INSERT 复活已删除站点。
		res := tx.Model(&Site{}).Where("id = ?", s.ID).Select("*").Updates(s)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return fmt.Errorf("站点记录已不存在")
		}
		return nil
	})
}
