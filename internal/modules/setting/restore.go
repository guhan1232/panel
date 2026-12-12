package setting

import (
	"crypto/tls"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	_ "github.com/glebarez/go-sqlite"
	"gopkg.in/yaml.v3"

	"cnb.cool/hanyuxin/panel/internal/config"
	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
)

var panelRestoreFiles = map[string]string{"db": "panel.db", "config": "config.yaml", "certs": "certs-managed"}

var taskDirName = regexp.MustCompile(`^task-[0-9]+$`)

// The filesystem reservation survives panel restarts. An interrupted worker leaves the
// lock and journal intact rather than allowing another restore to overwrite recovery data.
func (m *Module) reserveRestore() (string, func(), error) {
	data, err := filepath.Abs(m.cfg.DataDir)
	if err != nil {
		return "", nil, err
	}
	lock := filepath.Join(data, "restore.lock")
	m.reconcileRestoreLock(data, lock)
	if err := os.Mkdir(lock, 0700); err != nil {
		return "", nil, fmt.Errorf("恢复被锁定（%s）: %w", m.restoreLockHint(data), err)
	}
	release := func() { _ = os.Remove(lock) }
	root := filepath.Join(data, "restore-tasks")
	if err := os.MkdirAll(root, 0700); err != nil {
		release()
		return "", nil, err
	}
	dir, err := os.MkdirTemp(root, "task-")
	if err != nil {
		release()
		return "", nil, err
	}
	// DATA-01：占锁后立即持久化任务状态——消除「占锁到写 status」的预检窗口，
	// 期间并发 reconcile 不再把无 status 的任务当空残留而删锁（双恢复）。
	_ = os.WriteFile(filepath.Join(dir, "status"), []byte("accepted\n"), 0600)
	return dir, release, nil
}

// restoreUnitActive 查询恢复 worker systemd 单元是否仍在运行。
func (m *Module) restoreUnitActive(run func(string, time.Duration, string, ...string) (string, int, error), unit string) bool {
	_, code, err := run("setting:restore", 10*time.Second, "systemctl", "is-active", "--quiet", unit)
	return err == nil && code == 0
}

// reconcileRestoreLock 回收中断恢复留下的陈旧锁：worker 是独立 systemd 单元，
// 断电或重启会让任务停在 accepted/running 而 mkdir 锁永远占着，后续恢复全部 409。
// 单元已不存在且未出现 applied-N 标记（在线文件未被替换）时，标记任务 interrupted
// 并释放锁；出现 applied-N 说明磁盘上有 .old/.new 残留待人工裁决，锁保留。
func (m *Module) reconcileRestoreLock(data, lock string) {
	if _, err := os.Lstat(lock); err != nil {
		return
	}
	entries, err := os.ReadDir(filepath.Join(data, "restore-tasks"))
	if err != nil {
		return
	}
	run := m.restoreCommand
	if run == nil {
		run = execx.Run
	}
	mutated := ""
	for _, e := range entries {
		if !e.IsDir() || !taskDirName.MatchString(e.Name()) {
			continue
		}
		dir := filepath.Join(data, "restore-tasks", e.Name())
		b, err := os.ReadFile(filepath.Join(dir, "status"))
		if err != nil {
			continue
		}
		switch strings.TrimSpace(string(b)) {
		case "accepted", "running":
		case "interrupted", "failure":
			// DATA-01：中断/失败任务与进行中任务走同样的单元与 applied 残留检查——
			// 此前第二次 reconcile 跳过该状态直接把锁删掉，已替换的恢复材料
			//（.old/.new）可被新恢复覆盖。
		default:
			continue
		}
		if m.restoreUnitActive(run, "clupanel-restore-"+e.Name()) {
			return
		}
		_ = os.WriteFile(filepath.Join(dir, "status"), []byte("interrupted\n"), 0600)
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			// DATA-01：pending-N（替换意图，rename 前写入）与 applied-N（替换完成）
			// 都视为已修改——崩溃在 mv 与 applied 写入之间时凭 pending-N 保守保留锁。
			if strings.HasPrefix(f.Name(), "applied-") || strings.HasPrefix(f.Name(), "pending-") {
				if mutated == "" {
					mutated = e.Name()
				}
				break
			}
		}
	}
	if mutated == "" {
		_ = os.Remove(lock)
	}
}

