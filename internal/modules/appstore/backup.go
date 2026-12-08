// Versioned Compose backups include the instance and every used named volume.
package appstore

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"cnb.cool/hanyuxin/panel/internal/archive"
	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
	"cnb.cool/hanyuxin/panel/internal/objectstore"
	"github.com/gin-gonic/gin"
)

// Serialize data-changing operations handled here, including same-name reinstalls.
var appDataMu sync.Mutex
var volumeNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
var backupFileRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,38}[a-z0-9](-rollback)?-\d{8}-\d{6}\.tar\.gz$`)
var backupNameRe = regexp.MustCompile(`^([a-z0-9][a-z0-9-]{1,38}[a-z0-9])-\d{8}-\d{6}\.tar\.gz$`)

func appBackupDir(dataDir string) string { return filepath.Join(dataDir, "backups", "apps") }

func (m *Module) dataRun(timeout time.Duration, command string, args ...string) (string, error) {
	run := m.dataCommand
	if run == nil {
		run = execx.Run
	}
	out, code, err := run("appstore:data", timeout, command, args...)
	if err != nil || code != 0 {
		return out, fmt.Errorf("%s 失败(exit %d): %s: %v", command, code, tailOf(out), err)
	}
	return out, nil
}

type backupVolume struct {
	Logical string `json:"logical"`
	Name    string `json:"name"`
	SHA256  string `json:"sha256"`
}
type appBackupManifest struct {
	Version  int            `json:"version"`
	Instance string         `json:"instance"`
	Volumes  []backupVolume `json:"volumes"`
}
type composeServiceVolume struct {
	Type     string `json:"type"`
	Source   string `json:"source"`
	ReadOnly bool   `json:"read_only"`
}
type resolvedCompose struct {
	Name    string `json:"name"`
	Volumes map[string]struct {
		Name string `json:"name"`
	} `json:"volumes"`
	Services map[string]struct {
		Volumes []composeServiceVolume `json:"volumes"`
	} `json:"services"`
}

func composeVolumeMapping(data []byte) ([]backupVolume, error) {
	var cfg resolvedCompose
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for _, svc := range cfg.Services {
		for _, v := range svc.Volumes {
			if v.Type == "volume" {
				if v.Source == "" {
					return nil, fmt.Errorf("匿名卷无法可靠备份，请先改为 named volume")
				}
				used[v.Source] = true
			}
		}
	}
	volumes := []backupVolume{}
	for logical := range used {
		v, ok := cfg.Volumes[logical]
		// Resolved Compose JSON, not YAML heuristics, carries project prefixes,
		// explicit name:, external volumes and environment interpolation.
		if !ok || !volumeNameRe.MatchString(logical) || !volumeNameRe.MatchString(v.Name) {
			return nil, fmt.Errorf("无法解析真实卷名: %s", logical)
		}
		volumes = append(volumes, backupVolume{Logical: logical, Name: v.Name})
	}
	sort.Slice(volumes, func(i, j int) bool { return volumes[i].Logical < volumes[j].Logical })
	return volumes, nil
}

func (m *Module) resolvedVolumes(file, projectDir string) ([]backupVolume, error) {
	if _, err := os.Stat(file); err != nil {
		return nil, err
	}
	out, err := m.dataRun(time.Minute, "docker", "compose", "--project-directory", projectDir, "-f", file, "config", "--format", "json")
	if err != nil {
		return nil, err
	}
	return composeVolumeMapping([]byte(out))
}

func volumeArchive(root string, v backupVolume) string {
	return filepath.Join(root, "volumes", v.Logical+".tar.gz")
}
func fileDigest(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Validate the entire gzip (including trailer), tar headers and links before any
// running instance is stopped. A missing/zero/truncated archive is never "no volumes".
func validateVolumeArchive(file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		clean := path.Clean(h.Name)
		if path.IsAbs(h.Name) || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(h.Name, "\\") {
			return fmt.Errorf("卷归档路径不安全: %s", h.Name)
		}
		if h.Typeflag == tar.TypeSymlink || h.Typeflag == tar.TypeLink {
			target := path.Clean(path.Join(path.Dir(clean), h.Linkname))
			if path.IsAbs(h.Linkname) || target == ".." || strings.HasPrefix(target, "../") {
				return fmt.Errorf("卷归档链接越界: %s", h.Name)
			}
		}
	}
	_, err = io.Copy(io.Discard, gz)
	return err
}

func (m *Module) exportVolumes(root string, volumes []backupVolume) error {
	if err := os.MkdirAll(filepath.Join(root, "volumes"), 0700); err != nil {
		return err
	}
	for i := range volumes {
		v := &volumes[i]
		// Inspect FIRST: docker run -v silently creates a missing (empty) volume.
		if _, err := m.dataRun(time.Minute, "docker", "volume", "inspect", v.Name); err != nil {
			return err
		}
		dst, err := filepath.Abs(filepath.Join(root, "volumes"))
		if err != nil {
			return err
		}
		_, err = m.dataRun(30*time.Minute, "docker", "run", "--rm", "--mount", "type=volume,src="+v.Name+",dst=/source,readonly,volume-nocopy", "--mount", "type=bind,src="+dst+",dst=/backup", "alpine", "tar", "czf", "/backup/"+v.Logical+".tar.gz", "-C", "/source", ".")
		if err != nil {
			return err
		}
		file := volumeArchive(root, *v)
		if err = validateVolumeArchive(file); err != nil {
			return fmt.Errorf("卷 %s 归档校验失败: %w", v.Name, err)
		}
		v.SHA256, err = fileDigest(file)
		if err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) restoreVolumes(root string, volumes []backupVolume) error {
	for _, v := range volumes {
		if _, err := m.dataRun(time.Minute, "docker", "volume", "inspect", v.Name); err != nil {
			return err
		}
		file, err := filepath.Abs(volumeArchive(root, v))
		if err != nil {
			return err
		}
		// Replacement, not overlay: files written after the backup must disappear.
		_, err = m.dataRun(30*time.Minute, "docker", "run", "--rm", "--mount", "type=volume,src="+v.Name+",dst=/target,volume-nocopy", "--mount", "type=bind,src="+file+",dst=/volume.tar.gz,readonly", "alpine", "sh", "-c", "find /target -mindepth 1 -maxdepth 1 -exec rm -rf -- {} + && tar xzf /volume.tar.gz -C /target")
		if err != nil {
			return fmt.Errorf("还原卷 %s: %w", v.Name, err)
		}
	}
	return nil
}

// cp -a preserves ownership, modes, hard links and safe symlinks for database files.
func (m *Module) copyAppTree(src, dst string) error {
	if err := os.MkdirAll(dst, 0700); err != nil {
		return err
	}
	_, err := m.dataRun(30*time.Minute, "cp", "-a", src+"/.", dst+"/")
	return err
}

func (m *Module) stageAppBackup(ctx context.Context, name, root string) (appBackupManifest, error) {
	mf := appBackupManifest{Version: 1, Instance: name, Volumes: []backupVolume{}}
	dir, err := filepath.Abs(m.dir(name))
	if err != nil {
		return mf, err
	}
	mf.Volumes, err = m.resolvedVolumes(filepath.Join(dir, "docker-compose.yml"), dir)
	if err != nil {
		return mf, err
	}
	if err = m.copyAppTree(dir, filepath.Join(root, "instance")); err != nil {
		return mf, err
	}
	if err = m.exportVolumes(root, mf.Volumes); err != nil {
		return mf, err
	}
	if err = ctx.Err(); err != nil {
		return mf, err
	}
	b, err := json.Marshal(mf)
	if err != nil {
		return mf, err
	}
	err = os.WriteFile(filepath.Join(root, "manifest.json"), b, 0600)
	return mf, err
}

func packAppBackup(ctx context.Context, root, out string) error {
	paths := []string{filepath.Join(root, "manifest.json"), filepath.Join(root, "instance"), filepath.Join(root, "volumes")}
	if err := archive.TarGzAt(ctx, root, paths, out); err != nil {
		_ = os.Remove(out)
		return err
	}
	return nil
}

func (m *Module) validateAppBackup(root, name string) (appBackupManifest, error) {
	var mf appBackupManifest
	b, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if err != nil {
		return mf, fmt.Errorf("缺少版本化备份清单；旧布局不支持自动恢复: %w", err)
	}
	if err = json.Unmarshal(b, &mf); err != nil {
		return mf, err
	}
	if mf.Version != 1 || mf.Instance != name {
		return mf, fmt.Errorf("备份版本或实例不匹配")
	}
	dir, err := filepath.Abs(m.dir(name))
	if err != nil {
		return mf, err
	}
	expected, err := m.resolvedVolumes(filepath.Join(root, "instance", "docker-compose.yml"), dir)
	if err != nil {
		return mf, err
	}
	if len(expected) != len(mf.Volumes) {
		return mf, fmt.Errorf("必需卷清单不完整")
	}
	seen := map[string]bool{}
	for _, v := range mf.Volumes {
		if seen[v.Logical] || !volumeNameRe.MatchString(v.Logical) || !volumeNameRe.MatchString(v.Name) {
			return mf, fmt.Errorf("卷清单非法")
		}
		seen[v.Logical] = true
		matched := false
		for _, e := range expected {
			if e.Logical == v.Logical && e.Name == v.Name {
				matched = true
				break
			}
		}
		if !matched {
			return mf, fmt.Errorf("真实卷映射不匹配: %s", v.Logical)
		}
		file := volumeArchive(root, v)
		digest, err := fileDigest(file)
		if err != nil {
			return mf, err
		}
		if len(v.SHA256) != 64 || digest != v.SHA256 {
			return mf, fmt.Errorf("卷 %s 摘要不匹配", v.Name)
		}
		if err = validateVolumeArchive(file); err != nil {
			return mf, err
		}
	}
	return mf, nil
}

func (m *Module) appBackup(c *gin.Context) {
	appDataMu.Lock()
	defer appDataMu.Unlock()
	name := c.Param("name")
	var row AppInst
	if err := m.db.Where("name = ?", name).First(&row).Error; err != nil {
		core.Err(c, 404, "实例不存在")
		return
	}
	if row.Kind != "compose" {
		core.Err(c, 400, "仅支持 Compose 实例备份")
		return
	}
	if err := os.MkdirAll(appBackupDir(m.dataDir), 0700); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	root, err := os.MkdirTemp("", "panel-app-backup-")
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	defer os.RemoveAll(root)
	ctx, cancel := context.WithTimeout(c.Request.Context(), time.Hour)
	defer cancel()
	// RUN-04：应用一致性备份——有界停写。在线直接复制目录/卷只是崩溃一致
	//（数据库跨事务时间点，归档字节正确不保证恢复可用）；备份前停写、完成后
	// 恢复原运行状态（仅原本运行的服务）。停写失败明确中止（不得把崩溃一致
	// 结果标记为应用一致成功）。
	compose := filepath.Join(m.dir(name), "docker-compose.yml")
	psOut, code, psErr := execx.Run("appstore:data", 60*time.Second, "docker", composeArgs(compose, "ps", "--services", "--filter", "status=running")...)
	running := fieldsOfLines(psOut)
	if psErr != nil && code != 0 {
		core.Err(c, 500, "读取服务运行状态失败，无法保证应用一致备份: "+tailOf(psOut))
		return
	}
	if len(running) > 0 {
		if _, serr := m.dataRun(5*time.Minute, "docker", composeArgs(compose, "stop")...); serr != nil {
			core.Err(c, 500, "停写失败，为保证应用一致备份已中止: "+serr.Error())
			return
		}
	}
	restart := func() { // 备份完成/失败后恢复原运行状态
		if len(running) == 0 {
			return
		}
		args := composeArgs(compose, "up", "-d")
		args = append(args, running...)
		if _, rerr := m.dataRun(15*time.Minute, "docker", args...); rerr != nil {
			slog.Warn("备份已结束但恢复服务运行状态失败（备份安全，需手动启动）", "app", name, "err", rerr)
		}
	}
	if _, err = m.stageAppBackup(ctx, name, root); err != nil {
		restart()
		core.Err(c, 500, err.Error())
		return
	}
	file := name + "-" + time.Now().Format("20060102-150405") + ".tar.gz"
	out2 := filepath.Join(appBackupDir(m.dataDir), file)
	if err = packAppBackup(ctx, root, out2); err != nil {
		restart()
		core.Err(c, 500, err.Error())
		return
	}
	restart()
	info, err := os.Stat(out2)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	slog.Info("应用备份完成（停写-打包-恢复，应用一致）", "app", name, "file", file, "size", info.Size())
	core.OK(c, gin.H{"file": file, "size": info.Size()})
}

// fieldsOfLines 按行拆分输出并去除空行（compose ps --services 的运行服务列表）。
func fieldsOfLines(out string) []string {
	var list []string
	for _, ln := range strings.Split(out, "\n") {
		if v := strings.TrimSpace(ln); v != "" {
			list = append(list, v)
		}
	}
	return list
}

// restoreAppBackup owns a complete rollback point, including actual named volumes.
// Validation precedes stop; failed compensation retains its files for manual recovery.
func (m *Module) restoreAppBackup(ctx context.Context, name, src string) (string, error) {
	dir, err := filepath.Abs(m.dir(name))
	if err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dir), ".restore-")
	if err != nil {
		return "", err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(stage)
		}
	}()
	incoming := filepath.Join(stage, "incoming")
	if err = archive.UnTarGzSafeLinks(src, incoming); err != nil {
		return "", err
	}
	mf, err := m.validateAppBackup(incoming, name)
	if err != nil {
		return "", err
	}
	current, err := m.resolvedVolumes(filepath.Join(dir, "docker-compose.yml"), dir)
	if err != nil {
		return "", err
	}
	if !sameVolumeMapping(current, mf.Volumes) {
		return "", fmt.Errorf("当前卷映射与备份不同，拒绝跨卷覆盖")
	}
	compose := filepath.Join(dir, "docker-compose.yml")
	if _, err = m.dataRun(5*time.Minute, "docker", composeArgs(compose, "stop")...); err != nil {
		return "", err
	}
	restart := func() error {
		_, err := m.dataRun(15*time.Minute, "docker", composeArgs(compose, "up", "-d")...)
		return err
	}
	rollbackRoot := filepath.Join(stage, "rollback")
	oldMF, err := m.stageAppBackup(ctx, name, rollbackRoot)
	if err != nil {
		return "", errors.Join(err, restart())
	}
	if err = os.MkdirAll(appBackupDir(m.dataDir), 0700); err != nil {
		return "", errors.Join(err, restart())
	}
	rollback := filepath.Join(appBackupDir(m.dataDir), name+"-rollback-"+time.Now().Format("20060102-150405")+".tar.gz")
	if err = packAppBackup(ctx, rollbackRoot, rollback); err != nil {
		return "", errors.Join(err, restart())
	}
	oldDir := filepath.Join(stage, "original")
	if err = os.Rename(dir, oldDir); err != nil {
		return rollback, errors.Join(err, restart())
	}
	attemptedStart := false
	compensate := func(cause error) (string, error) {
		// Do not rewrite live volume data if stopping new containers fails.
		if attemptedStart {
			if _, e := m.dataRun(5*time.Minute, "docker", composeArgs(compose, "down")...); e != nil {
				keep = true
				return rollback, errors.Join(cause, fmt.Errorf("回滚无法停容器，保留 %s: %w", stage, e))
			}
		}
		e := os.RemoveAll(dir)
		if e == nil {
			e = os.Rename(oldDir, dir)
		}
		if e == nil {
			e = m.restoreVolumes(rollbackRoot, oldMF.Volumes)
		}
		if e == nil {
			e = restart()
		}
		if e != nil {
			keep = true
			return rollback, errors.Join(cause, fmt.Errorf("自动回滚失败，保留 %s: %w", stage, e))
		}
		return rollback, fmt.Errorf("恢复失败，原目录与卷已回滚: %w", cause)
	}
	if err = m.copyAppTree(filepath.Join(incoming, "instance"), dir); err != nil {
		return compensate(err)
	}
	if err = m.restoreVolumes(incoming, mf.Volumes); err != nil {
		return compensate(err)
	}
	attemptedStart = true
	if err = restart(); err != nil {
		return compensate(err)
	}
	return rollback, nil
}

func sameVolumeMapping(a, b []backupVolume) bool {
	if len(a) != len(b) {
		return false
	}
	for _, x := range a {
		found := false
		for _, y := range b {
			if x.Logical == y.Logical && x.Name == y.Name {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
func (m *Module) appBackupRestore(c *gin.Context) {
	appDataMu.Lock()
	defer appDataMu.Unlock()
	file := c.Param("file")
	parts := backupNameRe.FindStringSubmatch(file)
	if len(parts) != 2 {
		core.Err(c, 400, "文件名非法（回滚归档请先导出核对）")
		return
	}
	var row AppInst
	if err := m.db.Where("name = ?", parts[1]).First(&row).Error; err != nil {
		core.Err(c, 404, "对应实例不存在")
		return
	}
	if row.Kind != "compose" {
		core.Err(c, 400, "仅支持 Compose 实例恢复")
		return
	}
	// Once accepted, client disconnection must not abort compensation.
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	rollback, err := m.restoreAppBackup(ctx, parts[1], filepath.Join(appBackupDir(m.dataDir), file))
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"ok": true, "status": "success", "rollback": filepath.Base(rollback)})
}

func (m *Module) appBackupList(c *gin.Context) {
	entries, err := os.ReadDir(appBackupDir(m.dataDir))
	items := []gin.H{}
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".tar.gz") {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			items = append(items, gin.H{"file": e.Name(), "app": strings.TrimSuffix(e.Name(), ".tar.gz"), "size": info.Size(), "size_str": humanSize(info.Size()), "time": info.ModTime().Format("2006-01-02 15:04:05")})
		}
	}
	core.OK(c, items)
}
func humanSize(n int64) string {
	const kb, mb, gb = 1024, 1024 * 1024, 1024 * 1024 * 1024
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
func (m *Module) appBackupDownload(c *gin.Context) {
	file := c.Param("file")
	if !backupFileRe.MatchString(file) {
		core.Err(c, 400, "文件名非法")
		return
	}
	c.FileAttachment(filepath.Join(appBackupDir(m.dataDir), file), file)
}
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
	ctx, cancel := context.WithTimeout(c.Request.Context(), time.Hour)
	defer cancel()
	url, err := objectstore.Upload(ctx, cfg, filepath.Join(appBackupDir(m.dataDir), file), "panel-backups/apps/"+file)
	if err != nil {
		core.Err(c, 500, "上传失败: "+err.Error())
		return
	}
	core.OK(c, gin.H{"url": url})
}
