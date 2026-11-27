// Docker 数据备份：compose 实例数据目录打包 tar.gz 存 data/backups/apps/，
// 支持手动备份、下载（导出）、恢复（恢复前自动留存当前数据为回滚点）、删除；
// 可选一键上传 S3（objectstore 配置存在时）。容器数据卷以 bind mount（./data 等）
// 落在实例目录内的可直接打包；named volume 由 docker 管理的用卷导出方式（docker run tar）。
package appstore

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/archive"
	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
	"cnb.cool/hanyuxin/panel/internal/objectstore"
)

func appBackupDir(dataDir string) string { return filepath.Join(dataDir, "backups", "apps") }

// backupFileRe 备份文件名白名单（实例名-时间戳.tar.gz / -rollback- 变体）。
var backupFileRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,38}[a-z0-9](-rollback)?-\d{8}-\d{6}\.tar\.gz$`)

// backupNameRe 从备份文件名提取实例名（时间戳定界；rollback 回滚点文件不参与恢复）。
var backupNameRe = regexp.MustCompile(`^([a-z0-9][a-z0-9-]{1,38}[a-z0-9])-\d{8}-\d{6}\.tar\.gz$`)

// appBackup 备份某 compose 实例：实例目录（含 bind 卷）+ named volume 打包。
func (m *Module) appBackup(c *gin.Context) {
	name := c.Param("name")
	var row AppInst
	if err := m.db.Where("name = ?", name).First(&row).Error; err != nil {
		core.Err(c, 404, "实例不存在")
		return
	}
	dir := m.dir(name)
	if _, err := os.Stat(dir); err != nil {
		core.Err(c, 400, "实例目录不存在: "+dir)
		return
	}
	_ = os.MkdirAll(appBackupDir(m.dataDir), 0o700)
	bname := name + "-" + time.Now().Format("20060102-150405") + ".tar.gz"
	out := filepath.Join(appBackupDir(m.dataDir), bname)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Minute)
	defer cancel()

	// named volumes：docker run --rm 打包到临时目录并入 tar（面板生成模板的卷名带实例名前缀）
	tmpVol, err := m.exportNamedVolumes(name, dir)
	if err != nil {
		core.Err(c, 500, "导出存储卷失败: "+err.Error())
		return
	}
	defer os.RemoveAll(tmpVol)

	// TarGzAt 以 / 为基（包内相对路径），路径必须绝对
	absDir, _ := filepath.Abs(dir)
	paths := []string{absDir}
	if tmpVol != "" {
		absVol, _ := filepath.Abs(tmpVol)
		paths = append(paths, absVol)
	}
	if err := archive.TarGzAt(ctx, "/", paths, out); err != nil {
		_ = os.Remove(out)
		core.Err(c, 500, "打包失败: "+err.Error())
		return
	}
	info, _ := os.Stat(out)
	slog.Info("Docker 应用备份完成", "app", name, "file", bname, "size", info.Size())
	core.OK(c, gin.H{"file": bname, "size": info.Size()})
}

// exportNamedVolumes 从 compose 文件解析 named volume（volumes: 顶层段），经 docker run --rm
// tar 到临时目录（每卷一个子目录）。无 named volume 返回空。
func (m *Module) exportNamedVolumes(name, dir string) (string, error) {
	data, err := os.ReadFile(m.composeFile(name))
	if err != nil {
		return "", nil // compose 缺失（如 package 应用）按无卷处理
	}
	content := string(data)
	// 顶层 volumes: 段的条目（"- volname:" 或 "volname:"）
	volNames := parseComposeNamedVolumes(content)
	if len(volNames) == 0 {
		return "", nil
	}
	tmp := filepath.Join(os.TempDir(), "hanyuxin-vol-"+name+"-"+fmt.Sprint(time.Now().Unix()))
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return "", err
	}
	for _, v := range volNames {
		dst := filepath.Join(tmp, "volumes", v)
		if err := os.MkdirAll(dst, 0o700); err != nil {
			return "", err
		}
		out, code, err := execx.Run("appstore", 30*time.Minute, "docker", "run", "--rm",
			"-v", v+":/source:ro", "-v", dst+":/backup",
			"alpine", "tar", "czf", "/backup/volume.tar.gz", "-C", "/source", ".")
		if err != nil {
			return "", fmt.Errorf("卷 %s 导出失败(exit %d): %s", v, code, tailOf(out))
		}
	}
	return tmp, nil
}

// parseComposeNamedVolumes 提取 compose 顶层 volumes: 段的卷名（外部卷 external:true 排除——不由 docker 管理）。
func parseComposeNamedVolumes(content string) []string {
	lines := strings.Split(content, "\n")
	out := []string{}
	inVols := false
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "\t") {
			inVols = trimmed == "volumes:"
			continue
		}
		if !inVols {
			continue
		}
		// 两空格缩进的卷条目：volname: 或 - volname: 或 "volname": 
		trimmed = strings.TrimPrefix(trimmed, "- ")
		trimmed = strings.Trim(trimmed, `"'`)
		name := strings.SplitN(trimmed, ":", 2)[0]
		if name == "" || strings.Contains(l, "external") {
			continue
		}
		out = append(out, name)
	}
	return out
}