// restoreLockHint 面向操作员解释锁被占用的原因与人工恢复路径。
func (m *Module) restoreLockHint(data string) string {
	entries, err := os.ReadDir(filepath.Join(data, "restore-tasks"))
	if err == nil {
		run := m.restoreCommand
		if run == nil {
			run = execx.Run
		}
		for i := len(entries) - 1; i >= 0; i-- {
			e := entries[i]
			if !e.IsDir() || !taskDirName.MatchString(e.Name()) {
				continue
			}
			b, err := os.ReadFile(filepath.Join(data, "restore-tasks", e.Name(), "status"))
			if err != nil {
				continue
			}
			switch strings.TrimSpace(string(b)) {
			case "accepted", "running":
				if m.restoreUnitActive(run, "clupanel-restore-"+e.Name()) {
					return "恢复任务 " + e.Name() + " 正在执行，请稍候或查询任务状态"
				}
				return "任务 " + e.Name() + " 停留在 " + strings.TrimSpace(string(b)) + "，恢复 worker 未按预期收尾，请检查任务目录 worker.log 后删除 data/restore.lock 重试"
			case "interrupted":
				return "任务 " + e.Name() + " 在替换文件阶段中断，任务目录留有 .old/.new 残留，请人工核验数据后删除 data/restore.lock 重试"
			case "failure":
				return "上次恢复失败且回滚未完全（任务 " + e.Name() + "），请人工核验数据后删除 data/restore.lock 重试"
			case "success":
				return "上次恢复已完成但锁未释放，可删除 data/restore.lock 重试"
			}
		}
	}
	return "已有恢复任务占用"
}

func validatePanelRestore(dir string, items []string, current *config.Config) error {
	if len(items) == 0 {
		return fmt.Errorf("没有可恢复的项目")
	}
	seen := map[string]bool{}
	for _, item := range items {
		name, ok := panelRestoreFiles[item]
		if !ok || seen[item] {
			return fmt.Errorf("未知或重复恢复项: %s", item)
		}
		seen[item] = true
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil {
			return fmt.Errorf("缺少恢复项 %s: %w", name, err)
		}
		if item == "certs" {
			if !info.IsDir() {
				return fmt.Errorf("证书项不是目录")
			}
			err = filepath.Walk(path, func(p string, fi os.FileInfo, e error) error {
				if e != nil {
					return e
				}
				if fi.Mode()&os.ModeSymlink != 0 {
					return fmt.Errorf("证书目录不允许链接")
				}
				if filepath.Base(p) == "fullchain.pem" {
					_, e = tls.LoadX509KeyPair(p, filepath.Join(filepath.Dir(p), "privkey.pem"))
					return e
				}
				return nil
			})
		} else {
			if !info.Mode().IsRegular() || info.Size() == 0 {
				return fmt.Errorf("恢复项 %s 不是非空普通文件", name)
			}
			if item == "db" {
				db, e := sql.Open("sqlite", path)
				if e != nil {
					return e
				}
				var result string
				err = db.QueryRow("PRAGMA quick_check").Scan(&result)
				closeErr := db.Close()
				if err == nil && result != "ok" {
					err = fmt.Errorf("SQLite 校验失败: %s", result)
				}
				if err == nil {
					err = closeErr
				}
			} else {
				var cfg config.Config
				var b []byte
				b, err = os.ReadFile(path)
				if err == nil {
					err = yaml.Unmarshal(b, &cfg)
				}
				if err == nil && cfg.Server.Listen == "" {
					err = fmt.Errorf("配置缺少 server.listen")
				}
				// Cross-directory migrations cannot be committed/rolled back by this task.
				target := cfg.DataDir
				if target == "" {
					target = "data"
				}
				a, e1 := filepath.Abs(target)
				currentDir, e2 := filepath.Abs(current.DataDir)
				if err == nil && (e1 != nil || e2 != nil || a != currentDir) {
					err = fmt.Errorf("恢复配置的 data_dir 必须与当前目录一致")
				}
			}
		}
		if err != nil {
			return fmt.Errorf("校验 %s 失败: %w", name, err)
		}
	}
	return nil
}

func (m *Module) launchRestore(dir string, items []string) error {
	run := m.restoreCommand
	if run == nil {
		run = execx.Run
	}
	service := ""
	// 更名迁移兼容：候选依次为新服务名 clupanel、旧品牌 hanyuxin、更早的 digong
	for _, candidate := range []string{"clupanel", "hanyuxin", "digong"} {
		if _, code, err := run("setting:restore", 10*time.Second, "systemctl", "is-active", "--quiet", candidate); err == nil && code == 0 {
			service = candidate
			break
		}
	}
	if service == "" {
		return fmt.Errorf("安全恢复需要运行中的 systemd 面板服务；未修改在线数据")
	}
	cfg, err := filepath.Abs(m.cfg.Path)
	if err != nil || m.cfg.Path == "" {
		return fmt.Errorf("配置路径无效")
	}
	data, err := filepath.Abs(m.cfg.DataDir)
	if err != nil {
		return err
	}
	stop := "systemctl stop " + shQuote(service)
	start := "systemctl start " + shQuote(service) + " && sleep 2 && systemctl is-active --quiet " + shQuote(service)
	script := buildRestoreScript(dir, cfg, data, items, stop, start)
	if err := os.WriteFile(filepath.Join(dir, "restore.sh"), []byte(script), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "status"), []byte("accepted\n"), 0600); err != nil {
		return err
	}
	// A separate systemd unit, not merely setsid: stopping the panel must not kill
	// the worker along with the panel's cgroup.
	out, code, err := run("setting:restore", 15*time.Second, "systemd-run", "--quiet", "--collect", "--unit=clupanel-restore-"+filepath.Base(dir), "/bin/sh", filepath.Join(dir, "restore.sh"))
	if err != nil || code != 0 {
		return fmt.Errorf("无法启动恢复任务(exit %d): %s: %v", code, out, err)
	}
	return nil
}

func (m *Module) panelRestoreStatus(c *gin.Context) {
	id := c.Param("id")
	if !taskDirName.MatchString(id) {
		core.Err(c, 400, "任务编号无效")
		return
	}
	b, err := os.ReadFile(filepath.Join(m.cfg.DataDir, "restore-tasks", id, "status"))
	if err != nil {
		core.Err(c, 404, "任务不存在")
		return
	}
	core.OK(c, gin.H{"task": id, "status": strings.TrimSpace(string(b))})
}