// appBackupList 备份列表。
func (m *Module) appBackupList(c *gin.Context) {
	dir := appBackupDir(m.dataDir)
	entries, err := os.ReadDir(dir)
	items := []gin.H{}
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".tar.gz") {
				continue
			}
			base := strings.TrimSuffix(e.Name(), ".tar.gz")
			info, _ := e.Info()
			items = append(items, gin.H{
				"file":     e.Name(),
				"app":      base,
				"size":     info.Size(),
				"size_str": humanSize(info.Size()),
				"time":     info.ModTime().Format("2006-01-02 15:04:05"),
			})
		}
	}
	core.OK(c, items)
}

// humanSize 字节数转可读字符串。
func humanSize(n int64) string {
	const kb, mb, gb = 1024, 1024*1024, 1024*1024*1024
	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GB", float64(n)/gb)
	case n >= mb:
		return fmt.Sprintf("%.2f MB", float64(n)/mb)
	case n >= kb:
		return fmt.Sprintf("%.2f KB", float64(n)/kb)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// appBackupDownload 备份文件下载（流式）。
func (m *Module) appBackupDownload(c *gin.Context) {
	file := c.Param("file")
	if !backupFileRe.MatchString(file) {
		core.Err(c, 400, "文件名非法")
		return
	}
	c.FileAttachment(filepath.Join(appBackupDir(m.dataDir), file), file)
}

// appBackupDelete 删除备份文件（force=1 确认）。
func (m *Module) appBackupDelete(c *gin.Context) {
	file := c.Param("file")
	if c.Query("force") != "1" {
		core.Err(c, 400, "删除需确认（force=1）")
		return
	}
	if !backupFileRe.MatchString(file) {
		core.Err(c, 400, "文件名非法")
		return
	}
	if err := os.Remove(filepath.Join(appBackupDir(m.dataDir), file)); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"ok": true})
}

// appBackupUpload 备份上传到 S3（objectstore 已配置时）。
func (m *Module) appBackupUpload(c *gin.Context) {
	file := c.Param("file")
	if !backupFileRe.MatchString(file) {
		core.Err(c, 400, "文件名非法")
		return
	}
	cfg := objectstore.Get(m.db)
	if cfg.Bucket == "" {
		core.Err(c, 400, "未配置对象存储（设置 → 对象存储）")
		return
	}
	local := filepath.Join(appBackupDir(m.dataDir), file)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Minute)
	defer cancel()
	url, err := objectstore.Upload(ctx, cfg, local, "panel-backups/apps/"+file)
	if err != nil {
		core.Err(c, 500, "上传失败: "+err.Error())
		return
	}
	slog.Info("Docker 应用备份已上传", "file", file)
	core.OK(c, gin.H{"url": url})
}

// appBackupRestore 恢复备份：停容器 → 留回滚点 → 清空实例目录 → 解包 → 重启。
func (m *Module) appBackupRestore(c *gin.Context) {
	file := c.Param("file")
	if !backupFileRe.MatchString(file) {
		core.Err(c, 400, "文件名非法")
		return
	}
	src := filepath.Join(appBackupDir(m.dataDir), file)
	if _, err := os.Stat(src); err != nil {
		core.Err(c, 404, "备份文件不存在")
		return
	}
	// 备份文件名 = 实例名-YYYYMMDD-HHMMSS.tar.gz（实例名可含短横线）：
	// 从尾部按固定时间戳后缀定界，避免 Split("-") 切错含短横线的实例名
	name := strings.TrimSuffix(file, ".tar.gz")
	if m := backupNameRe.FindStringSubmatch(file); len(m) >= 2 {
		name = m[1]
	}
	var row AppInst
	if err := m.db.Where("name = ?", name).First(&row).Error; err != nil {
		core.Err(c, 404, "对应实例不存在（备份名需以实例名开头）")
		return
	}
	dir := m.dir(name)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Minute)
	defer cancel()

	// 1) 停容器（存在 compose 时）
	if _, err := os.Stat(m.composeFile(name)); err == nil {
		_, _, _ = execx.Run("appstore", 5*time.Minute, "docker", composeArgs(m.composeFile(name), "down")...)
	}
	// 2) 先解包到临时目录并校验（N5：旧流程先删在线数据再解包，解包失败数据已丢）
	tmpUnpack := filepath.Join(os.TempDir(), "hanyuxin-restore-"+name+"-"+fmt.Sprint(time.Now().Unix()))
	defer os.RemoveAll(tmpUnpack)
	if err := archive.UnTarGzSafeLinks(src, tmpUnpack); err != nil {
		core.Err(c, 500, "解包失败（在线数据未动）: "+err.Error())
		return
	}
	// 包内实例目录 = <tmp>/opt/.../<dataDir 相对...>/apps/<name> 或直接 <tmp>/apps/<name>（base 相对形态）
	unpacked := findUnpackedDir(tmpUnpack, name)
	if unpacked == "" {
		core.Err(c, 500, "备份包内未找到实例数据（解包目录: "+tmpUnpack+"）")
		return
	}
	// 3) 回滚点：当前数据留存；留存失败则中止恢复（N5：不再带伤继续，避免无备份可回）
	rollback := appBackupDir(m.dataDir) + "/" + name + "-rollback-" + time.Now().Format("20060102-150405") + ".tar.gz"
	if _, err := os.Stat(dir); err == nil {
		absDir, _ := filepath.Abs(dir)
		if err := archive.TarGzAt(ctx, "/", []string{absDir}, rollback); err != nil {
			core.Err(c, 500, "恢复前回滚点留存失败，已中止恢复（在线数据未动）: "+err.Error())
			return
		}
	}
	// 4) 清空实例目录后搬回（数据已解出并校验，回滚点已就绪）
	if err := os.RemoveAll(dir); err != nil {
		core.Err(c, 500, "清空实例目录失败: "+err.Error())
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	// N12：cp 不经 shell——包内目录名/实例名含引号或空格也不再构成注入面
	if out, code, err := execx.Run("appstore", 10*time.Minute, "cp", "-a",
		unpacked+"/.", func() string { d, _ := filepath.Abs(dir); return d }()+"/"); err != nil {
		core.Err(c, 500, fmt.Sprintf("数据搬回失败(exit %d): %s", code, tailOf(out)))
		return
	}
	// 4) named volume 还原（备份内有 volumes/ 时逐卷灌回）
	if err := m.restoreNamedVolumes(name, dir); err != nil {
		core.Err(c, 500, "存储卷还原失败: "+err.Error())
		return
	}
	// 5) 重启容器
	status := "数据已恢复（无 compose，未重启容器）"
	if _, err := os.Stat(m.composeFile(name)); err == nil {
		out, code, err := execx.Run("appstore", 15*time.Minute, "docker", composeArgs(m.composeFile(name), "up", "-d")...)
		if err != nil {
			core.Err(c, 500, fmt.Sprintf("容器重启失败(exit %d): %s（数据已恢复，可手动 docker compose up -d）", code, tailOf(out)))
			return
		}
		status = "数据已恢复，容器已重启"
	}
	slog.Info("Docker 应用备份已恢复", "app", name, "file", file, "rollback", rollback)
	core.OK(c, gin.H{"ok": true, "status": status, "rollback": filepath.Base(rollback)})
}

// findUnpackedDir 在解包目录内定位实例子目录（兼容绝对路径包结构 opt/.../apps/<name> 与相对 apps/<name>）。
// 找不到返回空串。
func findUnpackedDir(tmp, name string) string {
	// 直接形态：<tmp>/apps/<name>
	if fi, err := os.Stat(filepath.Join(tmp, "apps", name)); err == nil && fi.IsDir() {
		return filepath.Join(tmp, "apps", name)
	}
	// 绝对路径形态：<tmp>/opt/<...>/apps/<name> —— 向下找 apps/<name>
	var found string
	filepath.Walk(tmp, func(p string, info os.FileInfo, err error) error {
		if err != nil || found != "" {
			return nil
		}
		if info.IsDir() && filepath.Base(filepath.Dir(p)) == "apps" && filepath.Base(p) == name {
			found = p
		}
		return nil
	})
	return found
}

// restoreNamedVolumes 备份包内 volumes/<name>/volume.tar.gz 灌回对应 docker 卷（不存在则创建）。
func (m *Module) restoreNamedVolumes(name, dir string) error {
	// N12：卷名取自包内容，严格白名单后才拼进 docker run -v <name>:/target，
	// 防止形如 x:/etc 的挂载注入（恶意备份包需先落进备份目录才可触发）。
	volNameRe := regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	volRoot := filepath.Join(dir, "volumes")
	entries, err := os.ReadDir(volRoot)
	if err != nil {
		return nil // 备份无卷数据
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		v := e.Name()
		if !volNameRe.MatchString(v) {
			slog.Warn("备份包内卷名非法，跳过还原", "app", name, "volume", v)
			continue
		}
		tarFile := filepath.Join(volRoot, v, "volume.tar.gz")
		if _, err := os.Stat(tarFile); err != nil {
			continue
		}
		// 卷不存在则创建（docker volume create 幂等）
		_, _, _ = execx.Run("appstore", 30*time.Second, "docker", "volume", "create", v)
		out, code, err := execx.Run("appstore", 30*time.Minute, "docker", "run", "--rm",
			"-v", v+":/target", "-v", tarFile+":/volume.tar.gz:ro",
			"alpine", "sh", "-c", "cd /target && tar xzf /volume.tar.gz")
		if err != nil {
			return fmt.Errorf("卷 %s 还原失败(exit %d): %s", v, code, tailOf(out))
		}
	}
	_ = os.RemoveAll(volRoot) // 清理临时卷数据
	return nil
}