// Adjacent staging and rename keep each replacement on its target filesystem.
// No live path is removed until all copies compare equal. Journal flags are set
// before mutation; rollback checks every step and keeps the lock on rollback failure.
func buildRestoreScript(dir, cfg, data string, items []string, stop, start string) string {
	var b strings.Builder
	q := func(p string) string { return shQuote(filepath.ToSlash(p)) }
	fmt.Fprintf(&b, "#!/bin/sh\numask 077\nexec >>%s 2>&1\n", q(filepath.Join(dir, "worker.log")))
	fmt.Fprintf(&b, "state() { printf '%%s\\n' \"$1\" > %s && mv -f -- %s %s; }\n", q(filepath.Join(dir, "status.tmp")), q(filepath.Join(dir, "status.tmp")), q(filepath.Join(dir, "status")))
	fmt.Fprintf(&b, "stop_panel() { %s; }\nstart_panel() { %s; }\n", stop, start)
	b.WriteString("stopped=0\ncommitted=0\nrollback_ok=1\n")
	targets := []string{}
	for _, it := range items {
		target := filepath.Join(data, panelRestoreFiles[it])
		if it == "config" {
			target = cfg
		}
		targets = append(targets, target)
		if it == "db" {
			targets = append(targets, target+"-wal", target+"-shm")
		}
	}
	suffix := ".restore-" + filepath.Base(dir)
	b.WriteString("finish() {\n trap - 0 1 2 15\n if [ \"$committed\" != 1 ] && [ \"$stopped\" = 1 ]; then\n  stop_panel || rollback_ok=0\n  if [ \"$rollback_ok\" = 1 ]; then\n")
	for i := len(targets) - 1; i >= 0; i-- {
		t := targets[i]
		old := t + suffix + ".old"
		fmt.Fprintf(&b, "   if [ -e %s ]; then rm -rf -- %s || rollback_ok=0; fi\n", q(filepath.Join(dir, fmt.Sprintf("applied-%d", i))), q(t))
		fmt.Fprintf(&b, "   if [ -e %s ]; then mv -- %s %s || rollback_ok=0; fi\n", q(old), q(old), q(t))
	}
	b.WriteString("   start_panel || rollback_ok=0\n  fi\n fi\n if [ \"$committed\" = 1 ]; then state success || exit 1; else state failure || exit 1; fi\n")
	b.WriteString(" if [ \"$rollback_ok\" = 1 ]; then\n")
	for _, t := range targets {
		fmt.Fprintf(&b, "  rm -rf -- %s %s || exit 1\n", q(t+suffix+".new"), q(t+suffix+".old"))
	}
	fmt.Fprintf(&b, "  rm -rf -- %s %s || exit 1\n  rmdir -- %s || exit 1\n fi\n}\ntrap finish 0\ntrap 'exit 1' 1 2 15\nsleep 2\nstate running || exit 1\n", q(filepath.Join(dir, "check")), q(filepath.Join(dir, "restore.zip")), q(filepath.Join(data, "restore.lock")))
	for _, it := range items {
		t := filepath.Join(data, panelRestoreFiles[it])
		if it == "config" {
			t = cfg
		}
		src := filepath.Join(dir, "check", panelRestoreFiles[it])
		staged := t + suffix + ".new"
		fmt.Fprintf(&b, "cp -a -- %s %s || exit 1\ndiff -r -- %s %s || exit 1\n", q(src), q(staged), q(src), q(staged))
	}
	// Mark stopped before calling stop: a failed stop may still have stopped the service.
	b.WriteString("stopped=1\nstop_panel || exit 1\n")
	for i, t := range targets {
		// DATA-04：变更意图先于实际替换——rename 前写 pending-N，崩溃在 mv 与
		// applied-N 写入之间时 reconcile 凭 pending-N 识别「已开始替换」，保守
		// 保留锁与恢复材料；回滚成功时 pending-N 随任务目录一并删除。
		fmt.Fprintf(&b, "printf '1' > %s || exit 1\n", q(filepath.Join(dir, fmt.Sprintf("pending-%d", i))))
		fmt.Fprintf(&b, "if [ -e %s ]; then mv -- %s %s || exit 1; fi\nprintf '1' > %s || exit 1\n", q(t), q(t), q(t+suffix+".old"), q(filepath.Join(dir, fmt.Sprintf("applied-%d", i))))
		if !strings.HasSuffix(t, "-wal") && !strings.HasSuffix(t, "-shm") {
			fmt.Fprintf(&b, "mv -- %s %s || exit 1\n", q(t+suffix+".new"), q(t))
		}
	}
	b.WriteString("start_panel || exit 1\ncommitted=1\n")
	return b.String()
}
